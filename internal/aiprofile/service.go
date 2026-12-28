package aiprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/aimetrics"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/dimension"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
)

const (
	// PromptVersion 标记规则聚合版本；规则调整后应同步递增，避免新旧画像混用。
	PromptVersion = "profile-rules-v3"

	MaxEventsPerBatch = 50
	// RefreshThreshold 是短期窗口内的有效事件阈值，达到后异步重建画像。
	RefreshThreshold = 20
	// RefreshInterval 是画像的最长保鲜时间，超过后任意新事件都会触发重建。
	RefreshInterval = 10 * time.Minute
	ShortTermTTL    = 10 * time.Minute
	LongTermWindow  = 30 * 24 * time.Hour

	MaxEventsForProfile = 1000
	MaxInterests        = 8
	MaxAvoid            = 3
	MaxDimensions       = 8
	maxEvidencePerItem  = 2
	maxEvidenceRunes    = 24

	// minWatchRatio 是短停留的下限：低于该比例仍保留很小的正权重，
	// 避免一次误触直接抵消用户的真实偏好。
	minWatchRatio = 0.1
)

// DefaultActionWeights 是行为对画像的默认权重；可通过 SetActionWeights 按业务覆盖。
var DefaultActionWeights = map[string]float64{
	ActionImpression: 0.2,
	ActionPlay:       1.0,
	ActionComplete:   2.5,
	ActionLike:       3.0,
	ActionComment:    3.5,
	ActionDislike:    -4.0,
	ActionReport:     -6.0,
}

func cloneActionWeights(src map[string]float64) map[string]float64 {
	dst := make(map[string]float64, len(src))
	for action, weight := range src {
		dst[action] = weight
	}
	return dst
}

// VideoReader 只需要批量读取标签，用于把行为事件映射到兴趣标签。
type VideoReader interface {
	FindByIDs(ctx context.Context, ids []uint) ([]*video.Video, error)
}

// Cache 是短期聚合需要的最小 Redis 能力；未注入时退化为直接查库。
type Cache interface {
	Incr(ctx context.Context, key string) error
	Expire(ctx context.Context, key string, ttl time.Duration) error
	Get(ctx context.Context, key string) (string, error)
	Del(ctx context.Context, keys ...string) error
}

// EventInput 是客户端上报的一条事件；AccountID 一律取自登录态，不信任请求体。
type EventInput struct {
	EventID    string     `json:"event_id"`
	VideoID    uint       `json:"video_id"`
	Action     string     `json:"action"`
	DurationMS int        `json:"duration_ms"`
	CreatedAt  *time.Time `json:"created_at,omitempty"`
	// ExperimentVariant 可由客户端显式上报；为空时服务端按账号分桶自动补齐。
	ExperimentVariant string `json:"experiment_variant,omitempty"`
}

// 实验分组取值；未知值一律视为未分组，避免脏数据污染报表。
const (
	VariantControl   = "control"
	VariantTreatment = "treatment"
	VariantUnlabeled = "unlabeled"
)

func normalizeVariant(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case VariantControl:
		return VariantControl
	case VariantTreatment:
		return VariantTreatment
	default:
		return ""
	}
}

type RecordResult struct {
	Accepted   int `json:"accepted"`
	Inserted   int `json:"inserted"`
	Duplicates int `json:"duplicates"`
}

type Service struct {
	store   Store
	videos  VideoReader
	cache   Cache
	now     func() time.Time
	metrics aimetrics.Recorder

	summaryGen   ai.Provider // 可选：用 LLM 把规则聚合的画像转成自然语言摘要
	summaryModel string
	embedder     ai.Provider // 可选：把画像转成兴趣向量，供召回与相似度计算使用

	// taxonomy 把自由标签归一到固定一级维度，默认使用内置维度体系。
	taxonomy *dimension.Taxonomy

	// variantResolver 在事件未标注分组时按账号解析 experiment 分组；未注入则保持为空。
	variantResolver func(accountID uint) string

	// weights 保存生效的行为权重快照，运行期只读，支持配置热覆盖。
	weights atomic.Value // map[string]float64

	mu         sync.Mutex
	refreshing map[uint]bool
}

func NewService(store Store, videos VideoReader, cache Cache) *Service {
	service := &Service{
		store:      store,
		videos:     videos,
		cache:      cache,
		now:        time.Now,
		taxonomy:   dimension.Default(),
		refreshing: make(map[uint]bool),
	}
	service.weights.Store(cloneActionWeights(DefaultActionWeights))
	return service
}

