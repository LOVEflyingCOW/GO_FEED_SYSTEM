package vectorindex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"feedsystem_video_go/internal/config"

	"github.com/elastic/go-elasticsearch/v8"
)

// DefaultVectorIndexSuffix 是未显式配置向量索引名时追加到搜索索引后的后缀。
const DefaultVectorIndexSuffix = "_vectors"

// ESIndex 是基于 Elasticsearch dense_vector 的 kNN 索引实现。
// 与 LocalIndex 保持同一套语义：一个视频可有多段向量，每段写成一条文档，
// 文档 ID 形如 "12:0"；检索后按 video_id 取最高分去重。
// 索引映射在首次写入时按向量维度懒创建，维度固定后不再变化。
type ESIndex struct {
	client *elasticsearch.Client
	index  string

	ensureMu sync.Mutex

	mu     sync.RWMutex
	dim    int   // 索引维度；0 表示未知（索引还没建立映射）
	ready  bool  // 是否已确认索引状态
	exists bool  // 索引是否存在
	count  int64 // 视频条数缓存，-1 表示失效
}

// NewESIndex 创建 ES 向量索引。地址为空或连接探测失败时返回错误，
// 由调用方决定是否回退到 LocalIndex。
func NewESIndex(cfg config.ElasticsearchConfig, index string) (*ESIndex, error) {
	if len(cfg.Addresses) == 0 {
		return nil, fmt.Errorf("elasticsearch addresses not configured")
	}

	esc := elasticsearch.Config{Addresses: cfg.Addresses}
	if cfg.Username != "" {
		esc.Username = cfg.Username
		esc.Password = cfg.Password
	}
	client, err := elasticsearch.NewClient(esc)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(index)
	if name == "" {
		base := cfg.Index
		if base == "" {
			base = "feedsystem_videos"
		}
		name = base + DefaultVectorIndexSuffix
	}

	e := &ESIndex{client: client, index: name, count: -1}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := e.Ping(ctx); err != nil {
		return nil, err
	}
	return e, nil
}

// IndexName 返回实际使用的索引名，供启动日志核对。
func (e *ESIndex) IndexName() string {
	return e.index
}

func (e *ESIndex) Ping(ctx context.Context) error {
	res, err := e.client.Ping(e.client.Ping.WithContext(ctx))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return fmt.Errorf("elasticsearch ping failed: %s", res.String())
	}
	return nil
}

func (e *ESIndex) Upsert(ctx context.Context, videoID uint, vector []float32) error {
	return e.UpsertSegments(ctx, videoID, [][]float32{vector})
}

func (e *ESIndex) UpsertSegments(ctx context.Context, videoID uint, vectors [][]float32) error {
	if videoID == 0 {
		return nil
	}

	segments, dim := normalizeSegments(vectors)
	if len(segments) == 0 {
		return e.Delete(ctx, videoID)
	}

	if err := e.ensure(ctx, dim); err != nil {
		return err
	}
	// 换过 embedding 模型时维度不再匹配，旧向量直接跳过，不影响主链路
	if known := e.dimension(); known > 0 && known != dim {
		return nil
	}

	if err := e.deleteByVideos(ctx, []uint{videoID}); err != nil {
		return err
	}
	if err := e.bulkWrite(ctx, videoID, segments); err != nil {
		return err
	}
	e.invalidateCount()
	return nil
}

// UpsertBatch 批量写入单段向量，回填时每批只做一次删除与一次 bulk。
func (e *ESIndex) UpsertBatch(ctx context.Context, vectors map[uint][]float32) error {
	if len(vectors) == 0 {
		return nil
	}

	dim := 0
	for _, vector := range vectors {
		if len(vector) > 0 {
			dim = len(vector)
			break
		}
	}
	if dim == 0 {
		return nil
	}

	if err := e.ensure(ctx, dim); err != nil {
		return err
	}
	known := e.dimension()

	ids := make([]uint, 0, len(vectors))
	filtered := make(map[uint][][]float32, len(vectors))
	for id, vector := range vectors {
		if id == 0 || len(vector) != dim {
			continue
		}
		if known > 0 && known != dim {
			continue
		}
		ids = append(ids, id)
		filtered[id] = [][]float32{normalize(vector)}
	}
	if len(filtered) == 0 {
		return nil
	}

	if err := e.deleteByVideos(ctx, ids); err != nil {
		return err
	}
	if err := e.bulkWriteVideos(ctx, filtered); err != nil {
		return err
	}
	e.invalidateCount()
	return nil
}

