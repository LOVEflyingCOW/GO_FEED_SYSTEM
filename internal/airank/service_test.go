package airank

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"feedsystem_video_go/internal/ai"
	aimock "feedsystem_video_go/internal/ai/mock"
	"feedsystem_video_go/internal/aimetrics"
)

type stubProvider struct {
	text  string
	err   error
	delay time.Duration
	calls int32
}

func (p *stubProvider) Name() string { return "stub" }

func (p *stubProvider) Chat(ctx context.Context, _ ai.ChatRequest) (ai.ChatResponse, error) {
	atomic.AddInt32(&p.calls, 1)
	if p.delay > 0 {
		select {
		case <-ctx.Done():
			return ai.ChatResponse{}, ctx.Err()
		case <-time.After(p.delay):
		}
	}
	if p.err != nil {
		return ai.ChatResponse{}, p.err
	}
	return ai.ChatResponse{Text: p.text, Provider: "stub", Model: "stub-v1"}, nil
}

func (p *stubProvider) ChatStream(context.Context, ai.ChatRequest, func(string) error) error {
	return errors.New("not used")
}

func (p *stubProvider) Embed(context.Context, []string) ([][]float32, error) {
	return nil, errors.New("not used")
}

func (p *stubProvider) callCount() int {
	return int(atomic.LoadInt32(&p.calls))
}

type stubProfiles struct {
	text    string
	version int64
}

func (p *stubProfiles) ProfileText(context.Context, uint) string   { return p.text }
func (p *stubProfiles) ProfileVersion(context.Context, uint) int64 { return p.version }

func makeCandidates(n int) []RankCandidate {
	candidates := make([]RankCandidate, 0, n)
	for i := 1; i <= n; i++ {
		candidates = append(candidates, RankCandidate{ID: uint(i), Title: "视频", Tags: "标签", HotScore: int64(100 - i)})
	}
	return candidates
}

func orderedJSON(ids ...uint) string {
	payload, _ := json.Marshal(map[string]any{"ordered_ids": ids})
	return string(payload)
}

func TestRerank_MockProviderReturnsCompletePermutation(t *testing.T) {
	service := NewService(aimock.New(), &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "mock-v1", 50*time.Millisecond)

	ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, makeCandidates(3))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 3 || ids[0] != 1 || ids[2] != 3 {
		t.Fatalf("ids = %v, want complete baseline permutation", ids)
	}
	if service.Degraded() != 0 {
		t.Fatal("mock provider should receive candidate_ids and complete rerank without degradation")
	}
}

func TestRerank_LessThanTwoCandidatesSkipsModel(t *testing.T) {
	provider := &stubProvider{text: orderedJSON(1)}
	service := NewService(provider, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 10*time.Millisecond)

	ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, makeCandidates(1))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("ids = %v, want [1]", ids)
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider should not be called, got %d", provider.callCount())
	}
}

func TestRerank_UsesConfiguredMaxCandidates(t *testing.T) {
	provider := &stubProvider{text: orderedJSON(5, 4, 3, 2, 1)}
	service := NewService(provider, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 50*time.Millisecond)
	service.SetMaxCandidates(5)

	ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, makeCandidates(30))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 30 {
		t.Fatalf("len(ids) = %d, want 30", len(ids))
	}
	if ids[0] != 5 || ids[4] != 1 {
		t.Fatalf("top window not reranked as configured: %v", ids[:5])
	}
	if ids[5] != 6 {
		t.Fatalf("tail should keep baseline order, got %v", ids[5:])
	}
}

func TestSetMaxCandidates_Clamps(t *testing.T) {
	service := NewService(&stubProvider{}, &stubProfiles{}, "stub-model", time.Second)
	if service.maxCandidates != DefaultMaxCandidates {
		t.Fatalf("default maxCandidates = %d, want %d", service.maxCandidates, DefaultMaxCandidates)
	}

	service.SetMaxCandidates(1)
	if service.maxCandidates != MinCandidates {
		t.Fatalf("lower clamp = %d, want %d", service.maxCandidates, MinCandidates)
	}
	service.SetMaxCandidates(1000)
	if service.maxCandidates != MaxCandidates {
		t.Fatalf("upper clamp = %d, want %d", service.maxCandidates, MaxCandidates)
	}
}

func TestRerank_NoProfileReturnsBaseline(t *testing.T) {
	provider := &stubProvider{text: orderedJSON(3, 2, 1)}
	service := NewService(provider, &stubProfiles{text: ""}, "stub-model", 10*time.Millisecond)

	ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, makeCandidates(3))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := ids; len(got) != 3 || got[0] != 1 || got[2] != 3 {
		t.Fatalf("ids = %v, want baseline [1 2 3]", got)
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider should not be called without profile, got %d", provider.callCount())
	}
}

