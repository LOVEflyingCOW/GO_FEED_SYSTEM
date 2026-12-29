package video

import (
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"strings"
	"time"
	"unicode/utf8"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/media"
	"feedsystem_video_go/internal/moderation"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/search"

	"gorm.io/gorm"
)

// TimelineService 定义时间线服务接口
type TimelineService interface {
	AddToTimeline(ctx context.Context, videoID uint) error
}

// TimelineRemover 是可选能力：视频转为非公开时从公共时间线移除。
type TimelineRemover interface {
	RemoveFromTimeline(ctx context.Context, videoID uint) error
}

// PopularityPublisher 热度消息发布接口，用于将观看等行为异步投递到热度队列
type PopularityPublisher interface {
	PublishView(videoID, accountID uint) error
}

// SearchIndexer 搜索索引同步接口，由搜索引擎实现，用于视频上下线时同步文档
type SearchIndexer interface {
	IndexVideo(ctx context.Context, doc search.VideoDoc) error
	DeleteVideo(ctx context.Context, videoID uint) error
}

// MediaProcessor 媒体处理接口，用于视频上传后异步转码/水印/内容理解
type MediaProcessor interface {
	Process(ctx context.Context, task media.ProcessTask) error
}

// ContentAnalyzePublisher 把视频交给 AI 内容分析。
// 由 videoai.Submitter 实现：MQ 可用则投递，不可用则标记 skipped。
type ContentAnalyzePublisher interface {
	Submit(ctx context.Context, videoID uint) error
}

// VectorRemover 在视频转为非公开时从向量索引清除，避免私密内容出现在相似视频或混合检索里。
// 由 vectorindex.Index 实现。
type VectorRemover interface {
	Delete(ctx context.Context, videoID uint) error
}

// FeedInvalidator 让 feed 缓存失效。公开视频集合发生变化（发布、上下线、删除）后必须调用，
// 否则“最新”流要等缓存过期才会反映变化。
type FeedInvalidator interface {
	InvalidateLatest(ctx context.Context)
}

const (
	maxTitleLength       = 100 // 与 videos.title 的 varchar(255) 留出余量
	maxDescriptionLength = 2000
	maxTagsLength        = 512 // 与 videos.tags 的 varchar(512) 对齐
)

type VideoService struct {
	videoRepository     VideoRepo
	accountRepo         account.AccountRepo
	uploadService       *UploadService
	baseURL             string
	timeline            TimelineService //添加时间线服务字段
	popularityPublisher PopularityPublisher
	searchIndexer       SearchIndexer
	mediaProcessor      MediaProcessor
	moderationAuditor   moderation.Auditor
	contentAnalyzer     ContentAnalyzePublisher
	vectorRemover       VectorRemover
	feedInvalidator     FeedInvalidator
	viewDeduper         ViewDeduper
}

func NewVideoService(videoRepository VideoRepo, accountRepo account.AccountRepo, uploadService *UploadService, baseURL string, timeline TimelineService) *VideoService {
	return &VideoService{
		videoRepository: videoRepository,
		accountRepo:     accountRepo,
		uploadService:   uploadService,
		baseURL:         baseURL,
		timeline:        timeline, //传入时间线服务
		// 没有注入 Redis 时先在进程内去重，避免同一个视频被反复计数
		viewDeduper: newMemoryViewDeduper(),
	}
}

// SetViewDeduper 注入播放去重器；未注入时用进程内去重。
func (vs *VideoService) SetViewDeduper(d ViewDeduper) {
	if d != nil {
		vs.viewDeduper = d
	}
}

// SetPopularityPublisher 注入热度消息发布器；未注入时观看行为不发布热度事件
func (vs *VideoService) SetPopularityPublisher(p PopularityPublisher) {
	vs.popularityPublisher = p
}

// SetSearchIndexer 注入搜索索引同步器；未注入时视频上下线不同步搜索引擎
func (vs *VideoService) SetSearchIndexer(indexer SearchIndexer) {
	vs.searchIndexer = indexer
}

// SetMediaProcessor 注入媒体处理器；未注入时视频上传后不做转码/水印/内容理解
func (vs *VideoService) SetMediaProcessor(processor MediaProcessor) {
	vs.mediaProcessor = processor
}

// SetModerationAuditor 注入机器审核器；未注入时视频上传后不做内容审核
func (vs *VideoService) SetModerationAuditor(auditor moderation.Auditor) {
	vs.moderationAuditor = auditor
}