// Replace 清空索引后整体写入，用于管理端重建。
func (e *ESIndex) Replace(ctx context.Context, vectors map[uint][]float32) error {
	dim := 0
	for _, vector := range vectors {
		if len(vector) > 0 {
			dim = len(vector)
			break
		}
	}
	if dim == 0 {
		return nil
	}

	if err := e.ensure(ctx, dim); err != nil {
		return err
	}
	if !e.hasIndex() {
		return nil
	}

	body := `{"query":{"match_all":{}}}`
	res, err := e.client.DeleteByQuery(
		[]string{e.index},
		strings.NewReader(body),
		e.client.DeleteByQuery.WithContext(ctx),
		e.client.DeleteByQuery.WithRefresh(true),
		e.client.DeleteByQuery.WithConflicts("proceed"),
	)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.IsError() {
		return fmt.Errorf("failed to clear vector index: %s", res.String())
	}

	filtered := make(map[uint][][]float32, len(vectors))
	for id, vector := range vectors {
		if id == 0 || len(vector) != dim {
			continue
		}
		filtered[id] = [][]float32{normalize(vector)}
	}
	if err := e.bulkWriteVideos(ctx, filtered); err != nil {
		return err
	}
	e.invalidateCount()
	return nil
}

func (e *ESIndex) Delete(ctx context.Context, videoID uint) error {
	if videoID == 0 {
		return nil
	}
	if err := e.ensure(ctx, 0); err != nil {
		return err
	}
	if !e.hasIndex() {
		return nil
	}
	if err := e.deleteByVideos(ctx, []uint{videoID}); err != nil {
		return err
	}
	e.invalidateCount()
	return nil
}

