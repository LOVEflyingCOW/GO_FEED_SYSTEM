package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/airank"
	"feedsystem_video_go/internal/experiment"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/search"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"
)

const (
	CacheTTL = 5 * time.Minute
	HotTTL   = 30 * time.Minute
)

type CacheClient interface {
	Key(format string, args ...interface{}) string
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key string, value interface{}, ttl time.Duration) error
	ZAdd(ctx context.Context, key string, members ...interface{}) error
	ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error)
	ZRem(ctx context.Context, key string, members ...interface{}) error
}

type FeedService struct {
	videoRepo    video.VideoRepo
	accountRepo  account.AccountRepo
	likeRepo     like.LikeRepo
	socialRepo   social.SocialRepo
	cache        CacheClient
	localCache   *localCache
	baseURL      string
	searchEngine search.VideoSearcher
	quality      QualityProvider
	hybrid       HybridSearcher
	semantic     SemanticRecaller
	dimension    DimensionRecaller
	reranker     airank.Reranker

	// 重排窗口与后处理参数：默认 20 条、关闭作者打散与探索位。
	rerankTopN      int
	diversityWindow int
	explorePosition int

	// 在线实验与运行期开关：experiment 为 nil 表示全量；rerankDisabled 支持不停机回滚。
	experiment     *experiment.Split
	rerankDisabled atomic.Bool

	cacheWriteSem chan struct{}
	flight        feedFlight

	// 公开视频集合的版本号：内容变化时递增并进入缓存 key，旧缓存不再被读到。
	latestGen    atomic.Int64
	latestGenMu  sync.Mutex
	latestSyncAt atomic.Int64 // 上次与 Redis 对齐版本号的时间（UnixNano）
}

func NewFeedService(videoRepo video.VideoRepo, accountRepo account.AccountRepo, likeRepo like.LikeRepo, socialRepo social.SocialRepo, cache CacheClient, baseURL string) *FeedService {
	return &FeedService{
		videoRepo:     videoRepo,
		accountRepo:   accountRepo,
		likeRepo:      likeRepo,
		socialRepo:    socialRepo,
		cache:         cache,
		localCache:    newLocalCache(),
		baseURL:       baseURL,
		rerankTopN:    airank.DefaultMaxCandidates,
		cacheWriteSem: make(chan struct{}, maxCacheWriteConcurrency),
		flight:        feedFlight{m: make(map[string]*feedCall)},
	}
}

// SetSearchEngine 注入 ES 搜索引擎；未注入时搜索回退为 MySQL LIKE
func (fs *FeedService) SetSearchEngine(engine search.VideoSearcher) {
	fs.searchEngine = engine
}

// HybridSearcher 是混合检索能力的最小抽象，避免 feed 反向依赖 videoai。
type HybridSearcher interface {
	Search(ctx context.Context, keyword string, limit int) ([]uint, error)
	SearchWithFilter(ctx context.Context, keyword string, limit int, filter search.SearchFilter) ([]uint, error)
}

func (fs *FeedService) SetHybridSearcher(searcher HybridSearcher) {
	fs.hybrid = searcher
}

// SemanticRecaller 是首页画像向量召回的最小抽象，避免 feed 依赖具体向量索引。
type SemanticRecaller interface {
	Recall(ctx context.Context, accountID uint, limit int) ([]uint, error)
}

func (fs *FeedService) SetSemanticRecaller(recaller SemanticRecaller) {
	fs.semantic = recaller
}

// DimensionRecaller 是维度内容池召回的最小抽象，避免 feed 依赖具体池实现。
type DimensionRecaller interface {
	Recall(ctx context.Context, accountID uint, limit int) ([]uint, error)
}

func (fs *FeedService) SetDimensionRecaller(recaller DimensionRecaller) {
	fs.dimension = recaller
}

// QualityProvider 提供视频的降权系数；未注入时分值缺失，排序保持原逻辑。
type QualityProvider interface {
	QualityFactors(ctx context.Context, videoIDs []uint) (map[uint]float64, error)
}

func (fs *FeedService) SetQualityProvider(provider QualityProvider) {
	fs.quality = provider
}

// SetReranker 注入可替换的重排阶段；未注入时首页保持基线热度顺序。
func (fs *FeedService) SetReranker(reranker airank.Reranker) {
	fs.reranker = reranker
}

// SetRerankTuning 配置重排窗口与后处理：topN 限定重排条数，diversityWindow 限制同作者连续条数，
// explorePosition 在候选块内保留一个探索位（1 基，0 关闭）。
func (fs *FeedService) SetRerankTuning(topN, diversityWindow, explorePosition int) {
	if topN < airank.MinCandidates {
		topN = airank.MinCandidates
	}
	if topN > airank.MaxCandidates {
		topN = airank.MaxCandidates
	}
	fs.rerankTopN = topN
	if diversityWindow < 0 {
		diversityWindow = 0
	}
	fs.diversityWindow = diversityWindow
	if explorePosition < 0 {
		explorePosition = 0
	}
	fs.explorePosition = explorePosition
}