// SetTaxonomy 覆盖维度体系；nil 时保持内置维度。
func (s *Service) SetTaxonomy(taxonomy *dimension.Taxonomy) {
	if taxonomy != nil {
		s.taxonomy = taxonomy
	}
}

// SetActionWeights 用配置覆盖默认行为权重；只接受已支持的动作，未给出的动作沿用默认值。
func (s *Service) SetActionWeights(weights map[string]float64) {
	merged := cloneActionWeights(DefaultActionWeights)
	for action, weight := range weights {
		if _, ok := merged[action]; ok {
			merged[action] = weight
		}
	}
	s.weights.Store(merged)
}

// weightOf 返回动作对应的权重；未配置时回退到内置默认值。
func (s *Service) weightOf(action string) (float64, bool) {
	if loaded, ok := s.weights.Load().(map[string]float64); ok && loaded != nil {
		weight, exists := loaded[action]
		return weight, exists
	}
	weight, exists := DefaultActionWeights[action]
	return weight, exists
}

// SetSummaryGenerator 注入可选的 LLM provider，用于把规则聚合的画像生成自然语言摘要。
// 未注入或模型失败时 Summary 保持规则拼接结果，不阻塞画像重建。
func (s *Service) SetSummaryGenerator(provider ai.Provider, model string) {
	s.summaryGen = provider
	s.summaryModel = model
}

// SetEmbedder 注入可选的向量模型；未注入或调用失败时画像不保存向量。
func (s *Service) SetEmbedder(provider ai.Provider) {
	s.embedder = provider
}

// SetVariantResolver 注入实验分组解析器：事件未显式上报分组时自动补齐，
// 保证分组报表能覆盖客户端未打标的旧版本。
func (s *Service) SetVariantResolver(resolver func(accountID uint) string) {
	s.variantResolver = resolver
}

// SetMetrics 注入埋点；未注入时所有埋点自动跳过。
func (s *Service) SetMetrics(recorder aimetrics.Recorder) {
	s.metrics = recorder
}

// Record 幂等写入行为事件；新事件达到阈值后异步重建画像，不阻塞请求。
func (s *Service) Record(ctx context.Context, accountID uint, inputs []EventInput) (RecordResult, error) {
	if accountID == 0 {
		return RecordResult{}, apierror.ErrUnauthorized
	}
	if len(inputs) == 0 || len(inputs) > MaxEventsPerBatch {
		return RecordResult{}, fmt.Errorf("%w: events 数量需在 1-%d 之间", apierror.ErrValidation, MaxEventsPerBatch)
	}

	now := s.now()
	events := make([]*BehaviorEvent, 0, len(inputs))
	seen := make(map[string]bool, len(inputs))
	for _, input := range inputs {
		eventID := strings.TrimSpace(input.EventID)
		if eventID == "" || len(eventID) > 64 {
			return RecordResult{}, fmt.Errorf("%w: event_id 必填且不超过 64 字节", apierror.ErrValidation)
		}
		action := strings.ToLower(strings.TrimSpace(input.Action))
		if _, ok := s.weightOf(action); !ok {
			return RecordResult{}, fmt.Errorf("%w: 不支持的行为 %q", apierror.ErrValidation, input.Action)
		}
		if input.VideoID == 0 {
			return RecordResult{}, fmt.Errorf("%w: video_id 必填", apierror.ErrValidation)
		}
		if seen[eventID] {
			// 同一批次内重复的事件只保留第一条，避免把重复计入幂等结果
			continue
		}
		seen[eventID] = true

		createdAt := now
		if input.CreatedAt != nil && !input.CreatedAt.IsZero() && input.CreatedAt.Before(now) {
			createdAt = *input.CreatedAt
		}
		duration := input.DurationMS
		if duration < 0 {
			duration = 0
		}

		variant := normalizeVariant(input.ExperimentVariant)
		if variant == "" && s.variantResolver != nil {
			variant = normalizeVariant(s.variantResolver(accountID))
		}

		events = append(events, &BehaviorEvent{
			EventID:           eventID,
			AccountID:         accountID,
			VideoID:           input.VideoID,
			Action:            action,
			DurationMS:        duration,
			CreatedAt:         createdAt,
			ExperimentVariant: variant,
		})
	}

	if len(events) == 0 {
		s.trackRecord(0, len(inputs))
		return RecordResult{Accepted: len(inputs), Duplicates: len(inputs)}, nil
	}

	inserted, err := s.store.InsertEvents(ctx, events)
	if err != nil {
		return RecordResult{}, err
	}

	result := RecordResult{
		Accepted:   len(events),
		Inserted:   int(inserted),
		Duplicates: len(events) - int(inserted),
	}
	s.trackRecord(int(inserted), result.Duplicates)
	if inserted > 0 {
		s.markActivity(ctx, accountID, int(inserted))
	}
	return result, nil
}