func (e *ESIndex) Search(ctx context.Context, vector []float32, limit int) ([]Match, error) {
	if limit <= 0 || len(vector) == 0 {
		return []Match{}, nil
	}

	// 检索不创建索引：索引还没写入过时直接返回空结果
	if err := e.ensure(ctx, 0); err != nil {
		return nil, err
	}
	if !e.hasIndex() {
		return []Match{}, nil
	}
	if known := e.dimension(); known > 0 && known != len(vector) {
		return []Match{}, nil
	}

	// k 取 limit 的若干倍，给同一视频的多段向量留出合并空间；ES 上限 10000
	k := limit * 4
	if k < 20 {
		k = 20
	}
	if k > 10000 {
		k = 10000
	}
	numCandidates := k * 4
	if numCandidates < 100 {
		numCandidates = 100
	}
	if numCandidates > 10000 {
		numCandidates = 10000
	}

	body := map[string]interface{}{
		"knn": map[string]interface{}{
			"field":          "vector",
			"query_vector":   normalize(vector),
			"k":              k,
			"num_candidates": numCandidates,
		},
		"size":    k,
		"_source": []string{"video_id"},
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return nil, err
	}

	res, err := e.client.Search(
		e.client.Search.WithContext(ctx),
		e.client.Search.WithIndex(e.index),
		e.client.Search.WithBody(&buf),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return nil, fmt.Errorf("elasticsearch knn search failed: %s", res.String())
	}

	var result struct {
		Hits struct {
			Hits []struct {
				Score  float64 `json:"_score"`
				Source struct {
					VideoID uint `json:"video_id"`
				} `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return nil, err
	}

	// ES 的 cosine 打分为 (1+cos)/2，这里还原成与 LocalIndex 一致的余弦相似度
	best := make(map[uint]float64, len(result.Hits.Hits))
	for _, hit := range result.Hits.Hits {
		if hit.Source.VideoID == 0 {
			continue
		}
		score := 2*hit.Score - 1
		if current, ok := best[hit.Source.VideoID]; !ok || score > current {
			best[hit.Source.VideoID] = score
		}
	}

	matches := make([]Match, 0, len(best))
	for id, score := range best {
		matches = append(matches, Match{VideoID: id, Score: score})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score == matches[j].Score {
			return matches[i].VideoID < matches[j].VideoID
		}
		return matches[i].Score > matches[j].Score
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

// Len 返回视频条数（不是向量段数），走缓存避免每次调用都请求 ES。
func (e *ESIndex) Len() int {
	e.mu.RLock()
	cached := e.count
	e.mu.RUnlock()
	if cached >= 0 {
		return int(cached)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	health, err := e.Health(ctx)
	if err != nil {
		return 0
	}
	e.mu.Lock()
	e.count = int64(health.Count)
	e.mu.Unlock()
	return health.Count
}

func (e *ESIndex) Health(ctx context.Context) (Health, error) {
	if err := e.ensure(ctx, 0); err != nil {
		return Health{}, err
	}
	if !e.hasIndex() {
		return Health{}, nil
	}

	body := map[string]interface{}{
		"size": 0,
		"aggs": map[string]interface{}{
			"videos": map[string]interface{}{
				"cardinality": map[string]interface{}{"field": "video_id"},
			},
		},
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return Health{}, err
	}

	res, err := e.client.Search(
		e.client.Search.WithContext(ctx),
		e.client.Search.WithIndex(e.index),
		e.client.Search.WithBody(&buf),
	)
	if err != nil {
		return Health{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return Health{}, fmt.Errorf("elasticsearch health query failed: %s", res.String())
	}

	var result struct {
		Aggregations struct {
			Videos struct {
				Value int `json:"value"`
			} `json:"videos"`
		} `json:"aggregations"`
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return Health{}, err
	}

	health := Health{Count: result.Aggregations.Videos.Value, Dimensions: e.dimension()}
	e.mu.Lock()
	e.count = int64(health.Count)
	e.mu.Unlock()
	return health, nil
}

// ensure 确认索引存在并记录维度。dim<=0 表示只读场景，不主动创建索引。
func (e *ESIndex) ensure(ctx context.Context, dim int) error {
	e.mu.RLock()
	ready := e.ready
	e.mu.RUnlock()
	if ready {
		return nil
	}

	e.ensureMu.Lock()
	defer e.ensureMu.Unlock()

	e.mu.RLock()
	ready = e.ready
	e.mu.RUnlock()
	if ready {
		return nil
	}

	exists, err := e.indexExists(ctx)
	if err != nil {
		return err
	}

	if !exists {
		if dim <= 0 {
			// 还没有写入过向量，保持未就绪，等首次写入时再建索引
			return nil
		}
		if err := e.createIndex(ctx, dim); err != nil && !strings.Contains(err.Error(), "resource_already_exists_exception") {
			return err
		}
		// 并发创建时以实际映射为准
		dims := dim
		if actual, err := e.mappingDimensions(ctx); err == nil && actual > 0 {
			dims = actual
		}
		e.mu.Lock()
		e.ready, e.exists, e.dim = true, true, dims
		e.mu.Unlock()
		return nil
	}

	dims, err := e.mappingDimensions(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.ready, e.exists, e.dim = true, true, dims
	e.mu.Unlock()
	return nil
}

func (e *ESIndex) indexExists(ctx context.Context) (bool, error) {
	res, err := e.client.Indices.Exists(
		[]string{e.index},
		e.client.Indices.Exists.WithContext(ctx),
	)
	if err != nil {
		return false, err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	switch res.StatusCode {
	case 200:
		return true, nil
	case 404:
		return false, nil
	default:
		return false, fmt.Errorf("elasticsearch index exists check failed: %s", res.String())
	}
}

func (e *ESIndex) createIndex(ctx context.Context, dim int) error {
	mapping := map[string]interface{}{
		"mappings": map[string]interface{}{
			"properties": map[string]interface{}{
				"video_id": map[string]interface{}{"type": "long"},
				"segment":  map[string]interface{}{"type": "integer"},
				"dim":      map[string]interface{}{"type": "integer"},
				"vector": map[string]interface{}{
					"type":       "dense_vector",
					"dims":       dim,
					"index":      true,
					"similarity": "cosine",
				},
			},
		},
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(mapping); err != nil {
		return err
	}

	res, err := e.client.Indices.Create(
		e.index,
		e.client.Indices.Create.WithContext(ctx),
		e.client.Indices.Create.WithBody(&buf),
	)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return fmt.Errorf("failed to create vector index: %s", res.String())
	}
	return nil
}

func (e *ESIndex) mappingDimensions(ctx context.Context) (int, error) {
	res, err := e.client.Indices.GetMapping(
		e.client.Indices.GetMapping.WithContext(ctx),
		e.client.Indices.GetMapping.WithIndex(e.index),
	)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return 0, fmt.Errorf("failed to read vector index mapping: %s", res.String())
	}

	var payload map[string]struct {
		Mappings struct {
			Properties struct {
				Vector struct {
					Dims int `json:"dims"`
				} `json:"vector"`
			} `json:"properties"`
		} `json:"mappings"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return 0, err
	}
	if item, ok := payload[e.index]; ok {
		return item.Mappings.Properties.Vector.Dims, nil
	}
	return 0, nil
}

func (e *ESIndex) deleteByVideos(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	if !e.hasIndex() {
		return nil
	}

	var query map[string]interface{}
	if len(ids) == 1 {
		query = map[string]interface{}{
			"query": map[string]interface{}{"term": map[string]interface{}{"video_id": ids[0]}},
		}
	} else {
		query = map[string]interface{}{
			"query": map[string]interface{}{"terms": map[string]interface{}{"video_id": ids}},
		}
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(query); err != nil {
		return err
	}

	res, err := e.client.DeleteByQuery(
		[]string{e.index},
		&buf,
		e.client.DeleteByQuery.WithContext(ctx),
		e.client.DeleteByQuery.WithRefresh(true),
		e.client.DeleteByQuery.WithConflicts("proceed"),
	)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() && res.StatusCode != 404 {
		return fmt.Errorf("failed to delete vectors: %s", res.String())
	}
	return nil
}

func (e *ESIndex) bulkWrite(ctx context.Context, videoID uint, segments [][]float32) error {
	docs := make(map[uint][][]float32, 1)
	docs[videoID] = segments
	return e.bulkWriteVideos(ctx, docs)
}

func (e *ESIndex) bulkWriteVideos(ctx context.Context, vectors map[uint][][]float32) error {
	if len(vectors) == 0 {
		return nil
	}

	ids := make([]uint, 0, len(vectors))
	for id := range vectors {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	var buf bytes.Buffer
	for _, id := range ids {
		for segment, vector := range vectors[id] {
			action := map[string]interface{}{
				"index": map[string]interface{}{
					"_id": fmt.Sprintf("%d:%d", id, segment),
				},
			}
			if err := json.NewEncoder(&buf).Encode(action); err != nil {
				return err
			}
			doc := map[string]interface{}{
				"video_id": id,
				"segment":  segment,
				"dim":      len(vector),
				"vector":   vector,
			}
			if err := json.NewEncoder(&buf).Encode(doc); err != nil {
				return err
			}
		}
	}

	res, err := e.client.Bulk(
		&buf,
		e.client.Bulk.WithContext(ctx),
		e.client.Bulk.WithIndex(e.index),
		e.client.Bulk.WithRefresh("true"),
	)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return fmt.Errorf("failed to bulk index vectors: %s", res.String())
	}

	var result struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			Status int `json:"status"`
		} `json:"items"`
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return err
	}
	if result.Errors {
		failed := 0
		for _, item := range result.Items {
			for _, op := range item {
				if op.Status >= 300 {
					failed++
				}
			}
		}
		return fmt.Errorf("bulk index partially failed: %d items", failed)
	}
	return nil
}

// normalizeSegments 过滤空向量与维度不一致的段，返回统一维度。
func normalizeSegments(vectors [][]float32) ([][]float32, int) {
	dim := 0
	segments := make([][]float32, 0, len(vectors))
	for _, vector := range vectors {
		if len(vector) == 0 {
			continue
		}
		if dim == 0 {
			dim = len(vector)
		}
		if len(vector) != dim {
			continue
		}
		segments = append(segments, normalize(vector))
	}
	return segments, dim
}

func (e *ESIndex) dimension() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.dim
}

func (e *ESIndex) hasIndex() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.exists
}

func (e *ESIndex) invalidateCount() {
	e.mu.Lock()
	e.count = -1
	e.mu.Unlock()
}

// 编译期确保 ESIndex 实现了 Index 与所有可选能力。
var (
	_ Index         = (*ESIndex)(nil)
	_ BatchIndexer  = (*ESIndex)(nil)
	_ SegmentIndex  = (*ESIndex)(nil)
	_ HealthChecker = (*ESIndex)(nil)
	_ Replacer      = (*ESIndex)(nil)
)