// SetExperiment 注入在线实验分流；nil 表示全量生效。
func (fs *FeedService) SetExperiment(split *experiment.Split) {
	fs.experiment = split
}

// ExperimentName 返回当前实验名；未配置实验时为空。
func (fs *FeedService) ExperimentName() string {
	if fs.experiment == nil {
		return ""
	}
	return fs.experiment.Name()
}

// ExperimentPercent 返回实验组百分比；未配置实验时为 0。
func (fs *FeedService) ExperimentPercent() int {
	if fs.experiment == nil {
		return 0
	}
	return fs.experiment.Percent()
}

// ExperimentVariant 返回账号所属分组；未配置实验时返回空串表示未分组。
func (fs *FeedService) ExperimentVariant(accountID uint) string {
	if fs.experiment == nil || accountID == 0 {
		return ""
	}
	return fs.experiment.Variant(accountID)
}

// SetRerankEnabled 在运行期开关重排，用于快速回滚；注入 reranker 前调用同样有效。
func (fs *FeedService) SetRerankEnabled(enabled bool) {
	fs.rerankDisabled.Store(!enabled)
}

// RerankEnabled 返回当前运行期开关状态。
func (fs *FeedService) RerankEnabled() bool {
	return !fs.rerankDisabled.Load()
}

const maxCacheWriteConcurrency = 256

const localCacheMaxItems = 4096

// localCacheEntry 本地内存缓存条目
type localCacheEntry struct {
	items    []FeedItem
	expireAt time.Time
}

// localCache 进程内 L1 缓存，避免热点数据反复穿透 Redis
type localCache struct {
	mu       sync.RWMutex
	items    map[string]localCacheEntry
	maxItems int
}

func newLocalCache() *localCache {
	return &localCache{items: make(map[string]localCacheEntry), maxItems: localCacheMaxItems}
}

func (lc *localCache) get(key string) ([]FeedItem, bool) {
	lc.mu.RLock()
	entry, ok := lc.items[key]
	lc.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expireAt) {
		lc.mu.Lock()
		delete(lc.items, key)
		lc.mu.Unlock()
		return nil, false
	}
	return entry.items, true
}

func (lc *localCache) set(key string, items []FeedItem, ttl time.Duration) {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	if _, exists := lc.items[key]; !exists && len(lc.items) >= lc.maxItems {
		lc.evictLocked()
	}

	lc.items[key] = localCacheEntry{items: items, expireAt: time.Now().Add(ttl)}

	if len(lc.items) > lc.maxItems {
		lc.evictLocked()
	}
}

func (lc *localCache) evictLocked() {
	now := time.Now()
	for k, v := range lc.items {
		if now.After(v.expireAt) {
			delete(lc.items, k)
		}
	}

	for len(lc.items) > lc.maxItems {
		var oldestKey string
		var oldestExpire time.Time
		first := true
		for k, v := range lc.items {
			if first || v.expireAt.Before(oldestExpire) {
				oldestKey = k
				oldestExpire = v.expireAt
				first = false
			}
		}
		if first {
			break
		}
		delete(lc.items, oldestKey)
	}
}

// feedCall 记录一次进行中的回源加载，供 singleflight 复用
type feedCall struct {
	wg    sync.WaitGroup
	items []FeedItem
	err   error
}

// feedFlight 对同一 cacheKey 的并发回源做去重，避免缓存击穿瞬间大量请求打库
type feedFlight struct {
	mu sync.Mutex
	m  map[string]*feedCall
}

func (g *feedFlight) Do(key string, fn func() ([]FeedItem, error)) ([]FeedItem, error) {
	g.mu.Lock()
	if c, ok := g.m[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.items, c.err
	}
	c := &feedCall{}
	c.wg.Add(1)
	g.m[key] = c
	g.mu.Unlock()

	c.items, c.err = fn()

	g.mu.Lock()
	delete(g.m, key)
	g.mu.Unlock()
	c.wg.Done()

	return c.items, c.err
}

// cacheKey 生成缓存 key；未配置 Redis 时退化为纯文本 key，仍可用于 L1 缓存
func (fs *FeedService) cacheKey(format string, args ...interface{}) string {
	if fs.cache != nil {
		return fs.cache.Key(format, args...)
	}
	return fmt.Sprintf(format, args...)
}

const (
	latestGenKey    = "feed:latest:gen" // 公开视频集合的版本号在 Redis 中的键
	latestSyncEvery = 2 * time.Second   // 多实例部署时与 Redis 对齐版本号的最小间隔
)