func (s *Service) trackRecord(inserted, duplicates int) {
	if s.metrics == nil {
		return
	}
	if inserted > 0 {
		s.metrics.Incr(aimetrics.MetricProfileInsert, int64(inserted))
	}
	if duplicates > 0 {
		s.metrics.Incr(aimetrics.MetricProfileDup, int64(duplicates))
	}
}

// Clear 删除事件与画像快照，用户可随时重置推荐偏好。
func (s *Service) Clear(ctx context.Context, accountID uint) error {
	if accountID == 0 {
		return apierror.ErrUnauthorized
	}
	if err := s.store.DeleteEvents(ctx, accountID); err != nil {
		return err
	}
	if err := s.store.DeleteProfile(ctx, accountID); err != nil {
		return err
	}
	if s.cache != nil {
		_ = s.cache.Del(ctx, counterKey(accountID))
	}
	return nil
}

// GetProfile 读取当前画像快照；没有画像时返回空 Profile 而不是错误。
func (s *Service) GetProfile(ctx context.Context, accountID uint) (*Profile, error) {
	snapshot, err := s.store.FindProfile(ctx, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &Profile{}, nil
		}
		return nil, err
	}

	var profile Profile
	if err := json.Unmarshal([]byte(snapshot.LongTermJSON), &profile); err != nil {
		return nil, err
	}
	if snapshot.EmbeddingJSON != "" {
		var vector []float32
		if err := json.Unmarshal([]byte(snapshot.EmbeddingJSON), &vector); err == nil {
			profile.Vector = vector
		}
	}
	return &profile, nil
}