// SetContentAnalyzer 注入 AI 内容分析提交器；未注入时上传后不触发 AI 分析
func (vs *VideoService) SetContentAnalyzer(analyzer ContentAnalyzePublisher) {
	vs.contentAnalyzer = analyzer
}

// SetVectorRemover 注入向量索引删除能力；未注入时转非公开视频依赖查询侧过滤
func (vs *VideoService) SetVectorRemover(remover VectorRemover) {
	vs.vectorRemover = remover
}

// SetFeedInvalidator 注入 feed 缓存失效能力；未注入时 feed 依赖缓存过期
func (vs *VideoService) SetFeedInvalidator(invalidator FeedInvalidator) {
	vs.feedInvalidator = invalidator
}

// invalidatePublicFeeds 在公开视频集合变化后让 feed 缓存立即失效
func (vs *VideoService) invalidatePublicFeeds(ctx context.Context) {
	if vs.feedInvalidator != nil {
		vs.feedInvalidator.InvalidateLatest(ctx)
	}
}

// validateUploadParams 校验标题、简介、标签的长度，避免超长内容触发数据库截断错误
func validateUploadParams(title, description, tags string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return apierror.ErrTitleRequired
	}
	if utf8.RuneCountInString(title) > maxTitleLength {
		return apierror.ErrContentTooLong
	}
	if utf8.RuneCountInString(description) > maxDescriptionLength {
		return apierror.ErrContentTooLong
	}
	if len(tags) > maxTagsLength {
		return apierror.ErrContentTooLong
	}
	return nil
}

// UploadVideo 上传视频
func (vs *VideoService) UploadVideo(
	ctx context.Context,
	accountID uint,
	title, description, tags, visibility string,
	videoFile *multipart.FileHeader,
	coverFile *multipart.FileHeader,
) (*UploadVideoResponse, error) {
	// 1. 必传参数校验
	if err := validateUploadParams(title, description, tags); err != nil {
		return nil, err
	}
	visibility, err := NormalizeVisibility(visibility)
	if err != nil {
		return nil, err
	}

	// 2. 自动生成标签
	if tags == "" {
		tags = ExtractTags(title + " " + description)
	}

	// 3. 查询用户信息（业务需要）
	acc, err := vs.accountRepo.FindByID(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("获取用户信息失败: %w", err)
	}

	// 4. 执行上传
	resp, err := vs.uploadService.UploadVideo(
		ctx, accountID, acc.Username, title, description, tags, visibility, videoFile, coverFile,
	)
	if err != nil {
		return nil, err
	}

	// 5. 只有公开视频进入公共时间线（不阻塞响应）
	if IsPublic(visibility) {
		go func(vid uint) {
			if vs.timeline != nil {
				_ = vs.timeline.AddToTimeline(context.Background(), vid)
			}
		}(resp.VideoID)
	}

	// 6. 仅公开视频异步同步到搜索引擎（不阻塞响应，失败仅记录警告）
	go func() {
		if vs.searchIndexer == nil || !IsPublic(visibility) {
			return
		}
		doc := search.VideoDoc{
			ID:          resp.VideoID,
			AccountID:   accountID,
			Username:    acc.Username,
			Title:       resp.Title,
			TitlePinyin: search.ToPinyin(resp.Title),
			Description: resp.Description,
			Tags:        resp.Tags,
			TagsPinyin:  search.ToPinyin(resp.Tags),
			Visibility:  visibility,
			CreatedAt:   time.Now(),
		}
		if err := vs.searchIndexer.IndexVideo(context.Background(), doc); err != nil {
			logger.Printf("[WARN] [VideoService] failed to index video to search engine: %v", err)
		}
	}()

	// 7. 异步触发媒体处理（转码多码率、HLS/DASH、水印、竖屏适配、内容理解）
	go func() {
		if vs.mediaProcessor == nil {
			return
		}
		task := media.ProcessTask{
			VideoID:     resp.VideoID,
			VideoPath:   resp.VideoPath,
			Title:       resp.Title,
			Description: resp.Description,
			Tags:        resp.Tags,
		}
		if err := vs.mediaProcessor.Process(context.Background(), task); err != nil {
			logger.Printf("[WARN] [VideoService] failed to process media: %v", err)
		}
	}()

	// 8. 异步机器内容审核（可选，未注入审核器时跳过）
	go func() {
		if vs.moderationAuditor == nil {
			return
		}
		content := resp.Title + " " + resp.Description + " " + resp.Tags
		vs.moderationAuditor.AuditContent(context.Background(), moderation.TargetVideo, resp.VideoID, content)
	}()

	// 9. 异步投递 AI 内容分析（可选，未注入时跳过）
	// 只投递消息，绝不在这里同步调用模型：上传耗时不能随模型变慢。
	go func() {
		if vs.contentAnalyzer == nil {
			return
		}
		if err := vs.contentAnalyzer.Submit(context.Background(), resp.VideoID); err != nil {
			logger.Printf("[WARN] [VideoService] failed to submit ai analysis for video %d: %v", resp.VideoID, err)
		}
	}()

	// 10. 公开视频进入 feed，缓存立即失效
	if IsPublic(visibility) {
		vs.invalidatePublicFeeds(ctx)
	}

	return resp, nil
}