// InvalidateLatest 在公开视频集合变化后调用：发布、上下线、删除。
// 版本号进入 latest / tag / following 的缓存 key，旧缓存不再被读到，等 TTL 自然过期；
// 版本号同时写入 Redis，其他实例会在 latestSyncEvery 内对齐。
func (fs *FeedService) InvalidateLatest(ctx context.Context) {
	gen := time.Now().UnixNano()
	fs.latestGen.Store(gen)
	fs.latestSyncAt.Store(gen)

	if fs.cache != nil {
		setCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		_ = fs.cache.Set(setCtx, fs.cache.Key(latestGenKey), strconv.FormatInt(gen, 10), 0)
	}
}

// currentGen 返回当前应使用的版本号。本实例刚对齐过就直接用本地值；
// 否则最多每 latestSyncEvery 与 Redis 对齐一次，让多实例部署也能及时看到彼此的变更。
func (fs *FeedService) currentGen(ctx context.Context) int64 {
	if fs.cache == nil || time.Since(time.Unix(0, fs.latestSyncAt.Load())) < latestSyncEvery {
		return fs.latestGen.Load()
	}

	fs.latestGenMu.Lock()
	defer fs.latestGenMu.Unlock()
	now := time.Now()
	if now.Sub(time.Unix(0, fs.latestSyncAt.Load())) < latestSyncEvery {
		return fs.latestGen.Load() // 另一个协程刚刚对齐过
	}
	fs.latestSyncAt.Store(now.UnixNano())

	getCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	raw, err := fs.cache.Get(getCtx, fs.cache.Key(latestGenKey))
	if err != nil {
		return fs.latestGen.Load()
	}
	if remote, err := strconv.ParseInt(raw, 10, 64); err == nil && remote > fs.latestGen.Load() {
		fs.latestGen.Store(remote)
	}
	return fs.latestGen.Load()
}

// readFeedCache 先读 L1 本地缓存，未命中再读 L2 Redis，并将 Redis 结果回填到 L1
func (fs *FeedService) readFeedCache(ctx context.Context, cacheKey string, ttl time.Duration) ([]FeedItem, bool) {
	if items, ok := fs.localCache.get(cacheKey); ok {
		return items, true
	}

	if fs.cache == nil {
		return nil, false
	}

	cacheCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	cached, err := fs.cache.Get(cacheCtx, cacheKey)
	if err != nil || cached == "" {
		return nil, false
	}

	var items []FeedItem
	if err := decodeFeedItems(cached, &items); err != nil {
		return nil, false
	}

	fs.localCache.set(cacheKey, items, ttl)
	return items, true
}

// writeFeedCache 同时回写 L1 本地缓存与 L2 Redis；Redis 回写异步化且受并发上限约束
func (fs *FeedService) writeFeedCache(ctx context.Context, cacheKey string, items []FeedItem, ttl time.Duration) {
	fs.localCache.set(cacheKey, items, ttl)

	if fs.cache == nil {
		return
	}

	encoded, err := encodeFeedItems(items)
	if err != nil {
		return
	}

	// 非阻塞抢占一个回写名额；名额已满则本次丢弃，等待下次 miss 再回写，避免击穿时海量 goroutine
	select {
	case fs.cacheWriteSem <- struct{}{}:
	default:
		return
	}

	go func() {
		defer func() {
			<-fs.cacheWriteSem
			if r := recover(); r != nil {
				logger.Warn("FeedService", "panic in async redis cache write: %v", r)
			}
		}()

		writeCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := fs.cache.Set(writeCtx, cacheKey, encoded, ttl); err != nil {
			logger.Warn("FeedService", "failed to write redis cache: %v", err)
		}
	}()
}

func (fs *FeedService) GetFeed(ctx context.Context, req FeedRequest) (*FeedResponse, error) {
	if req.Limit <= 0 || req.Limit > 50 {
		req.Limit = 20
	}
	// 键集翻页没有游标就是首页，与偏移量 0 的查询相同
	if req.Keyset && req.Before.ID == 0 {
		req.Keyset = false
		req.Cursor = 0
	}

	switch req.Type {
	case "hot":
		return fs.getHotFeed(ctx, req)
	case "following":
		return fs.getFollowingFeed(ctx, req)
	case "tag":
		return fs.getTagFeed(ctx, req)
	case "search":
		return fs.searchFeed(ctx, req)
	default:
		return fs.getLatestFeed(ctx, req)
	}
}