// ProfileVector 供首页语义召回读取兴趣向量；没有画像或向量时返回空切片。
func (s *Service) ProfileVector(ctx context.Context, accountID uint) ([]float32, error) {
	profile, err := s.GetProfile(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return profile.Vector, nil
}

// ProfileText 供重排注入 prompt；任何读取失败都降级为空画像。
func (s *Service) ProfileText(ctx context.Context, accountID uint) string {
	profile, err := s.GetProfile(ctx, accountID)
	if err != nil {
		logger.Warn("AIProfile", "load profile failed for account %d: %v", accountID, err)
		return ""
	}
	return profile.PromptText()
}

// ProfileVersion 是重排缓存的版本因子；没有画像时返回 0。
func (s *Service) ProfileVersion(ctx context.Context, accountID uint) int64 {
	profile, err := s.GetProfile(ctx, accountID)
	if err != nil {
		logger.Warn("AIProfile", "load profile version failed for account %d: %v", accountID, err)
		return 0
	}
	return profile.Version
}

// BuildProfile 用规则聚合重建长期画像并写入 MySQL 快照。
func (s *Service) BuildProfile(ctx context.Context, accountID uint) (profile *Profile, err error) {
	if s.metrics != nil {
		started := time.Now()
		defer func() {
			s.metrics.Observe(aimetrics.MetricProfileLatency, time.Since(started))
			if err != nil {
				s.metrics.Incr(aimetrics.MetricProfileFailed, 1)
				return
			}
			s.metrics.Incr(aimetrics.MetricProfileRebuild, 1)
		}()
	}

	now := s.now()
	events, err := s.store.RecentEvents(ctx, accountID, now.Add(-LongTermWindow), MaxEventsForProfile)
	if err != nil {
		return nil, err
	}

	version := int64(1)
	if previous, err := s.store.FindProfile(ctx, accountID); err == nil {
		var old Profile
		if json.Unmarshal([]byte(previous.LongTermJSON), &old) == nil && old.Version >= version {
			version = old.Version + 1
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	profile = s.aggregate(ctx, events, version, now)

	provider := "rules"
	if s.summaryGen != nil && len(profile.LongTerm) > 0 {
		if llmSummary, err := s.generateSummary(ctx, profile); err != nil {
			logger.Warn("AIProfile", "llm summary failed for account %d: %v, using rule summary", accountID, err)
		} else if llmSummary != "" {
			profile.Summary = llmSummary
			provider = "rules+llm"
		}
	}

	payload, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}

	embeddingJSON := s.embedProfile(ctx, profile)

	sourceEventID := ""
	if len(events) > 0 {
		sourceEventID = events[0].EventID
	}
	snapshot := &InterestProfile{
		AccountID:     accountID,
		LongTermJSON:  string(payload),
		EmbeddingJSON: embeddingJSON,
		SourceEventID: sourceEventID,
		Provider:      provider,
		PromptVersion: PromptVersion,
		GeneratedAt:   now,
		UpdatedAt:     now,
	}
	if err := s.store.SaveProfile(ctx, snapshot); err != nil {
		return nil, err
	}
	if s.cache != nil {
		_ = s.cache.Del(ctx, counterKey(accountID))
	}
	return profile, nil
}

// StatsReport 是画像与行为观测窗口的汇总，供管理端评估个性化效果。
type StatsReport struct {
	WindowDays        int              `json:"window_days"`
	Actions           map[string]int64 `json:"actions"`
	Accounts          int64            `json:"accounts"`
	Profiles          int64            `json:"profiles"`
	PlayPerImpression float64          `json:"play_per_impression"`
	CompletePerPlay   float64          `json:"complete_per_play"`
	LikePerPlay       float64          `json:"like_per_play"`
	CommentPerPlay    float64          `json:"comment_per_play"`
	DislikePerPlay    float64          `json:"dislike_per_play"`
	ReportPerPlay     float64          `json:"report_per_play"`
	AvgPlayDurationMS float64          `json:"avg_play_duration_ms"`
}

// Stats 聚合最近 days 天的行为计数与画像数；除数为 0 时比率返回 0。
func (s *Service) Stats(ctx context.Context, days int) (*StatsReport, error) {
	if days <= 0 {
		days = 7
	}
	stats, err := s.store.ActionStatsSince(ctx, s.now().AddDate(0, 0, -days))
	if err != nil {
		return nil, err
	}
	profiles, err := s.store.CountProfiles(ctx)
	if err != nil {
		return nil, err
	}

	actions := stats.Counts
	if actions == nil {
		actions = map[string]int64{}
	}
	return &StatsReport{
		WindowDays:        days,
		Actions:           actions,
		Accounts:          stats.Accounts,
		Profiles:          profiles,
		PlayPerImpression: ratio(actions[ActionPlay], actions[ActionImpression]),
		CompletePerPlay:   ratio(actions[ActionComplete], actions[ActionPlay]),
		LikePerPlay:       ratio(actions[ActionLike], actions[ActionPlay]),
		CommentPerPlay:    ratio(actions[ActionComment], actions[ActionPlay]),
		DislikePerPlay:    ratio(actions[ActionDislike], actions[ActionPlay]),
		ReportPerPlay:     ratio(actions[ActionReport], actions[ActionPlay]),
		AvgPlayDurationMS: math.Round(stats.AvgPlayDurationMS),
	}, nil
}

// VariantReport 是单个实验分组的指标报表，口径与整体 Stats 保持一致。
type VariantReport struct {
	Variant           string           `json:"variant"`
	Accounts          int64            `json:"accounts"`
	Actions           map[string]int64 `json:"actions"`
	PlayPerImpression float64          `json:"play_per_impression"`
	CompletePerPlay   float64          `json:"complete_per_play"`
	LikePerPlay       float64          `json:"like_per_play"`
	CommentPerPlay    float64          `json:"comment_per_play"`
	DislikePerPlay    float64          `json:"dislike_per_play"`
	ReportPerPlay     float64          `json:"report_per_play"`
	AvgPlayDurationMS float64          `json:"avg_play_duration_ms"`
}

// VariantStats 返回最近 days 天按实验分组拆分的指标，用于对比 control 与 treatment。
func (s *Service) VariantStats(ctx context.Context, days int) ([]VariantReport, error) {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	stats, err := s.store.VariantStatsSince(ctx, s.now().AddDate(0, 0, -days))
	if err != nil {
		return nil, err
	}

	reports := make([]VariantReport, 0, len(stats))
	for _, item := range stats {
		actions := item.Counts
		if actions == nil {
			actions = map[string]int64{}
		}
		variant := item.Variant
		if variant == "" {
			variant = VariantUnlabeled
		}
		reports = append(reports, VariantReport{
			Variant:           variant,
			Accounts:          item.Accounts,
			Actions:           actions,
			PlayPerImpression: ratio(actions[ActionPlay], actions[ActionImpression]),
			CompletePerPlay:   ratio(actions[ActionComplete], actions[ActionPlay]),
			LikePerPlay:       ratio(actions[ActionLike], actions[ActionPlay]),
			CommentPerPlay:    ratio(actions[ActionComment], actions[ActionPlay]),
			DislikePerPlay:    ratio(actions[ActionDislike], actions[ActionPlay]),
			ReportPerPlay:     ratio(actions[ActionReport], actions[ActionPlay]),
			AvgPlayDurationMS: math.Round(item.AvgPlayDurationMS),
		})
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Variant < reports[j].Variant })
	return reports, nil
}

// ProfileDetail 是管理端查看单个账号画像的完整视图，包含快照元信息。
type ProfileDetail struct {
	AccountID     uint             `json:"account_id"`
	LongTerm      []Interest       `json:"long_term"`
	Avoid         []Interest       `json:"avoid"`
	Dimensions    []DimensionScore `json:"dimensions"`
	Summary       string           `json:"summary"`
	Version       int64            `json:"version"`
	Provider      string           `json:"provider,omitempty"`
	Model         string           `json:"model,omitempty"`
	PromptVersion string           `json:"prompt_version,omitempty"`
	SourceEventID string           `json:"source_event_id,omitempty"`
	GeneratedAt   *time.Time       `json:"generated_at,omitempty"`
	HasVector     bool             `json:"has_vector"`
	VectorDim     int              `json:"vector_dim"`
	Events        int64            `json:"events"`
}

// AdminProfile 读取任意账号的画像快照与元信息；没有画像时返回空画像而不是错误。
func (s *Service) AdminProfile(ctx context.Context, accountID uint) (*ProfileDetail, error) {
	detail := &ProfileDetail{
		AccountID:  accountID,
		LongTerm:   []Interest{},
		Avoid:      []Interest{},
		Dimensions: []DimensionScore{},
		Events:     s.countEvents(ctx, accountID),
	}

	snapshot, err := s.store.FindProfile(ctx, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return detail, nil
		}
		return nil, err
	}

	var profile Profile
	if err := json.Unmarshal([]byte(snapshot.LongTermJSON), &profile); err != nil {
		return nil, err
	}
	if len(profile.LongTerm) > 0 {
		detail.LongTerm = profile.LongTerm
	}
	if len(profile.Avoid) > 0 {
		detail.Avoid = profile.Avoid
	}
	if len(profile.Dimensions) > 0 {
		detail.Dimensions = profile.Dimensions
	}
	detail.Summary = profile.Summary
	detail.Version = profile.Version
	detail.Provider = snapshot.Provider
	detail.Model = snapshot.Model
	detail.PromptVersion = snapshot.PromptVersion
	detail.SourceEventID = snapshot.SourceEventID
	detail.GeneratedAt = &snapshot.GeneratedAt
	detail.VectorDim = len(profile.Vector)
	detail.HasVector = detail.VectorDim > 0
	return detail, nil
}