// UpdateVisibility 修改视频可见性；只有作者本人可操作。
func (vs *VideoService) UpdateVisibility(ctx context.Context, videoID, accountID uint, visibility string) error {
	normalized, err := NormalizeVisibility(visibility)
	if err != nil {
		return err
	}

	item, err := vs.videoRepository.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apierror.ErrVideoNotFound
		}
		return err
	}
	// 不区分「不存在」与「无权限」，避免泄露他人私密视频是否存在。
	if item.AccountID != accountID {
		return apierror.ErrVideoNotFound
	}

	if err := vs.videoRepository.UpdateVideo(ctx, videoID, map[string]interface{}{"visibility": normalized}); err != nil {
		return err
	}
	item.Visibility = normalized

	// 公开与非公开之间切换，feed 的可见内容都变了
	vs.invalidatePublicFeeds(ctx)

	if vs.timeline != nil {
		if IsPublic(normalized) {
			_ = vs.timeline.AddToTimeline(ctx, videoID)
		} else if remover, ok := vs.timeline.(TimelineRemover); ok {
			_ = remover.RemoveFromTimeline(ctx, videoID)
		}
	}

	if vs.searchIndexer != nil {
		if IsPublic(normalized) {
			_ = vs.searchIndexer.IndexVideo(ctx, search.VideoDoc{
				ID:           item.ID,
				AccountID:    item.AccountID,
				Username:     item.Username,
				Title:        item.Title,
				TitlePinyin:  search.ToPinyin(item.Title),
				Description:  item.Description,
				Tags:         item.Tags,
				TagsPinyin:   search.ToPinyin(item.Tags),
				ViewCount:    item.ViewCount,
				LikeCount:    item.LikeCount,
				CommentCount: item.CommentCount,
				Visibility:   normalized,
				CreatedAt:    item.CreatedAt,
			})
		} else {
			_ = vs.searchIndexer.DeleteVideo(ctx, videoID)
			if vs.vectorRemover != nil {
				_ = vs.vectorRemover.Delete(ctx, videoID)
			}
		}
	}
	return nil
}

// GetVideo 获取视频详情
func (vs *VideoService) GetVideo(ctx context.Context, videoID uint, requestAccountID uint) (*GetVideoResponse, error) {
	video, err := vs.videoRepository.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrVideoNotFound
		}
		return nil, err
	}
	// 私密视频只允许作者本人查看；统一返回「不存在」避免泄露。
	if video.Visibility == VisibilityPrivate && video.AccountID != requestAccountID {
		return nil, apierror.ErrVideoNotFound
	}

	// 读取详情不改变播放数：播放由 ReportView 上报，避免每次打开详情都让计数加一。
	acc, err := vs.accountRepo.FindByID(ctx, video.AccountID)
	if err != nil {
		return nil, err
	}

	return &GetVideoResponse{
		ID:           video.ID,
		AccountID:    video.AccountID,
		Username:     acc.Username,
		AvatarURL:    acc.AvatarURL,
		Title:        video.Title,
		VideoURL:     vs.baseURL + "/" + video.VideoPath,
		CoverURL:     vs.baseURL + "/" + video.CoverPath,
		Duration:     video.Duration,
		Description:  video.Description,
		Tags:         video.Tags,
		ViewCount:    video.ViewCount,
		LikeCount:    video.LikeCount,
		CommentCount: video.CommentCount,
		CreatedAt:    video.CreatedAt,
	}, nil
}