func (fs *FeedService) getLatestFeed(ctx context.Context, req FeedRequest) (*FeedResponse, error) {
	offset := 0
	if !req.Keyset {
		offset = int(req.Cursor)
		if offset < 0 {
			offset = 0
		}
	}
	cacheKey := fs.cacheKey("feed:latest:%d:%s:%d:%d", req.AccountID, pageToken(req), req.Limit, fs.currentGen(ctx))
	if items, ok := fs.readFeedCache(ctx, cacheKey, CacheTTL); ok {
		return pageResponse(items, len(items) == req.Limit, req, offset), nil
	}

	var hasMore bool
	items, err := fs.flight.Do(cacheKey, func() ([]FeedItem, error) {
		var videos []*video.Video
		var err error
		if req.Keyset {
			videos, err = fs.videoRepo.FindLatestBefore(ctx, req.Limit, req.Before.CreatedAt, req.Before.ID)
		} else {
			// cursor 是已经翻过的条数：同一页不同 cursor 不会拿到同一批视频
			videos, err = fs.videoRepo.FindLatest(ctx, req.Limit, offset)
		}
		if err != nil {
			return nil, err
		}
		hasMore = len(videos) == req.Limit

		built, err := fs.buildFeedItems(ctx, videos, req.AccountID)
		if err != nil {
			return nil, err
		}

		fs.writeFeedCache(ctx, cacheKey, built, CacheTTL)
		return built, nil
	})
	if err != nil {
		return nil, err
	}

	return pageResponse(items, hasMore, req, offset), nil
}

// pageToken 标识一页在流里的位置并进入缓存 key：键集翻页用游标本身，旧的偏移量翻页用 "o<offset>"。
// 两种翻页的位置不会互相撞 key，同一个位置也总是命中同一份缓存。
func pageToken(req FeedRequest) string {
	if req.Keyset {
		return encodeCursor(req.Before)
	}
	return "o" + strconv.FormatInt(req.Cursor, 10)
}

// pageResponse 组装一页的结果。首页两种翻页方式的查询相同，所以只要还有内容就同时给出 next_cursor；
// 客户端回传 v1_ 游标就走键集翻页，回传数字 next 就走旧的偏移量翻页，两种客户端互不影响。
func pageResponse(items []FeedItem, hasMore bool, req FeedRequest, offset int) *FeedResponse {
	resp := &FeedResponse{Items: items, HasMore: hasMore, NextCursor: nextCursor(items, hasMore)}
	if !req.Keyset {
		resp.Next = int64(offset) + int64(req.Limit)
	}
	return resp
}

func (fs *FeedService) getHotFeed(ctx context.Context, req FeedRequest) (*FeedResponse, error) {
	cacheKey := fs.cacheKey("feed:hot:%d:%d", req.AccountID, req.Limit)
	if items, ok := fs.readFeedCache(ctx, cacheKey, HotTTL); ok {
		return fs.hotResponse(ctx, req, items), nil
	}

	items, err := fs.flight.Do(cacheKey, func() ([]FeedItem, error) {
		videos, err := fs.videoRepo.FindLatest(ctx, req.Limit*2, 0)
		if err != nil {
			return nil, err
		}

		built, err := fs.buildFeedItems(ctx, videos, req.AccountID)
		if err != nil {
			return nil, err
		}

		built = fs.sortByHotScore(built)[:min(req.Limit, len(built))]

		fs.writeFeedCache(ctx, cacheKey, built, HotTTL)
		return built, nil
	})
	if err != nil {
		return nil, err
	}

	return fs.hotResponse(ctx, req, items), nil
}

// hotResponse 在热度缓存之外补充画像语义与维度池候选并重排，最终仍返回请求指定的条数。
func (fs *FeedService) hotResponse(ctx context.Context, req FeedRequest, items []FeedItem) *FeedResponse {
	items = fs.applyHotPersonalization(ctx, req.AccountID, req.Limit, items)
	if len(items) > req.Limit {
		items = items[:req.Limit]
	}
	return &FeedResponse{Items: items, HasMore: false, Next: 0}
}

// applyHotPersonalization 合并画像语义与维度池候选后复用现有重排；召回源失败时降级到热度基线。
func (fs *FeedService) applyHotPersonalization(ctx context.Context, accountID uint, limit int, items []FeedItem) []FeedItem {
	if !fs.canPersonalize(accountID, len(items)) {
		return items
	}

	// semantic 与 dimension 是两条互补召回源，任一失败只影响自己。
	// 未配置任何召回源时保持原来的重排行为。
	if fs.semantic == nil && fs.dimension == nil {
		return fs.applyRerank(ctx, accountID, "feed_hot", items)
	}

	ids := make([]uint, 0, limit*2)
	if fs.semantic != nil {
		semanticIDs, err := fs.semantic.Recall(ctx, accountID, limit)
		if err != nil {
			logger.Warn("FeedService", "semantic recall failed, skip semantic source: %v", err)
			// 没有维度召回兜底时保持既有语义：失败即回退热度基线。
			if fs.dimension == nil {
				return items
			}
		} else if len(semanticIDs) == 0 {
			// 画像无处可召回时，若维度召回也未配置则不做无信号重排。
			if fs.dimension == nil {
				return items
			}
		} else {
			ids = append(ids, semanticIDs...)
		}
	}
	if fs.dimension != nil {
		dimensionIDs, err := fs.dimension.Recall(ctx, accountID, limit)
		if err != nil {
			logger.Warn("FeedService", "dimension recall failed, skip dimension source: %v", err)
		} else {
			ids = append(ids, dimensionIDs...)
		}
	}
	if len(ids) == 0 {
		return items
	}

	merged, ok := fs.appendRecalledCandidates(ctx, accountID, items, ids)
	if !ok {
		return items
	}
	return fs.applyRerank(ctx, accountID, "feed_hot", merged)
}

