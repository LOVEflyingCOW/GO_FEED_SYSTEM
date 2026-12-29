package like

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
)

const (
	likeLockTTL     = 2 * time.Second
	likeLockRetries = 2
	likeCountTTL    = 10 * time.Minute
)

// LikePublisher 点赞消息发布接口，用于将点赞写操作异步解耦到消息队列
type LikePublisher interface {
	PublishLike(accountID, videoID uint) error
	PublishUnlike(accountID, videoID uint) error
}

type LikeService struct {
	likeRepository  LikeRepo
	videoRepository video.VideoRepo
	cache           LikeCache
	publisher       LikePublisher
}

// LikeCache 是点赞服务用到的缓存能力；*redis.Client 实现它，测试里用内存实现。
type LikeCache interface {
	Key(format string, args ...interface{}) string
	Lock(ctx context.Context, key, value string, ttl time.Duration, retries int) (bool, error)
	Unlock(ctx context.Context, key, value string) error
	TryLock(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	Get(ctx context.Context, key string) (string, error)
	Incr(ctx context.Context, key string) error
	Decr(ctx context.Context, key string) error
	Expire(ctx context.Context, key string, ttl time.Duration) error
}

func NewLikeService(likeRepository LikeRepo, videoRepository video.VideoRepo, cache *redis.Client) *LikeService {
	// nil 的 *redis.Client 不能直接放进接口字段：接口会变成“非 nil 的壳包着 nil 指针”
	var c LikeCache
	if cache != nil {
		c = cache
	}
	return newLikeService(likeRepository, videoRepository, c)
}

// NewLikeServiceWithCache 用任意缓存实现构建服务，供测试或替换存储时使用。
func NewLikeServiceWithCache(likeRepository LikeRepo, videoRepository video.VideoRepo, cache LikeCache) *LikeService {
	return newLikeService(likeRepository, videoRepository, cache)
}

func newLikeService(likeRepository LikeRepo, videoRepository video.VideoRepo, cache LikeCache) *LikeService {
	return &LikeService{
		likeRepository:  likeRepository,
		videoRepository: videoRepository,
		cache:           cache,
	}
}

// SetPublisher 注入消息发布器；未注入时点赞写操作走同步路径
func (ls *LikeService) SetPublisher(p LikePublisher) {
	ls.publisher = p
}

// acquireLikeLock 获取点赞分布式锁，返回释放函数；cache 未配置时返回 nil
func (ls *LikeService) acquireLikeLock(ctx context.Context, accountID, videoID uint) (func(), error) {
	if ls.cache == nil {
		return nil, nil
	}

	lockKey := ls.cache.Key("like:lock:%d:%d", accountID, videoID)
	token := fmt.Sprintf("%d-%d-%d", accountID, videoID, time.Now().UnixNano())

	ok, err := ls.cache.Lock(ctx, lockKey, token, likeLockTTL, likeLockRetries)
	if err != nil {
		logger.Warn("LikeService", "failed to acquire like lock: %v", err)
		return nil, err
	}
	if !ok {
		return nil, apierror.ErrSystemBusy
	}

	return func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := ls.cache.Unlock(unlockCtx, lockKey, token); err != nil {
			logger.Warn("LikeService", "failed to release like lock: %v", err)
		}
	}, nil
}

