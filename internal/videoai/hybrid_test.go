package videoai

import (
	"context"
	"errors"
	"testing"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/search"
	"feedsystem_video_go/internal/videoai/vectorindex"
)

type embedStub struct {
	vector []float32
	err    error
	calls  int
}

func (e *embedStub) Name() string { return "embed-stub" }

func (e *embedStub) Chat(_ context.Context, _ ai.ChatRequest) (ai.ChatResponse, error) {
	return ai.ChatResponse{}, nil
}

func (e *embedStub) ChatStream(_ context.Context, _ ai.ChatRequest, _ func(string) error) error {
	return nil
}

func (e *embedStub) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls++
	if e.err != nil {
		return nil, e.err
	}
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = e.vector
	}
	return vectors, nil
}

type fakeSearcher struct {
	ids         []uint
	err         error
	available   bool
	lastLimit   int
	lastKeyword string
}

func (f *fakeSearcher) Available() bool { return f.available }

func (f *fakeSearcher) SearchVideos(_ context.Context, keyword string, limit, _ int) ([]uint, error) {
	f.lastKeyword = keyword
	f.lastLimit = limit
	if f.err != nil {
		return nil, f.err
	}
	return f.ids, nil
}

func (f *fakeSearcher) Suggest(_ context.Context, _ string, _ int) ([]string, error) {
	return nil, nil
}

// filteredSearcher 模拟支持结构化过滤的 ES 实现。
type filteredSearcher struct {
	fakeSearcher
	lastFilter search.SearchFilter
}

func (f *filteredSearcher) SearchVideosWithFilter(_ context.Context, keyword string, limit, _ int, filter search.SearchFilter) ([]uint, error) {
	f.lastKeyword = keyword
	f.lastLimit = limit
	f.lastFilter = filter
	return f.ids, nil
}

func newTestIndex(t *testing.T) *vectorindex.LocalIndex {
	t.Helper()
	index := vectorindex.NewLocal()
	ctx := context.Background()
	if err := index.Upsert(ctx, 5, []float32{1, 0}); err != nil {
		t.Fatal(err)
	}
	if err := index.Upsert(ctx, 6, []float32{0.6, 0.8}); err != nil {
		t.Fatal(err)
	}
	if err := index.Upsert(ctx, 7, []float32{0.6, 0.8}); err != nil {
		t.Fatal(err)
	}
	return index
}