// appendRecalledCandidates 只加载基线中不存在的视频，按召回顺序追加且不回写公共热度缓存。
func (fs *FeedService) appendRecalledCandidates(ctx context.Context, accountID uint, items []FeedItem, ids []uint) ([]FeedItem, bool) {
	seen := make(map[uint]bool, len(items)+len(ids))
	for _, item := range items {
		seen[item.VideoID] = true
	}
	missing := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		missing = append(missing, id)
	}
	if len(missing) == 0 {
		return items, true
	}

	videos, err := fs.videoRepo.FindByIDs(ctx, missing)
	if err != nil {
		logger.Warn("FeedService", "load recalled candidates failed: %v", err)
		return items, false
	}
	videos = reorderVideosByIDs(videos, missing)
	if len(videos) == 0 {
		return items, false
	}
	built, err := fs.buildFeedItems(ctx, videos, accountID)
	if err != nil || len(built) == 0 {
		return items, false
	}

	merged := make([]FeedItem, 0, len(items)+len(built))
	merged = append(merged, items...)
	merged = append(merged, built...)
	return merged, true
}

func (fs *FeedService) getFollowingFeed(ctx context.Context, req FeedRequest) (*FeedResponse, error) {
	if req.AccountID == 0 {
		return &FeedResponse{Items: []FeedItem{}, HasMore: false, Next: 0}, nil
	}

	offset := int(req.Cursor)
	if offset < 0 {
		offset = 0
	}
	cacheKey := fs.cacheKey("feed:following:%d:%s:%d:%d", req.AccountID, pageToken(req), req.Limit, fs.currentGen(ctx))
	if items, ok := fs.readFeedCache(ctx, cacheKey, CacheTTL); ok {
		return pageResponse(items, len(items) == req.Limit, req, offset), nil
	}

	items, err := fs.flight.Do(cacheKey, func() ([]FeedItem, error) {
		var followingIDs []uint
		if fs.socialRepo != nil {
			ids, err := fs.socialRepo.GetFollowingIDs(ctx, req.AccountID)
			if err != nil {
				logger.Warn("FeedService", "failed to get following: %v", err)
				return []FeedItem{}, nil
			}
			followingIDs = ids
		}

		if len(followingIDs) == 0 {
			return []FeedItem{}, nil
		}

		var videos []*video.Video
		var err error
		if req.Keyset {
			videos, err = fs.videoRepo.FindByAccountIDsBefore(ctx, followingIDs, req.Limit, req.Before.CreatedAt, req.Before.ID)
		} else {
			videos, err = fs.videoRepo.FindByAccountIDs(ctx, followingIDs, req.Limit, offset)
		}
		if err != nil {
			return nil, err
		}

		built, err := fs.buildFeedItems(ctx, videos, req.AccountID)
		if err != nil {
			return nil, err
		}

		fs.writeFeedCache(ctx, cacheKey, built, CacheTTL)
		return built, nil
	})
	if err != nil {
		return nil, err
	}

	return pageResponse(items, len(items) == req.Limit, req, offset), nil
}

func (fs *FeedService) getTagFeed(ctx context.Context, req FeedRequest) (*FeedResponse, error) {
	if req.Tag == "" {
		return fs.getLatestFeed(ctx, req)
	}

	cacheKey := fs.cacheKey("feed:tag:%s:%d:%d:%d:%d", req.Tag, req.AccountID, req.Cursor, req.Limit, fs.currentGen(ctx))
	if items, ok := fs.readFeedCache(ctx, cacheKey, CacheTTL); ok {
		return &FeedResponse{Items: items, HasMore: len(items) == req.Limit, Next: req.Cursor + int64(req.Limit)}, nil
	}

	items, err := fs.flight.Do(cacheKey, func() ([]FeedItem, error) {
		videos, err := fs.videoRepo.FindByTag(ctx, req.Tag, req.Limit, int(req.Cursor))
		if err != nil {
			logger.Warn("FeedService", "failed to find by tag: %v", err)
			return nil, err
		}

		built, err := fs.buildFeedItems(ctx, videos, req.AccountID)
		if err != nil {
			return nil, err
		}

		fs.writeFeedCache(ctx, cacheKey, built, CacheTTL)
		return built, nil
	})
	if err != nil {
		return nil, err
	}

	return &FeedResponse{
		Items:   items,
		HasMore: len(items) == req.Limit,
		Next:    req.Cursor + int64(req.Limit),
	}, nil
}