// LikeVideo 点赞视频
func (ls *LikeService) LikeVideo(ctx context.Context, accountID, videoID uint) (*LikeResponse, error) {
	// 校验视频是否存在
	_, err := ls.videoRepository.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrVideoNotFound
		}
		return nil, err
	}

	unlock, err := ls.acquireLikeLock(ctx, accountID, videoID)
	if err != nil {
		return nil, err
	}
	if unlock != nil {
		defer unlock()
	}

	// 判断用户是否已经点过赞
	exists, err := ls.likeRepository.ExistsLike(ctx, accountID, videoID)
	if err != nil {
		return nil, err
	}

	// 已经点过赞：直接返回
	if exists {
		likeCount, _ := ls.likeRepository.CountByVideoID(ctx, videoID)
		return &LikeResponse{
			VideoID:   videoID,
			LikeCount: likeCount,
			IsLiked:   true,
		}, nil
	}

	// 没点过赞：走正常点赞流程
	like := &Like{
		AccountID: accountID,
		VideoID:   videoID,
	}

	// 插入点赞记录并累加计数（同一个事务）。并发下同一用户的多个请求只有一个能插入成功，
	// 计数只在真正插入时才加一，避免“先查后插”窗口里的重复请求把点赞数刷高。
	inserted, err := ls.likeRepository.CreateLikeAndCount(ctx, like)
	if err != nil {
		return nil, err
	}
	if !inserted {
		likeCount, _ := ls.likeRepository.CountByVideoID(ctx, videoID)
		return &LikeResponse{
			VideoID:   videoID,
			LikeCount: likeCount,
			IsLiked:   true,
		}, nil
	}

	// Redis 缓存点赞数 +1（写前回填，避免缓存过期后从 0 起计数）
	if ls.cache != nil {
		ls.ensureLikeCount(ctx, videoID)
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		key := ls.cache.Key("video:%d:likes", videoID)
		_ = ls.cache.Incr(cacheCtx, key)
		_ = ls.cache.Expire(cacheCtx, key, likeCountTTL)
		cancel()
	}

	// 返回最新点赞数
	likeCount, _ := ls.likeRepository.CountByVideoID(ctx, videoID)
	return &LikeResponse{
		VideoID:   videoID,
		LikeCount: likeCount,
		IsLiked:   true,
	}, nil
}

// UnlikeVideo 取消点赞
func (ls *LikeService) UnlikeVideo(ctx context.Context, accountID, videoID uint) (*LikeResponse, error) {
	unlock, err := ls.acquireLikeLock(ctx, accountID, videoID)
	if err != nil {
		return nil, err
	}
	if unlock != nil {
		defer unlock()
	}

	// 删除点赞记录并递减计数（同一个事务）
	deleted, err := ls.likeRepository.DeleteLikeAndCount(ctx, accountID, videoID)
	if err != nil {
		return nil, err
	}
	if !deleted {
		return nil, apierror.ErrLikeNotFound
	}

	// Redis 缓存点赞数 -1（写前回填，避免缓存过期后从 0 起计数）
	if ls.cache != nil {
		ls.ensureLikeCount(ctx, videoID)
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		key := ls.cache.Key("video:%d:likes", videoID)
		_ = ls.cache.Decr(cacheCtx, key)
		_ = ls.cache.Expire(cacheCtx, key, likeCountTTL)
		cancel()
	}

	likeCount, _ := ls.likeRepository.CountByVideoID(ctx, videoID)

	return &LikeResponse{
		VideoID:   videoID,
		LikeCount: likeCount,
		IsLiked:   false,
	}, nil
}

// currentLikeCount 优先从 Redis 读取点赞数，缓存未命中或不可用时回退数据库
func (ls *LikeService) currentLikeCount(ctx context.Context, videoID uint) int64 {
	return ls.ensureLikeCount(ctx, videoID)
}

// ensureLikeCount 读取或回填点赞数：优先读 Redis，未命中则从 DB 加载并回填缓存，保证两者口径一致
func (ls *LikeService) ensureLikeCount(ctx context.Context, videoID uint) int64 {
	if ls.cache == nil {
		count, _ := ls.likeRepository.CountByVideoID(ctx, videoID)
		return count
	}

	key := ls.cache.Key("video:%d:likes", videoID)
	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	val, err := ls.cache.Get(cacheCtx, key)
	cancel()

	if err == nil {
		if n, err := strconv.ParseInt(val, 10, 64); err == nil {
			return n
		}
	}

	count, _ := ls.likeRepository.CountByVideoID(ctx, videoID)

	// 使用 SetNX 回填，避免并发写覆盖已有缓存值
	cacheCtx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
	_, _ = ls.cache.TryLock(cacheCtx, key, strconv.FormatInt(count, 10), likeCountTTL)
	cancel()

	return count
}

// LikeAsync 点赞快速路径：写入逻辑投递到消息队列异步处理，接口立即返回
// 未注入消息发布器时自动降级为同步 LikeVideo
func (ls *LikeService) LikeAsync(ctx context.Context, accountID, videoID uint) (*LikeResponse, error) {
	if ls.publisher == nil {
		return ls.LikeVideo(ctx, accountID, videoID)
	}

	// 快速校验视频是否存在，避免把明显非法的点赞写进队列
	_, err := ls.videoRepository.FindByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrVideoNotFound
		}
		return nil, err
	}

	// 已点赞直接返回，防止重复计数
	exists, err := ls.likeRepository.ExistsLike(ctx, accountID, videoID)
	if err == nil && exists {
		return &LikeResponse{
			VideoID:   videoID,
			LikeCount: ls.currentLikeCount(ctx, videoID),
			IsLiked:   true,
		}, nil
	}

	if err := ls.publisher.PublishLike(accountID, videoID); err != nil {
		logger.Warn("LikeService", "publish like failed, fallback to sync: %v", err)
		return ls.LikeVideo(ctx, accountID, videoID)
	}

	return &LikeResponse{
		VideoID:   videoID,
		LikeCount: ls.currentLikeCount(ctx, videoID) + 1,
		IsLiked:   true,
	}, nil
}