func (s *Service) countEvents(ctx context.Context, accountID uint) int64 {
	count, err := s.store.CountEventsSince(ctx, accountID, s.now().Add(-LongTermWindow))
	if err != nil {
		logger.Warn("AIProfile", "count events failed for account %d: %v", accountID, err)
		return 0
	}
	return count
}

// ExportEvents 导出最近 days 天的行为事件，limit 控制单次上限。
func (s *Service) ExportEvents(ctx context.Context, days, limit int) ([]BehaviorEvent, error) {
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	if limit <= 0 || limit > 50000 {
		limit = 10000
	}
	return s.store.ExportEvents(ctx, s.now().AddDate(0, 0, -days), limit)
}

func ratio(numerator, denominator int64) float64 {
	if denominator <= 0 {
		return 0
	}
	return math.Round(float64(numerator)/float64(denominator)*10000) / 10000
}

func (s *Service) markActivity(ctx context.Context, accountID uint, inserted int) {
	key := counterKey(accountID)
	if s.cache != nil {
		for i := 0; i < inserted; i++ {
			if err := s.cache.Incr(ctx, key); err != nil {
				break
			}
		}
		_ = s.cache.Expire(ctx, key, ShortTermTTL)
	}
	if s.shouldRefresh(ctx, accountID, key) {
		s.refreshAsync(accountID)
	}
}