// applySearchFilter 按作者/标签/时间过滤视频，保证 MySQL 降级路径与 ES 结果语义一致。
// 标签采用"任一命中"语义，与 ES terms 查询保持一致。
func applySearchFilter(videos []*video.Video, filter search.SearchFilter) []*video.Video {
	if !filter.HasAny() {
		return videos
	}

	filtered := make([]*video.Video, 0, len(videos))
	for _, item := range videos {
		if item == nil {
			continue
		}
		if filter.AuthorID > 0 && item.AccountID != filter.AuthorID {
			continue
		}
		if filter.PublishedAfter != nil && item.CreatedAt.Before(*filter.PublishedAfter) {
			continue
		}
		if filter.PublishedBefore != nil && item.CreatedAt.After(*filter.PublishedBefore) {
			continue
		}
		if len(filter.Tags) > 0 && !hasAnyTag(item.Tags, filter.Tags) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

// hasAnyTag 判断逗号分隔的标签串是否命中任一目标标签（不区分大小写）。
func hasAnyTag(raw string, targets []string) bool {
	owned := make(map[string]bool)
	for _, tag := range strings.Split(raw, ",") {
		if tag = strings.TrimSpace(strings.ToLower(tag)); tag != "" {
			owned[tag] = true
		}
	}
	for _, target := range targets {
		if owned[strings.ToLower(strings.TrimSpace(target))] {
			return true
		}
	}
	return false
}

func (fs *FeedService) searchFeed(ctx context.Context, req FeedRequest) (*FeedResponse, error) {
	if req.Tag == "" {
		return &FeedResponse{Items: []FeedItem{}, HasMore: false, Next: 0}, nil
	}

	filter := search.SearchFilter{
		AuthorID:        req.FilterAuthorID,
		Tags:            req.FilterTags,
		PublishedAfter:  req.PublishedAfter,
		PublishedBefore: req.PublishedBefore,
	}

	// 首页关键词搜索走混合召回（关键词 + 向量 + RRF）；
	// 翻页仍走单路检索，避免两路召回的翻页语义不一致
	if fs.hybrid != nil && req.Cursor == 0 {
		if ids, err := fs.hybrid.SearchWithFilter(ctx, req.Tag, req.Limit, filter); err != nil {
			logger.Warn("FeedService", "hybrid search failed, fallback: %v", err)
		} else if len(ids) > 0 {
			videos, err := fs.videoRepo.FindByIDs(ctx, ids)
			if err != nil {
				logger.Warn("FeedService", "hybrid search load videos failed, fallback: %v", err)
			} else {
				videos = reorderVideosByIDs(videos, ids)
				videos = applySearchFilter(videos, filter)
				items, err := fs.buildFeedItems(ctx, videos, req.AccountID)
				if err != nil {
					logger.Warn("FeedService", "hybrid search build items failed, fallback: %v", err)
				} else {
					return &FeedResponse{
						Items:   items,
						HasMore: len(items) == req.Limit,
						Next:    req.Cursor + int64(req.Limit),
					}, nil
				}
			}
		}
	}

	var videos []*video.Video
	useES := fs.searchEngine != nil && fs.searchEngine.Available()

	if useES {
		var ids []uint
		var err error
		if filter.HasAny() {
			if filtered, ok := fs.searchEngine.(search.FilteredVideoSearcher); ok {
				ids, err = filtered.SearchVideosWithFilter(ctx, req.Tag, req.Limit, int(req.Cursor), filter)
			} else {
				ids, err = fs.searchEngine.SearchVideos(ctx, req.Tag, req.Limit, int(req.Cursor))
			}
		} else {
			ids, err = fs.searchEngine.SearchVideos(ctx, req.Tag, req.Limit, int(req.Cursor))
		}
		if err != nil {
			logger.Warn("FeedService", "elasticsearch search failed, fallback to mysql: %v", err)
			useES = false
		} else {
			videos, err = fs.videoRepo.FindByIDs(ctx, ids)
			if err != nil {
				logger.Warn("FeedService", "failed to load videos by ids: %v", err)
				useES = false
			} else {
				videos = reorderVideosByIDs(videos, ids)
			}
		}
	}

	if !useES {
		var err error
		videos, err = fs.videoRepo.Search(ctx, req.Tag, req.Limit, int(req.Cursor))
		if err != nil {
			logger.Warn("FeedService", "failed to search videos: %v", err)
			return nil, err
		}
	}

	// 兜底过滤：MySQL 检索不支持结构化条件，ES 结果也做一次一致性校验
	videos = applySearchFilter(videos, filter)

	items, err := fs.buildFeedItems(ctx, videos, req.AccountID)
	if err != nil {
		return nil, err
	}

	return &FeedResponse{
		Items:   items,
		HasMore: len(items) == req.Limit,
		Next:    req.Cursor + int64(req.Limit),
	}, nil
}

// reorderVideosByIDs 按 ES 返回的相关性顺序重排数据库查询结果
func reorderVideosByIDs(videos []*video.Video, ids []uint) []*video.Video {
	byID := make(map[uint]*video.Video, len(videos))
	for _, v := range videos {
		byID[v.ID] = v
	}

	ordered := make([]*video.Video, 0, len(ids))
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			ordered = append(ordered, v)
		}
	}
	return ordered
}