// UnlikeAsync 取消点赞快速路径：写入逻辑投递到消息队列异步处理，接口立即返回
func (ls *LikeService) UnlikeAsync(ctx context.Context, accountID, videoID uint) (*LikeResponse, error) {
	if ls.publisher == nil {
		return ls.UnlikeVideo(ctx, accountID, videoID)
	}

	exists, err := ls.likeRepository.ExistsLike(ctx, accountID, videoID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, apierror.ErrLikeNotFound
	}

	if err := ls.publisher.PublishUnlike(accountID, videoID); err != nil {
		logger.Warn("LikeService", "publish unlike failed, fallback to sync: %v", err)
		return ls.UnlikeVideo(ctx, accountID, videoID)
	}

	count := ls.currentLikeCount(ctx, videoID)
	if count > 0 {
		count--
	}

	return &LikeResponse{
		VideoID:   videoID,
		LikeCount: count,
		IsLiked:   false,
	}, nil
}

// PersistLike 真正执行点赞落库，供消息队列 Worker 调用
func (ls *LikeService) PersistLike(ctx context.Context, accountID, videoID uint) error {
	_, err := ls.LikeVideo(ctx, accountID, videoID)
	return err
}

// PersistUnlike 真正执行取消点赞落库，供消息队列 Worker 调用。
// 消息至少投递一次：重复收到的取消点赞不能再报错，否则会被当成失败重试到死信。
// 已经没有这条点赞时直接视为成功。
func (ls *LikeService) PersistUnlike(ctx context.Context, accountID, videoID uint) error {
	_, err := ls.UnlikeVideo(ctx, accountID, videoID)
	if errors.Is(err, apierror.ErrLikeNotFound) {
		return nil
	}
	return err
}

// GetLikeStatus 获取点赞状态
func (ls *LikeService) GetLikeStatus(ctx context.Context, accountID, videoID uint) (*LikeResponse, error) {
	isLiked, err := ls.likeRepository.ExistsLike(ctx, accountID, videoID)
	if err != nil {
		return nil, err
	}

	likeCount := ls.ensureLikeCount(ctx, videoID)

	return &LikeResponse{
		VideoID:   videoID,
		LikeCount: likeCount,
		IsLiked:   isLiked,
	}, nil
}

// ListLikes 获取用户点赞列表
func (ls *LikeService) ListLikes(ctx context.Context, accountID uint, cursor, limit int) (*LikeListResponse, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}

	likes, total, err := ls.likeRepository.FindByAccountID(ctx, accountID, cursor, limit)
	if err != nil {
		return nil, err
	}

	videoIDs := make([]uint, 0, len(likes))
	for _, like := range likes {
		videoIDs = append(videoIDs, like.VideoID)
	}

	videos, err := ls.videoRepository.FindByIDs(ctx, videoIDs)
	if err != nil {
		return nil, err
	}

	videoMap := make(map[uint]*video.Video)
	for _, v := range videos {
		videoMap[v.ID] = v
	}

	items := make([]*VideoItem, 0, len(likes))
	for _, like := range likes {
		if v, ok := videoMap[like.VideoID]; ok {
			items = append(items, &VideoItem{
				ID:           v.ID,
				AccountID:    v.AccountID,
				Username:     v.Username,
				Title:        v.Title,
				PlayURL:      v.PlayURL,
				CoverURL:     v.CoverURL,
				Duration:     v.Duration,
				Description:  v.Description,
				Tags:         v.Tags,
				ViewCount:    v.ViewCount,
				LikeCount:    v.LikeCount,
				CommentCount: v.CommentCount,
				CreatedAt:    v.CreatedAt.Format("2006-01-02 15:04:05"),
			})
		}
	}

	return &LikeListResponse{
		Videos: items,
		Total:  total,
	}, nil
}