// shouldRefresh 先看 Redis 短期计数，再看画像年龄；Redis 不可用时直接查库。
func (s *Service) shouldRefresh(ctx context.Context, accountID uint, key string) bool {
	if s.cache != nil {
		if raw, err := s.cache.Get(ctx, key); err == nil {
			if count, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && count >= RefreshThreshold {
				return true
			}
		}
	}

	profile, err := s.store.FindProfile(ctx, accountID)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warn("AIProfile", "load profile failed for account %d: %v", accountID, err)
			return false
		}
		count, err := s.store.CountEventsSince(ctx, accountID, s.now().Add(-LongTermWindow))
		return err == nil && count >= RefreshThreshold
	}
	return s.now().Sub(profile.GeneratedAt) >= RefreshInterval
}

func (s *Service) refreshAsync(accountID uint) {
	s.mu.Lock()
	if s.refreshing[accountID] {
		s.mu.Unlock()
		return
	}
	s.refreshing[accountID] = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.refreshing, accountID)
			s.mu.Unlock()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := s.BuildProfile(ctx, accountID); err != nil {
			logger.Warn("AIProfile", "rebuild profile failed for account %d: %v", accountID, err)
		}
	}()
}

// aggregate 按标签累计行为权重：播放/完播/点赞/评论为正向，不喜欢为负向。
func (s *Service) aggregate(ctx context.Context, events []BehaviorEvent, version int64, now time.Time) *Profile {
	profile := &Profile{LongTerm: []Interest{}, Avoid: []Interest{}, Version: version}
	if len(events) == 0 {
		return profile
	}

	videoIDs := make([]uint, 0, len(events))
	seenVideo := make(map[uint]bool, len(events))
	for _, event := range events {
		if !seenVideo[event.VideoID] {
			seenVideo[event.VideoID] = true
			videoIDs = append(videoIDs, event.VideoID)
		}
	}

	titles := make(map[uint]string, len(videoIDs))
	tags := make(map[uint][]string, len(videoIDs))
	durations := make(map[uint]int, len(videoIDs))
	if s.videos != nil && len(videoIDs) > 0 {
		videos, err := s.videos.FindByIDs(ctx, videoIDs)
		if err != nil {
			logger.Warn("AIProfile", "load videos for profile failed: %v", err)
		} else {
			for _, item := range videos {
				titles[item.ID] = item.Title
				tags[item.ID] = collectTags(item.Tags, item.ContentTags)
				durations[item.ID] = item.Duration
			}
		}
	}

	scores := make(map[string]float64)
	dimensionScores := make(map[string]float64)
	evidence := make(map[string][]string)
	for _, event := range events {
		weight, supported := s.weightOf(event.Action)
		if !supported || weight == 0 {
			continue
		}
		ageDays := now.Sub(event.CreatedAt).Hours() / 24
		if ageDays < 0 {
			ageDays = 0
		}
		decay := math.Pow(0.5, ageDays/7)
		if decay < 0.15 {
			decay = 0.15
		}
		weight *= decay

		// 播放行为按观看比例缩放：看完 80% 比刚点开 5% 更能说明偏好。
		// 完播、点赞、评论等显式行为不再重复缩放。
		if event.Action == ActionPlay {
			weight *= watchRatioFactor(float64(event.DurationMS)/1000, float64(durations[event.VideoID]))
		}

		eventTags := tags[event.VideoID]
		for _, tag := range eventTags {
			scores[tag] += weight
			if title := titles[event.VideoID]; title != "" && len(evidence[tag]) < maxEvidencePerItem {
				evidence[tag] = appendUnique(evidence[tag], title)
			}
		}
		// 曝光不代表偏好，不参与维度权重，避免推荐系统自我强化；
		// 负反馈会扣减对应维度，维度权重在归一化时只保留正值。
		if event.Action != ActionImpression {
			texts := eventTags
			if len(texts) == 0 && titles[event.VideoID] != "" {
				texts = []string{titles[event.VideoID]}
			}
			for _, key := range s.taxonomy.MapTexts(texts...) {
				if key == dimension.OtherKey {
					continue
				}
				dimensionScores[key] += weight
			}
		}
	}

	if len(scores) == 0 {
		return profile
	}

	maxPositive, maxNegative := 0.0, 0.0
	for _, score := range scores {
		if score > maxPositive {
			maxPositive = score
		}
		if -score > maxNegative {
			maxNegative = -score
		}
	}

	type scoredTag struct {
		name  string
		score float64
	}
	positive := make([]scoredTag, 0, len(scores))
	negative := make([]scoredTag, 0, len(scores))
	for name, score := range scores {
		if score > 0 {
			positive = append(positive, scoredTag{name: name, score: score})
		} else if score < 0 {
			negative = append(negative, scoredTag{name: name, score: score})
		}
	}

	sort.Slice(positive, func(i, j int) bool {
		if positive[i].score == positive[j].score {
			return positive[i].name < positive[j].name
		}
		return positive[i].score > positive[j].score
	})
	sort.Slice(negative, func(i, j int) bool {
		if negative[i].score == negative[j].score {
			return negative[i].name < negative[j].name
		}
		return negative[i].score < negative[j].score
	})

	for i, item := range positive {
		if i >= MaxInterests || maxPositive <= 0 {
			break
		}
		profile.LongTerm = append(profile.LongTerm, Interest{
			Name:       item.name,
			Confidence: round2(item.score / maxPositive),
			Evidence:   evidence[item.name],
		})
	}
	for i, item := range negative {
		if i >= MaxAvoid || maxNegative <= 0 {
			break
		}
		profile.Avoid = append(profile.Avoid, Interest{
			Name:       item.name,
			Confidence: round2(-item.score / maxNegative),
			Evidence:   evidence[item.name],
		})
	}

	profile.Dimensions = s.buildDimensions(dimensionScores)
	profile.Summary = buildSummary(profile.LongTerm, profile.Avoid)
	return profile
}