// ListVideos 获取用户视频列表（优化后，避免N+1查询）
func (vs *VideoService) ListVideos(ctx context.Context, accountID uint, page, limit int) (*ListVideoResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	// 查询视频（1次查询）
	videos, total, err := vs.videoRepository.FindByAccountID(ctx, accountID, page, limit)
	if err != nil {
		return nil, err
	}

	if len(videos) == 0 {
		return &ListVideoResponse{
			Videos: []GetVideoResponse{},
			Total:  total,
		}, nil
	}

	// 收集所有需要查询的用户ID
	accountIDMap := make(map[uint]bool)
	for _, v := range videos {
		accountIDMap[v.AccountID] = true
	}

	// 将map转换为切片
	accountIDs := make([]uint, 0, len(accountIDMap))
	for id := range accountIDMap {
		accountIDs = append(accountIDs, id)
	}

	// 批量查询所有用户（1次查询）
	accountMap := make(map[uint]*account.Account)
	if len(accountIDs) > 0 {
		accounts, err := vs.accountRepo.FindByIDs(ctx, accountIDs)
		if err != nil {
			logger.Warn("VideoService", "failed to find accounts: %v", err)
		} else {
			for _, acc := range accounts {
				accountMap[acc.ID] = acc
			}
		}
	}

	// 组装响应（无需额外查询）
	videoResponses := make([]GetVideoResponse, 0, len(videos))
	for _, v := range videos {
		acc, exists := accountMap[v.AccountID]
		if !exists || acc == nil {
			continue
		}
		videoResponses = append(videoResponses, GetVideoResponse{
			ID:           v.ID,
			AccountID:    v.AccountID,
			Username:     acc.Username,
			AvatarURL:    acc.AvatarURL,
			Title:        v.Title,
			VideoURL:     vs.baseURL + "/" + v.VideoPath,
			CoverURL:     vs.baseURL + "/" + v.CoverPath,
			Duration:     v.Duration,
			Description:  v.Description,
			Tags:         v.Tags,
			ViewCount:    v.ViewCount,
			LikeCount:    v.LikeCount,
			CommentCount: v.CommentCount,
			CreatedAt:    v.CreatedAt,
		})
	}

	return &ListVideoResponse{
		Videos: videoResponses,
		Total:  total,
	}, nil
}

// ReportView 上报视频播放。同一观众在 ViewCountWindow 内对同一视频的重复播放只计一次，
// 返回这次有没有被计入。
func (vs *VideoService) ReportView(ctx context.Context, videoID, accountID uint, clientIP string) (bool, error) {
	if _, err := vs.videoRepository.FindByID(ctx, videoID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, apierror.ErrVideoNotFound
		}
		return false, err
	}

	if vs.viewDeduper != nil {
		first, err := vs.viewDeduper.FirstSeen(ctx, viewKey(videoID, accountID, clientIP), ViewCountWindow)
		if err != nil {
			logger.Printf("[WARN] [VideoService] view dedupe unavailable, counting anyway: %v", err)
		} else if !first {
			return false, nil
		}
	}

	if err := vs.videoRepository.IncreaseViewCount(ctx, videoID); err != nil {
		return false, err
	}

	if vs.popularityPublisher != nil {
		if err := vs.popularityPublisher.PublishView(videoID, accountID); err != nil {
			logger.Printf("[WARN] [VideoService] failed to publish view popularity: %v", err)
		}
	}
	return true, nil
}

// DeleteVideo 删除视频：只有作者本人可以删除，非作者一律 403。
// 仓库层会在同一事务里清掉这条视频的点赞、评论和相关的视频消息。
func (vs *VideoService) DeleteVideo(ctx context.Context, videoID, accountID uint) error {
	video, err := vs.videoRepository.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apierror.ErrVideoNotFound
		}
		return err
	}

	if video.AccountID != accountID {
		return apierror.ErrAccessDenied
	}

	if err := vs.videoRepository.DeleteVideo(ctx, videoID); err != nil {
		return err
	}

	if remover, ok := vs.timeline.(TimelineRemover); ok {
		_ = remover.RemoveFromTimeline(ctx, videoID)
	}
	vs.invalidatePublicFeeds(ctx)

	// 同步删除搜索引擎文档与向量索引（异步，失败不影响业务）
	go func() {
		if vs.searchIndexer != nil {
			if err := vs.searchIndexer.DeleteVideo(context.Background(), videoID); err != nil {
				logger.Printf("[WARN] [VideoService] failed to delete video from search engine: %v", err)
			}
		}
		if vs.vectorRemover != nil {
			if err := vs.vectorRemover.Delete(context.Background(), videoID); err != nil {
				logger.Printf("[WARN] [VideoService] failed to remove video from vector index: %v", err)
			}
		}
	}()

	if vs.uploadService == nil {
		return nil
	}
	return vs.uploadService.DeleteVideoFiles(video.VideoPath, video.CoverPath)
}
