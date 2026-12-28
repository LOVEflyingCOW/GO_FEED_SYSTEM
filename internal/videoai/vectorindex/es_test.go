package vectorindex

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"feedsystem_video_go/internal/config"
)

type fakeVectorDoc struct {
	VideoID uint      `json:"video_id"`
	Segment int       `json:"segment"`
	Dim     int       `json:"dim"`
	Vector  []float32 `json:"vector"`
}

// fakeES 是覆盖向量索引所需端点的最小 ES 模拟：
// 懒创建索引、bulk 写入、按视频删除、kNN 检索与基数聚合。
type fakeES struct {
	mu       sync.Mutex
	index    string
	exists   bool
	dims     int
	docs     map[string]fakeVectorDoc
	creates  int
	bulks    int
	searches int
}

func newFakeES(index string) *fakeES {
	return &fakeES{index: index, docs: make(map[string]fakeVectorDoc)}
}

func (f *fakeES) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	// go-elasticsearch v8 会校验产品头，缺失时报 "not Elasticsearch"
	w.Header().Set("X-Elastic-Product", "Elasticsearch")

	path := strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case r.Method == http.MethodHead && path == "":
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodHead && path == f.index:
		if f.exists {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	case r.Method == http.MethodPut && path == f.index:
		var body struct {
			Mappings struct {
				Properties struct {
					Vector struct {
						Dims int `json:"dims"`
					} `json:"vector"`
				} `json:"properties"`
			} `json:"mappings"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.creates++
		f.exists = true
		f.dims = body.Mappings.Properties.Vector.Dims
		f.writeJSON(w, map[string]interface{}{"acknowledged": true})
	case r.Method == http.MethodGet && path == f.index+"/_mapping":
		f.writeJSON(w, map[string]interface{}{
			f.index: map[string]interface{}{
				"mappings": map[string]interface{}{
					"properties": map[string]interface{}{
						"vector": map[string]interface{}{"type": "dense_vector", "dims": f.dims},
					},
				},
			},
		})
	case strings.HasSuffix(path, "/_bulk"):
		f.handleBulk(w, r)
	case strings.HasSuffix(path, "/_delete_by_query"):
		f.handleDelete(w, r)
	case strings.HasSuffix(path, "/_search"):
		f.handleSearch(w, r)
	default:
		http.Error(w, "unexpected request: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
	}
}

func (f *fakeES) handleBulk(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	f.bulks++
	for i := 0; i+1 < len(lines); i += 2 {
		var action map[string]struct {
			ID string `json:"_id"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &action); err != nil {
			continue
		}
		meta, ok := action["index"]
		if !ok {
			continue
		}
		var doc fakeVectorDoc
		if err := json.Unmarshal([]byte(lines[i+1]), &doc); err != nil {
			continue
		}
		f.docs[meta.ID] = doc
	}
	f.writeJSON(w, map[string]interface{}{"took": 1, "errors": false, "items": []interface{}{}})
}