// watchRatioFactor 把观看时长换算成偏好系数。
// 视频时长未知或客户端未上报时长时保持 1，避免历史数据被整体降权。
func watchRatioFactor(watchedSeconds, durationSeconds float64) float64 {
	if watchedSeconds <= 0 || durationSeconds <= 0 {
		return 1
	}
	ratio := watchedSeconds / durationSeconds
	if ratio > 1 {
		ratio = 1
	}
	if ratio < minWatchRatio {
		ratio = minWatchRatio
	}
	return ratio
}

// buildDimensions 把维度累计权重归一化并按权重降序输出，最多保留 MaxDimensions 个。
func (s *Service) buildDimensions(scores map[string]float64) []DimensionScore {
	normalized := s.taxonomy.Normalize(scores)
	if len(normalized) == 0 {
		return nil
	}

	result := make([]DimensionScore, 0, len(normalized))
	for key, weight := range normalized {
		dim, ok := s.taxonomy.Lookup(key)
		if !ok {
			continue
		}
		result = append(result, DimensionScore{Key: key, Name: dim.Name, Weight: weight})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Weight == result[j].Weight {
			return result[i].Key < result[j].Key
		}
		return result[i].Weight > result[j].Weight
	})
	if len(result) > MaxDimensions {
		result = result[:MaxDimensions]
	}

	// 截断后重新归一化，保证输出权重总和仍为 1。
	total := 0.0
	for _, item := range result {
		total += item.Weight
	}
	if total <= 0 {
		return nil
	}
	for i := range result {
		result[i].Weight = dimension.Round(result[i].Weight/total, 3)
	}
	return result
}

// DimensionWeights 返回用于维度池采样的权重；没有维度画像时返回空 map。
func (s *Service) DimensionWeights(ctx context.Context, accountID uint) (map[string]float64, error) {
	profile, err := s.GetProfile(ctx, accountID)
	if err != nil {
		return nil, err
	}
	weights := make(map[string]float64, len(profile.Dimensions))
	for _, item := range profile.Dimensions {
		if item.Weight > 0 {
			weights[item.Key] = item.Weight
		}
	}
	return weights, nil
}