func TestRerank_InvalidPermutationFallsBack(t *testing.T) {
	cases := map[string]string{
		"missing":    orderedJSON(1, 2),
		"duplicate":  orderedJSON(1, 1, 3),
		"unknown id": orderedJSON(1, 2, 9),
		"empty":      "",
		"plain text": "我觉得应该先看第二个",
	}

	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			provider := &stubProvider{text: text}
			service := NewService(provider, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 50*time.Millisecond)

			ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, makeCandidates(3))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(ids) != 3 || ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
				t.Fatalf("ids = %v, want baseline", ids)
			}
			if service.Degraded() != 1 {
				t.Fatalf("degraded = %d, want 1", service.Degraded())
			}
		})
	}
}

func TestRerank_SuccessReordersAndCaches(t *testing.T) {
	provider := &stubProvider{text: orderedJSON(3, 1, 2)}
	profiles := &stubProfiles{text: "用户长期兴趣：露营(0.80)", version: 4}
	service := NewService(provider, profiles, "stub-model", 50*time.Millisecond)

	rankCtx := RankContext{AccountID: 7, Scene: "feed_hot"}
	ids, err := service.Rerank(context.Background(), rankCtx, makeCandidates(3))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 3 || ids[0] != 3 || ids[1] != 1 || ids[2] != 2 {
		t.Fatalf("ids = %v, want [3 1 2]", ids)
	}

	// 同画像、同候选再次重排应命中缓存，不再调用模型
	cached, err := service.Rerank(context.Background(), rankCtx, makeCandidates(3))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cached) != 3 || cached[0] != 3 {
		t.Fatalf("cached ids = %v, want [3 1 2]", cached)
	}
	if provider.callCount() != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.callCount())
	}
}

func TestRerank_TimeoutFallsBack(t *testing.T) {
	provider := &stubProvider{text: orderedJSON(3, 2, 1), delay: 200 * time.Millisecond}
	service := NewService(provider, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 10*time.Millisecond)

	start := time.Now()
	ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, makeCandidates(3))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
		t.Fatalf("timeout not effective, elapsed %v", elapsed)
	}
	if len(ids) != 3 || ids[0] != 1 {
		t.Fatalf("ids = %v, want baseline", ids)
	}
	if service.Degraded() != 1 {
		t.Fatalf("degraded = %d, want 1", service.Degraded())
	}
}

func TestRerank_KeepsCandidatesBeyondTwenty(t *testing.T) {
	candidates := makeCandidates(21)
	first := candidateIDs(candidates[:20])
	reversed := make([]uint, 0, len(first))
	for i := len(first) - 1; i >= 0; i-- {
		reversed = append(reversed, first[i])
	}

	provider := &stubProvider{text: orderedJSON(reversed...)}
	service := NewService(provider, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 50*time.Millisecond)

	ids, err := service.Rerank(context.Background(), RankContext{AccountID: 7, Scene: "feed_hot"}, candidates)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 21 {
		t.Fatalf("len = %d, want 21", len(ids))
	}
	if ids[0] != 20 || ids[19] != 1 || ids[20] != 21 {
		t.Fatalf("unexpected order: %v", ids)
	}
}

func TestRerank_Metrics(t *testing.T) {
	registry := aimetrics.NewRegistry()
	provider := &stubProvider{text: orderedJSON(3, 1, 2)}
	service := NewService(provider, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 50*time.Millisecond)
	service.SetMetrics(registry)

	rankCtx := RankContext{AccountID: 7, Scene: "feed_hot"}
	if _, err := service.Rerank(context.Background(), rankCtx, makeCandidates(3)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 第二次命中本地缓存，不应再调用模型
	if _, err := service.Rerank(context.Background(), rankCtx, makeCandidates(3)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 候选不足时跳过
	if _, err := service.Rerank(context.Background(), rankCtx, makeCandidates(1)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	failing := NewService(&stubProvider{err: errors.New("boom")}, &stubProfiles{text: "用户长期兴趣：露营(0.80)"}, "stub-model", 50*time.Millisecond)
	failing.SetMetrics(registry)
	if _, err := failing.Rerank(context.Background(), rankCtx, makeCandidates(3)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	snapshot := registry.Snapshot()
	expected := map[string]int64{
		aimetrics.MetricRankRequests:  4,
		aimetrics.MetricRankSuccess:   1,
		aimetrics.MetricRankCacheHits: 1,
		aimetrics.MetricRankSkipped:   1,
		aimetrics.MetricRankDegraded:  1,
	}
	for name, want := range expected {
		if got := snapshot.Counters[name]; got != want {
			t.Fatalf("%s = %d, want %d", name, got, want)
		}
	}
	if got := snapshot.Histograms[aimetrics.MetricRankLatency].Count; got != 2 {
		t.Fatalf("latency count = %d, want 2", got)
	}
}