func (fs *FeedService) buildFeedItems(ctx context.Context, videos []*video.Video, accountID uint) ([]FeedItem, error) {
	if len(videos) == 0 {
		return []FeedItem{}, nil
	}

	accountIDMap := make(map[uint]bool)
	for _, v := range videos {
		accountIDMap[v.AccountID] = true
	}

	accountIDs := make([]uint, 0, len(accountIDMap))
	for id := range accountIDMap {
		accountIDs = append(accountIDs, id)
	}

	accounts, err := fs.accountRepo.FindByIDs(ctx, accountIDs)
	if err != nil {
		logger.Warn("FeedService", "failed to find accounts: %v", err)
		return []FeedItem{}, nil
	}

	accountMap := make(map[uint]*account.Account)
	for _, acc := range accounts {
		accountMap[acc.ID] = acc
	}

	likedMap := make(map[uint]bool)
	followingMap := make(map[uint]bool)
	if accountID > 0 {
		videoIDs := make([]uint, 0, len(videos))
		for _, v := range videos {
			videoIDs = append(videoIDs, v.ID)
		}
		likedMap, err = fs.likeRepo.FindLikedVideoIDs(ctx, accountID, videoIDs)
		if err != nil {
			logger.Warn("FeedService", "failed to find liked videos: %v", err)
			likedMap = map[uint]bool{}
		}

		// 是否关注也是按作者批量查一次，省掉前端逐个作者再问一遍
		if fs.socialRepo != nil {
			followingMap, err = fs.socialRepo.FilterFollowing(ctx, accountID, accountIDs)
			if err != nil {
				logger.Warn("FeedService", "failed to find following: %v", err)
				followingMap = map[uint]bool{}
			}
		}
	}

	items := make([]FeedItem, 0, len(videos))
	for _, v := range videos {
		acc, exists := accountMap[v.AccountID]
		if !exists {
			continue
		}

		isLiked := likedMap[v.ID]

		item := FeedItem{
			VideoID:      v.ID,
			AccountID:    v.AccountID,
			Username:     acc.Username,
			AvatarURL:    acc.AvatarURL,
			Title:        v.Title,
			VideoURL:     fs.baseURL + "/" + v.VideoPath,
			CoverURL:     fs.baseURL + "/" + v.CoverPath,
			Duration:     v.Duration,
			Description:  v.Description,
			Tags:         v.Tags,
			ViewCount:    v.ViewCount,
			LikeCount:    v.LikeCount,
			CommentCount: v.CommentCount,
			CreatedAt:    v.CreatedAt,
			IsLiked:      isLiked,
		}
		if accountID > 0 {
			isFollowing := followingMap[v.AccountID]
			item.IsFollowing = &isFollowing
		}
		items = append(items, item)
	}

	fs.applyQualityFactors(ctx, items)
	return items, nil
}

// applyQualityFactors 一次批量取回质量因子并写进内存中的 items。
// 取不到时保持 0，排序阶段按 1.0 处理，保证与改造前完全一致。
func (fs *FeedService) applyQualityFactors(ctx context.Context, items []FeedItem) {
	if fs.quality == nil || len(items) == 0 {
		return
	}

	videoIDs := make([]uint, 0, len(items))
	for _, item := range items {
		videoIDs = append(videoIDs, item.VideoID)
	}

	factors, err := fs.quality.QualityFactors(ctx, videoIDs)
	if err != nil {
		logger.Warn("FeedService", "failed to load quality factors: %v", err)
		return
	}

	for i := range items {
		if factor, ok := factors[items[i].VideoID]; ok {
			items[i].QualityFactor = factor
		}
	}
}

func (fs *FeedService) calculateHotScore(item FeedItem) int64 {
	age := time.Since(item.CreatedAt).Hours()
	decay := 1 / (1 + age/24)
	factor := item.QualityFactor
	if factor <= 0 {
		factor = 1.0
	}
	return int64(float64(item.LikeCount*2+item.CommentCount*5+item.ViewCount) * decay * factor)
}

func (fs *FeedService) sortByHotScore(items []FeedItem) []FeedItem {
	sort.Slice(items, func(i, j int) bool {
		return fs.calculateHotScore(items[i]) > fs.calculateHotScore(items[j])
	})
	return items
}