// embedProfile 把长期兴趣转成向量并以 JSON 保存；模型失败或空画像时返回空串。
func (s *Service) embedProfile(parentCtx context.Context, profile *Profile) string {
	if s.embedder == nil || len(profile.LongTerm) == 0 {
		return ""
	}

	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
	defer cancel()

	vectors, err := s.embedder.Embed(ctx, []string{buildVectorText(profile)})
	if err != nil {
		logger.Warn("AIProfile", "embed profile failed: %v", err)
		return ""
	}
	if len(vectors) == 0 || len(vectors[0]) == 0 {
		return ""
	}

	payload, err := json.Marshal(vectors[0])
	if err != nil {
		logger.Warn("AIProfile", "marshal profile vector failed: %v", err)
		return ""
	}
	profile.Vector = vectors[0]
	return string(payload)
}

// buildVectorText 把画像压缩成一段用于向量化的文本：兴趣词 + 摘要。
func buildVectorText(profile *Profile) string {
	parts := make([]string, 0, len(profile.LongTerm)+1)
	for _, item := range profile.LongTerm {
		parts = append(parts, item.Name)
	}
	if summary := strings.TrimSpace(profile.Summary); summary != "" {
		parts = append(parts, summary)
	}
	return strings.Join(parts, "；")
}

// generateSummary 用 LLM 把规则聚合的画像转成自然语言一句话摘要。
// 超时 5s，失败返回空串让调用方保留规则拼接结果。
func (s *Service) generateSummary(parentCtx context.Context, profile *Profile) (string, error) {
	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
	defer cancel()

	longTerms := make([]string, 0, len(profile.LongTerm))
	for _, item := range profile.LongTerm {
		longTerms = append(longTerms, fmt.Sprintf("%s(%.0f%%)", item.Name, item.Confidence*100))
	}
	avoids := make([]string, 0, len(profile.Avoid))
	for _, item := range profile.Avoid {
		avoids = append(avoids, item.Name)
	}

	var userContent strings.Builder
	userContent.WriteString("以下是一个用户的短视频兴趣画像（由规则聚合生成）：\n")
	userContent.WriteString("- 偏好：")
	userContent.WriteString(strings.Join(longTerms, "、"))
	userContent.WriteString("\n")
	if len(avoids) > 0 {
		userContent.WriteString("- 回避：")
		userContent.WriteString(strings.Join(avoids, "、"))
		userContent.WriteString("\n")
	}
	userContent.WriteString("请用 50 字以内的中文一句话概括这个用户的典型兴趣，不要重复标签原文，不要分点。")

	response, err := s.summaryGen.Chat(ctx, ai.ChatRequest{
		Task:        "profile.summary",
		Model:       s.summaryModel,
		Messages:    []ai.ChatMessage{{Role: "user", Content: userContent.String()}},
		Temperature: 0.3,
		MaxTokens:   120,
	})
	if err != nil {
		return "", err
	}

	summary := strings.TrimSpace(response.Text)
	// 如果模型把 prompt 原样回传或输出过长，降级回规则 summary
	if summary == "" || len(summary) > 200 {
		return "", nil
	}
	return summary, nil
}

func counterKey(accountID uint) string {
	return fmt.Sprintf("aiprofile:events:%d", accountID)
}

func collectTags(groups ...string) []string {
	seen := make(map[string]bool)
	tags := make([]string, 0)
	for _, group := range groups {
		if strings.TrimSpace(group) == "" {
			continue
		}
		items := strings.FieldsFunc(group, func(r rune) bool {
			return r == ',' || r == '，' || r == '、' || r == '|'
		})
		for _, item := range items {
			tag := strings.TrimSpace(strings.TrimPrefix(item, "#"))
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	return tags
}

func appendUnique(list []string, item string) []string {
	item = truncateRunes(strings.TrimSpace(item), maxEvidenceRunes)
	if item == "" {
		return list
	}
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}

func truncateRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func buildSummary(longTerm, avoid []Interest) string {
	parts := make([]string, 0, 2)
	if len(longTerm) > 0 {
		names := make([]string, 0, len(longTerm))
		for _, item := range longTerm {
			names = append(names, item.Name)
		}
		parts = append(parts, "偏好："+strings.Join(names, "、"))
	}
	if len(avoid) > 0 {
		names := make([]string, 0, len(avoid))
		for _, item := range avoid {
			names = append(names, item.Name)
		}
		parts = append(parts, "回避："+strings.Join(names, "、"))
	}
	return strings.Join(parts, "；")
}