func (f *fakeES) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query struct {
			Term     map[string]uint   `json:"term"`
			Terms    map[string][]uint `json:"terms"`
			MatchAll *struct{}         `json:"match_all"`
		} `json:"query"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	wanted := make(map[uint]bool)
	if v, ok := req.Query.Term["video_id"]; ok {
		wanted[v] = true
	}
	for _, v := range req.Query.Terms["video_id"] {
		wanted[v] = true
	}

	deleted := 0
	for id, doc := range f.docs {
		if req.Query.MatchAll != nil || wanted[doc.VideoID] {
			delete(f.docs, id)
			deleted++
		}
	}
	f.writeJSON(w, map[string]interface{}{"deleted": deleted})
}

func (f *fakeES) handleSearch(w http.ResponseWriter, r *http.Request) {
	f.searches++
	var req struct {
		Size int                        `json:"size"`
		Aggs map[string]json.RawMessage `json:"aggs"`
		KNN  *struct {
			QueryVector []float32 `json:"query_vector"`
			K           int       `json:"k"`
		} `json:"knn"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if req.Aggs != nil {
		seen := make(map[uint]bool)
		for _, doc := range f.docs {
			seen[doc.VideoID] = true
		}
		f.writeJSON(w, map[string]interface{}{
			"hits": map[string]interface{}{"hits": []interface{}{}},
			"aggregations": map[string]interface{}{
				"videos": map[string]interface{}{"value": len(seen)},
			},
		})
		return
	}

	if req.KNN == nil {
		f.writeJSON(w, map[string]interface{}{"hits": map[string]interface{}{"hits": []interface{}{}}})
		return
	}

	type hit struct {
		ID     string  `json:"_id"`
		Score  float64 `json:"_score"`
		Source struct {
			VideoID uint `json:"video_id"`
		} `json:"_source"`
	}
	hits := make([]hit, 0, len(f.docs))
	for id, doc := range f.docs {
		// ES 的 cosine 相似度打分口径是 (1+cos)/2
		item := hit{ID: id, Score: (1 + cosine(req.KNN.QueryVector, doc.Vector)) / 2}
		item.Source.VideoID = doc.VideoID
		hits = append(hits, item)
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })

	limit := req.KNN.K
	if limit <= 0 || limit > len(hits) {
		limit = len(hits)
	}
	if req.Size > 0 && req.Size < limit {
		limit = req.Size
	}
	f.writeJSON(w, map[string]interface{}{
		"hits": map[string]interface{}{
			"total": map[string]interface{}{"value": len(hits)},
			"hits":  hits[:limit],
		},
	})
}

func (f *fakeES) writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v)
}

func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func newTestESIndex(t *testing.T) (*ESIndex, *fakeES) {
	t.Helper()
	fake := newFakeES("videos_vectors")
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	index, err := NewESIndex(config.ElasticsearchConfig{
		Addresses: []string{server.URL},
		Index:     "videos",
	}, "videos_vectors")
	if err != nil {
		t.Fatalf("NewESIndex failed: %v", err)
	}
	return index, fake
}

func TestESIndex_LazyCreateAndUpsert(t *testing.T) {
	index, fake := newTestESIndex(t)
	ctx := context.Background()

	if err := index.Upsert(ctx, 1, []float32{1, 0, 0, 0}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}

	fake.mu.Lock()
	creates, dims := fake.creates, fake.dims
	doc, ok := fake.docs["1:0"]
	fake.mu.Unlock()
	if creates != 1 {
		t.Fatalf("expected index created once, got %d", creates)
	}
	if dims != 4 {
		t.Fatalf("expected mapping dims 4, got %d", dims)
	}
	if !ok {
		t.Fatalf("expected document 1:0 to be written")
	}
	if doc.VideoID != 1 || doc.Dim != 4 || doc.Segment != 0 {
		t.Fatalf("unexpected document: %+v", doc)
	}

	matches, err := index.Search(ctx, []float32{1, 0, 0, 0}, 5)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(matches) != 1 || matches[0].VideoID != 1 {
		t.Fatalf("unexpected matches: %+v", matches)
	}
	if math.Abs(matches[0].Score-1) > 1e-6 {
		t.Fatalf("expected cosine 1, got %f", matches[0].Score)
	}
}

func TestESIndex_SearchDedupesByVideo(t *testing.T) {
	index, _ := newTestESIndex(t)
	ctx := context.Background()

	if err := index.UpsertSegments(ctx, 1, [][]float32{{1, 0, 0, 0}, {0, 1, 0, 0}}); err != nil {
		t.Fatalf("UpsertSegments failed: %v", err)
	}
	if err := index.Upsert(ctx, 2, []float32{0, 0, 1, 0}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}

	matches, err := index.Search(ctx, []float32{1, 0, 0, 0}, 10)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 deduped videos, got %+v", matches)
	}
	if matches[0].VideoID != 1 {
		t.Fatalf("expected video 1 ranked first, got %+v", matches)
	}
	if math.Abs(matches[0].Score-1) > 1e-6 {
		t.Fatalf("expected max-pooling score 1, got %f", matches[0].Score)
	}
	seen := map[uint]int{}
	for _, m := range matches {
		seen[m.VideoID]++
	}
	if seen[1] != 1 {
		t.Fatalf("video 1 should appear exactly once, got %d", seen[1])
	}
}