func TestHybridSearch_KeywordOnlyWhenProviderDisabled(t *testing.T) {
	searcher := &fakeSearcher{ids: []uint{1, 2}, available: true}
	hybrid := NewHybridSearcher(nil, searcher, nil)

	ids, err := hybrid.Search(context.Background(), "露营", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(ids) != 2 || ids[0] != 1 {
		t.Fatalf("expected keyword-only result, got %v", ids)
	}
}

func TestHybridSearch_VectorOnlyWhenKeywordUnavailable(t *testing.T) {
	provider := &embedStub{vector: []float32{1, 0}}
	hybrid := NewHybridSearcher(provider, nil, newTestIndex(t))

	ids, err := hybrid.Search(context.Background(), "海边", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(ids) != 3 || ids[0] != 5 {
		t.Fatalf("expected vector order starting with 5, got %v", ids)
	}
}

func TestHybridSearch_FusesBothRoutes(t *testing.T) {
	provider := &embedStub{vector: []float32{1, 0}}
	searcher := &fakeSearcher{ids: []uint{1, 6}, available: true}
	hybrid := NewHybridSearcher(provider, searcher, newTestIndex(t))

	ids, err := hybrid.Search(context.Background(), "露营", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	// 6 同时出现在关键词与向量两路，融合后应排第一
	if len(ids) == 0 || ids[0] != 6 {
		t.Fatalf("expected fused result with 6 first, got %v", ids)
	}
	if len(ids) != 4 {
		t.Fatalf("expected 4 unique ids, got %v", ids)
	}
}

func TestHybridSearch_EmbedFailureFallsBackToKeyword(t *testing.T) {
	provider := &embedStub{err: errors.New("embed down")}
	searcher := &fakeSearcher{ids: []uint{9}, available: true}
	hybrid := NewHybridSearcher(provider, searcher, newTestIndex(t))

	ids, err := hybrid.Search(context.Background(), "露营", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(ids) != 1 || ids[0] != 9 {
		t.Fatalf("expected keyword fallback, got %v", ids)
	}
}

func TestHybridSearch_EmptyKeyword(t *testing.T) {
	provider := &embedStub{vector: []float32{1, 0}}
	hybrid := NewHybridSearcher(provider, &fakeSearcher{available: true}, newTestIndex(t))

	ids, err := hybrid.Search(context.Background(), "", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("empty keyword should return empty result, got %v", ids)
	}
	if provider.calls != 0 {
		t.Fatalf("empty keyword should not call embed, calls=%d", provider.calls)
	}
}

func TestHybridSearch_SynonymExpansion(t *testing.T) {
	searcher := &fakeSearcher{ids: []uint{1}, available: true}
	hybrid := NewHybridSearcher(nil, searcher, nil)
	hybrid.SetSynonyms(map[string][]string{"露营": {"野营", "帐篷"}})

	if _, err := hybrid.Search(context.Background(), "周末露营", 10); err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if searcher.lastKeyword != "周末露营 野营 帐篷" {
		t.Fatalf("expanded keyword = %q", searcher.lastKeyword)
	}
}

func TestHybridSearch_SynonymNotMatched(t *testing.T) {
	searcher := &fakeSearcher{ids: []uint{1}, available: true}
	hybrid := NewHybridSearcher(nil, searcher, nil)
	hybrid.SetSynonyms(map[string][]string{"露营": {"野营"}})

	if _, err := hybrid.Search(context.Background(), "海边日落", 10); err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if searcher.lastKeyword != "海边日落" {
		t.Fatalf("keyword should stay unchanged, got %q", searcher.lastKeyword)
	}
}

func TestHybridSearch_FilterUsesFilteredSearcher(t *testing.T) {
	provider := &embedStub{vector: []float32{1, 0}}
	searcher := &filteredSearcher{fakeSearcher: fakeSearcher{ids: []uint{3}, available: true}}
	hybrid := NewHybridSearcher(provider, searcher, newTestIndex(t))

	filter := search.SearchFilter{AuthorID: 42, Tags: []string{"露营"}}
	ids, err := hybrid.SearchWithFilter(context.Background(), "露营", 10, filter)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(ids) != 1 || ids[0] != 3 {
		t.Fatalf("unexpected ids: %v", ids)
	}
	if searcher.lastFilter.AuthorID != 42 {
		t.Fatalf("filter not propagated: %+v", searcher.lastFilter)
	}
	// 过滤条件下不走向量召回，避免返回不符合条件的向量结果
	if provider.calls != 0 {
		t.Fatalf("vector recall should be skipped when filtering, calls=%d", provider.calls)
	}
}

func TestHybridSearch_FilterUnsupported(t *testing.T) {
	searcher := &fakeSearcher{ids: []uint{1}, available: true}
	hybrid := NewHybridSearcher(nil, searcher, nil)

	_, err := hybrid.SearchWithFilter(context.Background(), "露营", 10, search.SearchFilter{AuthorID: 7})
	if !errors.Is(err, ErrFilterUnsupported) {
		t.Fatalf("err = %v, want ErrFilterUnsupported", err)
	}
}

type profileVectorStub struct {
	vector []float32
	err    error
	calls  int
}

func (s *profileVectorStub) ProfileVector(_ context.Context, _ uint) ([]float32, error) {
	s.calls++
	return s.vector, s.err
}

func TestProfileSemanticRecaller_LocalIndex(t *testing.T) {
	profiles := &profileVectorStub{vector: []float32{1, 0}}
	recaller := NewProfileSemanticRecaller(profiles, newTestIndex(t))

	ids, err := recaller.Recall(context.Background(), 7, 2)
	if err != nil {
		t.Fatalf("recall failed: %v", err)
	}
	if len(ids) != 2 || ids[0] != 5 || ids[1] != 6 {
		t.Fatalf("ids = %v, want [5 6]", ids)
	}
	if profiles.calls != 1 {
		t.Fatalf("profile calls = %d, want 1", profiles.calls)
	}
}

func TestProfileSemanticRecaller_EmptyVectorAndFailure(t *testing.T) {
	index := newTestIndex(t)
	empty := &profileVectorStub{}
	recaller := NewProfileSemanticRecaller(empty, index)
	ids, err := recaller.Recall(context.Background(), 7, 2)
	if err != nil || len(ids) != 0 {
		t.Fatalf("empty vector ids = %v, err = %v", ids, err)
	}

	profileErr := errors.New("profile unavailable")
	failed := &profileVectorStub{err: profileErr}
	recaller = NewProfileSemanticRecaller(failed, index)
	if _, err := recaller.Recall(context.Background(), 7, 2); !errors.Is(err, profileErr) {
		t.Fatalf("err = %v, want profile error", err)
	}
}
