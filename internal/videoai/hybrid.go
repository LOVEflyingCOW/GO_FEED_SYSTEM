package videoai

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/search"
	"feedsystem_video_go/internal/videoai/vectorindex"
)

// ErrFilterUnsupported 表示检索实现不支持结构化过滤，调用方应降级到支持过滤的通道。
var ErrFilterUnsupported = errors.New("hybrid: searcher does not support filters")

// HybridSearcher 把关键词检索与向量检索的结果用 RRF 融合。
// 任一路失败都降级为另一路，保证搜索始终有结果可返回。
type HybridSearcher struct {
	provider ai.Provider
	keywords search.VideoSearcher
	vectors  vectorindex.Index

	// 可调检索参数：默认值与历史行为一致
	rrfK          int
	keywordWeight float64
	vectorWeight  float64

	cacheTTL time.Duration
	mu       sync.Mutex
	cache    map[string]hybridCacheEntry

	// synonyms 是同义词表：key 为原词，value 为可替换/扩展的词。
	synonyms map[string][]string
}

type hybridCacheEntry struct {
	ids      []uint
	expireAt time.Time
}

func NewHybridSearcher(provider ai.Provider, keywords search.VideoSearcher, vectors vectorindex.Index) *HybridSearcher {
	return &HybridSearcher{
		provider:      provider,
		keywords:      keywords,
		vectors:       vectors,
		rrfK:          60,
		keywordWeight: 1,
		vectorWeight:  1,
		cache:         make(map[string]hybridCacheEntry),
	}
}

// SetTuning 调整 RRF 参数与两路权重；k<=0 表示沿用默认值。
func (h *HybridSearcher) SetTuning(k int, keywordWeight, vectorWeight float64) {
	if k > 0 {
		h.rrfK = k
	}
	h.keywordWeight = keywordWeight
	h.vectorWeight = vectorWeight
}

// SetCacheTTL 开启检索结果缓存（含空结果）；<=0 表示关闭缓存。
func (h *HybridSearcher) SetCacheTTL(ttl time.Duration) {
	h.cacheTTL = ttl
}

// SetSynonyms 设置同义词表，用于扩展关键词召回。
// key 命中查询时，会把对应同义词追加到检索词后，提升口语化表达召回。
func (h *HybridSearcher) SetSynonyms(synonyms map[string][]string) {
	h.synonyms = synonyms
}

// Search 返回融合后的视频 ID，按相关性降序。
func (h *HybridSearcher) Search(ctx context.Context, keyword string, limit int) ([]uint, error) {
	return h.SearchWithFilter(ctx, keyword, limit, search.SearchFilter{})
}

// SearchWithFilter 支持作者/标签/时间过滤。
// 向量索引不携带元数据，过滤条件存在时只走关键词通道，避免返回不符合条件的向量召回结果。
func (h *HybridSearcher) SearchWithFilter(ctx context.Context, keyword string, limit int, filter search.SearchFilter) ([]uint, error) {
	if keyword == "" || limit <= 0 {
		return []uint{}, nil
	}

	expanded := h.expandKeyword(keyword)
	cacheKey := expanded + "|" + strconv.Itoa(limit) + "|" + filter.Key()
	if ids, ok := h.fromCache(cacheKey); ok {
		return ids, nil
	}

	keywordIDs, err := h.keywordRecall(ctx, expanded, limit, filter)
	if err != nil {
		return nil, err
	}

	var vectorIDs []uint
	if !filter.HasAny() {
		vectorIDs = h.vectorRecall(ctx, expanded, limit)
	}

	fused := vectorindex.FuseWeighted(keywordIDs, vectorIDs, h.rrfK, h.keywordWeight, h.vectorWeight)
	if len(fused) > limit {
		fused = fused[:limit]
	}
	h.toCache(cacheKey, fused)
	return fused, nil
}

// expandKeyword 按同义词表扩展检索词；只扩展命中的原词，保持其余部分不变。
func (h *HybridSearcher) expandKeyword(keyword string) string {
	if len(h.synonyms) == 0 {
		return keyword
	}
	terms := []string{keyword}
	seen := map[string]bool{keyword: true}
	for original, alternatives := range h.synonyms {
		if !strings.Contains(keyword, original) {
			continue
		}
		for _, alt := range alternatives {
			alt = strings.TrimSpace(alt)
			if alt == "" || seen[alt] {
				continue
			}
			seen[alt] = true
			terms = append(terms, alt)
		}
	}
	if len(terms) == 1 {
		return keyword
	}
	return strings.Join(terms, " ")
}