func TestESIndex_DeleteAndEmptyVector(t *testing.T) {
	index, fake := newTestESIndex(t)
	ctx := context.Background()

	if err := index.Upsert(ctx, 1, []float32{1, 0, 0, 0}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}
	if err := index.Upsert(ctx, 2, []float32{0, 1, 0, 0}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}
	if err := index.Upsert(ctx, 2, nil); err != nil {
		t.Fatalf("empty Upsert should delete, got %v", err)
	}

	fake.mu.Lock()
	_, hasTwo := fake.docs["2:0"]
	fake.mu.Unlock()
	if hasTwo {
		t.Fatalf("video 2 should be removed by empty vector")
	}

	if err := index.Delete(ctx, 1); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	matches, err := index.Search(ctx, []float32{1, 0, 0, 0}, 5)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected empty index, got %+v", matches)
	}
}

func TestESIndex_BatchAndReplace(t *testing.T) {
	index, fake := newTestESIndex(t)
	ctx := context.Background()

	if err := index.UpsertBatch(ctx, map[uint][]float32{
		1: {1, 0, 0, 0},
		2: {0, 1, 0, 0},
	}); err != nil {
		t.Fatalf("UpsertBatch failed: %v", err)
	}
	fake.mu.Lock()
	batched := len(fake.docs)
	fake.mu.Unlock()
	if batched != 2 {
		t.Fatalf("expected 2 docs after batch, got %d", batched)
	}

	if err := index.Replace(ctx, map[uint][]float32{3: {1, 0, 0, 0}}); err != nil {
		t.Fatalf("Replace failed: %v", err)
	}
	fake.mu.Lock()
	_, hasOld := fake.docs["1:0"]
	_, hasNew := fake.docs["3:0"]
	remaining := len(fake.docs)
	fake.mu.Unlock()
	if hasOld || !hasNew || remaining != 1 {
		t.Fatalf("unexpected docs after replace: old=%v new=%v total=%d", hasOld, hasNew, remaining)
	}

	health, err := index.Health(ctx)
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if health.Count != 1 || health.Dimensions != 4 {
		t.Fatalf("unexpected health: %+v", health)
	}
	if got := index.Len(); got != 1 {
		t.Fatalf("expected Len 1, got %d", got)
	}
}

func TestESIndex_HealthCountsVideos(t *testing.T) {
	index, _ := newTestESIndex(t)
	ctx := context.Background()

	if err := index.UpsertSegments(ctx, 1, [][]float32{{1, 0, 0, 0}, {0, 1, 0, 0}}); err != nil {
		t.Fatalf("UpsertSegments failed: %v", err)
	}
	if err := index.Upsert(ctx, 2, []float32{0, 0, 1, 0}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}

	health, err := index.Health(ctx)
	if err != nil {
		t.Fatalf("Health failed: %v", err)
	}
	if health.Count != 2 || health.Dimensions != 4 {
		t.Fatalf("expected 2 videos / 4 dims, got %+v", health)
	}
}

func TestESIndex_DimensionMismatchSkipped(t *testing.T) {
	index, fake := newTestESIndex(t)
	ctx := context.Background()

	if err := index.Upsert(ctx, 1, []float32{1, 0, 0, 0}); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}
	// 换模型的 8 维向量不能写入 4 维索引，也不能报错中断主链路
	if err := index.Upsert(ctx, 2, []float32{1, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatalf("mismatched dims should be skipped, got %v", err)
	}

	fake.mu.Lock()
	_, hasTwo := fake.docs["2:0"]
	fake.mu.Unlock()
	if hasTwo {
		t.Fatalf("mismatched vector should not be indexed")
	}

	matches, err := index.Search(ctx, make([]float32, 8), 5)
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected empty result for mismatched dims, got %+v", matches)
	}
}

func TestESIndex_SearchOnMissingIndex(t *testing.T) {
	index, fake := newTestESIndex(t)
	ctx := context.Background()

	matches, err := index.Search(ctx, []float32{1, 0, 0, 0}, 5)
	if err != nil {
		t.Fatalf("Search on missing index failed: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected empty result, got %+v", matches)
	}

	fake.mu.Lock()
	creates := fake.creates
	fake.mu.Unlock()
	if creates != 0 {
		t.Fatalf("search should not create index, got %d creates", creates)
	}
}