// canPersonalize 判断个性化召回是否可用；维度召回不强制依赖重排器。
func (fs *FeedService) canPersonalize(accountID uint, itemCount int) bool {
	if fs.rerankDisabled.Load() || accountID == 0 || itemCount < airank.MinCandidates {
		return false
	}
	return fs.experiment == nil || fs.experiment.Enrolled(accountID)
}

func (fs *FeedService) canRerank(accountID uint, itemCount int) bool {
	return fs.reranker != nil && fs.canPersonalize(accountID, itemCount)
}

// applyRerank 只调整首页前 N 条的顺序，失败时原样返回基线。
// 重排在缓存读出后执行，避免把个性化结果写进公共缓存，也让画像更新即时生效。
func (fs *FeedService) applyRerank(ctx context.Context, accountID uint, scene string, items []FeedItem) []FeedItem {
	if !fs.canRerank(accountID, len(items)) {
		return items
	}

	limit := len(items)
	if limit > fs.rerankTopN {
		limit = fs.rerankTopN
	}

	candidates := make([]airank.RankCandidate, 0, limit)
	candidateIDs := make([]uint, 0, limit)
	for _, item := range items[:limit] {
		candidates = append(candidates, airank.RankCandidate{
			ID:       item.VideoID,
			Title:    item.Title,
			Tags:     item.Tags,
			HotScore: item.LikeCount*2 + item.CommentCount*5 + item.ViewCount,
			AuthorID: item.AccountID,
		})
		candidateIDs = append(candidateIDs, item.VideoID)
	}

	ordered, err := fs.reranker.Rerank(ctx, airank.RankContext{
		AccountID:    accountID,
		Scene:        scene,
		CandidateIDs: candidateIDs,
	}, candidates)
	if err != nil || len(ordered) != limit {
		return items
	}

	byID := make(map[uint]FeedItem, limit)
	for _, item := range items[:limit] {
		byID[item.VideoID] = item
	}

	reranked := make([]FeedItem, 0, len(items))
	seen := make(map[uint]bool, limit)
	for _, id := range ordered {
		item, ok := byID[id]
		if !ok || seen[id] {
			return items
		}
		seen[id] = true
		reranked = append(reranked, item)
	}
	reranked = append(reranked, items[limit:]...)
	return fs.applyRankVariety(reranked, limit)
}

// applyRankVariety 在个性化块内做作者打散与探索位；尾部保持基线顺序。
func (fs *FeedService) applyRankVariety(items []FeedItem, span int) []FeedItem {
	if span > len(items) {
		span = len(items)
	}
	if fs.diversityWindow > 0 && span > 1 {
		block := diversifyByAuthor(items[:span], fs.diversityWindow)
		copy(items[:span], block)
	}
	if fs.explorePosition > 0 && fs.explorePosition <= span && len(items) > span {
		slot := fs.explorePosition - 1
		items[slot], items[span] = items[span], items[slot]
	}
	return items
}

// diversifyByAuthor 贪心选择下一个作者连续出现次数未超限的视频；
// 所有候选都受限时退回原顺序的第一条，保证结果始终是完整排列。
func diversifyByAuthor(block []FeedItem, maxConsecutive int) []FeedItem {
	if maxConsecutive <= 0 || len(block) < 2 {
		return block
	}

	remaining := append([]FeedItem(nil), block...)
	result := make([]FeedItem, 0, len(block))
	lastAuthor := uint(0)
	run := 0

	for len(remaining) > 0 {
		pick := -1
		for i, item := range remaining {
			if item.AccountID != lastAuthor || run < maxConsecutive {
				pick = i
				break
			}
		}
		if pick == -1 {
			pick = 0
		}

		item := remaining[pick]
		remaining = append(remaining[:pick], remaining[pick+1:]...)
		if item.AccountID == lastAuthor {
			run++
		} else {
			lastAuthor = item.AccountID
			run = 1
		}
		result = append(result, item)
	}
	return result
}

func containsTag(tags, tag string) bool {
	if tags == "" || tag == "" {
		return false
	}
	for _, t := range strings.Split(tags, ",") {
		if t == tag {
			return true
		}
	}
	return false
}

func encodeFeedItems(items []FeedItem) (string, error) {
	data, err := json.Marshal(items)
	return string(data), err
}

func decodeFeedItems(data string, items *[]FeedItem) error {
	return json.Unmarshal([]byte(data), items)
}

// BuildFeedItems 公开批量构建FeedItem方法（用于基准测试）
func (fs *FeedService) BuildFeedItems(ctx context.Context, videos []*video.Video, accountID uint) ([]FeedItem, error) {
	return fs.buildFeedItems(ctx, videos, accountID)
}

// SortByHotScore 公开热度排序方法（用于基准测试）
func (fs *FeedService) SortByHotScore(items []FeedItem) []FeedItem {
	return fs.sortByHotScore(items)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