func (h *HybridSearcher) fromCache(key string) ([]uint, bool) {
	if h.cacheTTL <= 0 {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, ok := h.cache[key]
	if !ok || time.Now().After(entry.expireAt) {
		if ok {
			delete(h.cache, key)
		}
		return nil, false
	}
	return append([]uint(nil), entry.ids...), true
}

func (h *HybridSearcher) toCache(key string, ids []uint) {
	if h.cacheTTL <= 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	// 简单上限控制，避免无界增长；超过后清空重建，命中率影响可接受
	if len(h.cache) > 2048 {
		h.cache = make(map[string]hybridCacheEntry)
	}
	h.cache[key] = hybridCacheEntry{ids: append([]uint(nil), ids...), expireAt: time.Now().Add(h.cacheTTL)}
}

func (h *HybridSearcher) keywordRecall(ctx context.Context, keyword string, limit int, filter search.SearchFilter) ([]uint, error) {
	if h.keywords == nil || !h.keywords.Available() {
		return nil, nil
	}
	if filter.HasAny() {
		filtered, ok := h.keywords.(search.FilteredVideoSearcher)
		if !ok {
			return nil, ErrFilterUnsupported
		}
		ids, err := filtered.SearchVideosWithFilter(ctx, keyword, limit, 0, filter)
		if err != nil {
			logger.Printf("[VideoAI] hybrid filtered keyword recall failed: %v", err)
			return nil, err
		}
		return ids, nil
	}
	ids, err := h.keywords.SearchVideos(ctx, keyword, limit, 0)
	if err != nil {
		logger.Printf("[VideoAI] hybrid keyword recall failed: %v", err)
		return nil, nil
	}
	return ids, nil
}

func (h *HybridSearcher) vectorRecall(ctx context.Context, keyword string, limit int) []uint {
	if h.provider == nil || h.vectors == nil || h.vectors.Len() == 0 {
		return nil
	}

	embeddings, err := h.provider.Embed(ctx, []string{keyword})
	if err != nil {
		logger.Printf("[VideoAI] hybrid embed failed: %v", err)
		return nil
	}
	if len(embeddings) == 0 || len(embeddings[0]) == 0 {
		return nil
	}

	matches, err := h.vectors.Search(ctx, embeddings[0], limit)
	if err != nil {
		logger.Printf("[VideoAI] hybrid vector search failed: %v", err)
		return nil
	}

	ids := make([]uint, 0, len(matches))
	for _, match := range matches {
		ids = append(ids, match.VideoID)
	}
	return ids
}

// ProfileVectorProvider 由画像模块实现，避免检索层依赖画像存储细节。
type ProfileVectorProvider interface {
	ProfileVector(ctx context.Context, accountID uint) ([]float32, error)
}

// ProfileSemanticRecaller 用用户兴趣向量检索视频向量，为首页提供个性化语义候选。
type ProfileSemanticRecaller struct {
	profiles ProfileVectorProvider
	vectors  vectorindex.Index
}

func NewProfileSemanticRecaller(profiles ProfileVectorProvider, vectors vectorindex.Index) *ProfileSemanticRecaller {
	return &ProfileSemanticRecaller{profiles: profiles, vectors: vectors}
}

// Recall 按画像与视频的余弦相似度返回去重后的视频 ID；空画像和空索引返回空结果。
func (r *ProfileSemanticRecaller) Recall(ctx context.Context, accountID uint, limit int) ([]uint, error) {
	if r.profiles == nil || r.vectors == nil || accountID == 0 || limit <= 0 || r.vectors.Len() == 0 {
		return []uint{}, nil
	}
	vector, err := r.profiles.ProfileVector(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if len(vector) == 0 {
		return []uint{}, nil
	}
	matches, err := r.vectors.Search(ctx, vector, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(matches))
	for _, match := range matches {
		ids = append(ids, match.VideoID)
	}
	return ids, nil
}
