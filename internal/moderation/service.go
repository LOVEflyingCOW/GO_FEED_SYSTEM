package moderation

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"feedsystem_video_go/internal/apierror"

	"gorm.io/gorm"
)

// Auditor 机器审核接口，供视频/评论模块在内容发布后异步调用
type Auditor interface {
	AuditContent(ctx context.Context, targetType string, targetID uint, content string)
}

// Service 审核模块业务逻辑：机器审核、人工处置、举报反馈、风控记录
type Service struct {
	repo    Repo
	enabled bool
	words   []string
}

// NewService 创建审核服务；enabled 为 false 时机器审核跳过
func NewService(repo Repo, enabled bool, sensitiveWords []string) *Service {
	return &Service{
		repo:    repo,
		enabled: enabled,
		words:   sensitiveWords,
	}
}

// SubmitReport 用户提交举报
func (s *Service) SubmitReport(ctx context.Context, reporterID uint, targetType string, targetID uint, reason string) (*Report, error) {
	if !isValidTargetType(targetType) {
		return nil, apierror.ErrInvalidTargetType
	}
	if targetID == 0 {
		return nil, apierror.ErrInvalidID
	}
	if reason == "" {
		return nil, apierror.ErrReasonRequired
	}

	// 风控：防止同一用户对同一目标重复提交未处理举报
	if _, err := s.repo.FindExistingReport(ctx, reporterID, targetType, targetID, []string{StatusPending, StatusProcessing}); err == nil {
		return nil, apierror.ErrDuplicateReport
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	report := &Report{
		ReporterID: reporterID,
		TargetType: targetType,
		TargetID:   targetID,
		Reason:     reason,
		Status:     StatusPending,
		Source:     SourceUser,
	}

	if err := s.repo.CreateReport(ctx, report); err != nil {
		return nil, err
	}

	return report, nil
}

// ListReports 管理员分页查询举报列表
func (s *Service) ListReports(ctx context.Context, status string, page, limit int) (*ReportListResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	reports, total, err := s.repo.ListReports(ctx, status, page, limit)
	if err != nil {
		return nil, err
	}

	return &ReportListResponse{Reports: reports, Total: total}, nil
}

// ReviewReport 管理员处理举报：resolved 表示确认并处理，rejected 表示驳回
func (s *Service) ReviewReport(ctx context.Context, handlerID uint, reportID uint, action, result string) (*Report, error) {
	if action != StatusResolved && action != StatusRejected {
		return nil, apierror.ErrInvalidReviewAction
	}

	report, err := s.repo.GetReport(ctx, reportID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrReportNotFound
		}
		return nil, err
	}

	if report.Status == StatusResolved || report.Status == StatusRejected {
		return report, nil
	}

	if err := s.repo.UpdateReport(ctx, reportID, map[string]interface{}{
		"status":     action,
		"result":     result,
		"handler_id": handlerID,
	}); err != nil {
		return nil, err
	}

	report.Status = action
	report.Result = result
	report.HandlerID = handlerID
	return report, nil
}

// ListModerationRecords 管理员分页查询机器审核记录
func (s *Service) ListModerationRecords(ctx context.Context, page, limit int) (*ModerationRecordListResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	records, total, err := s.repo.ListModerationRecords(ctx, page, limit)
	if err != nil {
		return nil, err
	}

	return &ModerationRecordListResponse{Records: records, Total: total}, nil
}

// Stats 审核概览统计
func (s *Service) Stats(ctx context.Context) (*StatsResponse, error) {
	pending, err := s.repo.CountPendingReports(ctx)
	if err != nil {
		return nil, err
	}
	blocked, err := s.repo.CountModerationRecords(ctx, ActionBlock)
	if err != nil {
		return nil, err
	}
	review, err := s.repo.CountModerationRecords(ctx, ActionReview)
	if err != nil {
		return nil, err
	}
	total, err := s.repo.CountAllModerationRecords(ctx)
	if err != nil {
		return nil, err
	}

	return &StatsResponse{
		PendingReports: pending,
		MachineRecords: total,
		BlockedRecords: blocked,
		ReviewRecords:  review,
	}, nil
}

// AuditContent 机器审核内容：记录风控评分，命中敏感词时自动生成人工审核工单
func (s *Service) AuditContent(ctx context.Context, targetType string, targetID uint, content string) {
	if !s.enabled {
		return
	}
	if !isValidTargetType(targetType) || targetID == 0 || content == "" {
		return
	}

	score, hits := s.scan(content)
	riskLevel := RiskLow
	action := ActionPass
	switch {
	case score >= 60:
		riskLevel = RiskHigh
		action = ActionBlock
	case score >= 30:
		riskLevel = RiskMedium
		action = ActionReview
	}

	record := &ModerationRecord{
		TargetType: targetType,
		TargetID:   targetID,
		Content:    content,
		RiskScore:  score,
		RiskLevel:  riskLevel,
		HitWords:   strings.Join(hits, ","),
		Action:     action,
	}
	if err := s.repo.CreateModerationRecord(ctx, record); err != nil {
		return
	}

	// 机器判定需要人工复核时，自动生成举报工单，形成「机器审核 -> 人工」闭环
	if action != ActionPass {
		report := &Report{
			ReporterID: 0,
			TargetType: targetType,
			TargetID:   targetID,
			Reason:     "机器审核命中敏感词：[" + strings.Join(hits, "、") + "]，风险分 " + strconv.Itoa(score),
			Status:     StatusPending,
			Source:     SourceMachine,
		}
		_ = s.repo.CreateReport(ctx, report)
	}
}

// scan 计算风险分并返回命中的敏感词
func (s *Service) scan(content string) (int, []string) {
	lower := strings.ToLower(content)
	score := 0
	var hits []string
	seen := make(map[string]bool)

	for _, w := range s.words {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" || seen[w] {
			continue
		}
		seen[w] = true
		if strings.Contains(lower, w) {
			hits = append(hits, w)
			score += 30
		}
	}

	if score > 100 {
		score = 100
	}
	return score, hits
}

func isValidTargetType(targetType string) bool {
	switch targetType {
	case TargetVideo, TargetComment, TargetUser:
		return true
	default:
		return false
	}
}
