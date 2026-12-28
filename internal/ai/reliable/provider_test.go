package aireliable

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/aimetrics"
)

type fakeProvider struct {
	mu          sync.Mutex
	chatCalls   int
	streamCalls int
	embedCalls  int
	chatFn      func(context.Context, ai.ChatRequest) (ai.ChatResponse, error)
	streamFn    func(context.Context, ai.ChatRequest, func(string) error) error
	embedFn     func(context.Context, []string) ([][]float32, error)
}

func (f *fakeProvider) Name() string { return "fake" }

func (f *fakeProvider) Chat(ctx context.Context, req ai.ChatRequest) (ai.ChatResponse, error) {
	f.mu.Lock()
	f.chatCalls++
	f.mu.Unlock()
	if f.chatFn != nil {
		return f.chatFn(ctx, req)
	}
	return ai.ChatResponse{Text: "ok", Provider: "fake", Model: "fake-v1"}, nil
}

func (f *fakeProvider) ChatStream(ctx context.Context, req ai.ChatRequest, onDelta func(string) error) error {
	f.mu.Lock()
	f.streamCalls++
	f.mu.Unlock()
	if f.streamFn != nil {
		return f.streamFn(ctx, req, onDelta)
	}
	return onDelta("ok")
}

func (f *fakeProvider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	f.mu.Lock()
	f.embedCalls++
	f.mu.Unlock()
	if f.embedFn != nil {
		return f.embedFn(ctx, texts)
	}
	return [][]float32{{1, 0}}, nil
}

func (f *fakeProvider) calls() (chat, stream, embed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chatCalls, f.streamCalls, f.embedCalls
}

type fakeMetrics struct {
	mu       sync.Mutex
	counters map[string]int64
	observed map[string]int
}

func newFakeMetrics() *fakeMetrics {
	return &fakeMetrics{counters: make(map[string]int64), observed: make(map[string]int)}
}

func (m *fakeMetrics) Incr(name string, delta int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counters[name] += delta
}

func (m *fakeMetrics) Observe(name string, _ time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.observed[name]++
}

func (m *fakeMetrics) count(name string) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.counters[name]
}

func (m *fakeMetrics) observeCount(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.observed[name]
}

func TestChatRetriesTransientFailures(t *testing.T) {
	fake := &fakeProvider{}
	attempts := 0
	fake.chatFn = func(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
		attempts++
		if attempts < 3 {
			return ai.ChatResponse{}, &ai.StatusError{Provider: "fake", StatusCode: 503}
		}
		return ai.ChatResponse{Text: "ok", Provider: "fake", Model: "fake-v1", PromptTokens: 4, CompletionTokens: 2}, nil
	}
	metrics := newFakeMetrics()
	provider := New(fake, Config{MaxRetries: 2, Backoff: 0, Metrics: metrics})

	response, err := provider.Chat(context.Background(), ai.ChatRequest{Task: "chat.rewrite"})
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if response.Text != "ok" {
		t.Fatalf("unexpected response: %+v", response)
	}
	if chat, _, _ := fake.calls(); chat != 3 {
		t.Fatalf("expected 3 chat calls, got %d", chat)
	}
	if got := metrics.count(aimetrics.MetricAIRetries); got != 2 {
		t.Fatalf("retries = %d, want 2", got)
	}
	if got := metrics.count(aimetrics.MetricAIChatRequests); got != 1 {
		t.Fatalf("chat requests = %d, want 1", got)
	}
	if got := metrics.count(aimetrics.MetricAIChatFailures); got != 0 {
		t.Fatalf("chat failures = %d, want 0", got)
	}
	if got := metrics.count(aimetrics.MetricAIPromptTokens); got != 4 {
		t.Fatalf("prompt tokens = %d, want 4", got)
	}
	if got := metrics.observeCount(aimetrics.MetricAIChatLatency); got != 1 {
		t.Fatalf("latency observations = %d, want 1", got)
	}
}

func TestChatRecordsUsagePerTaskAndModel(t *testing.T) {
	registry := aimetrics.NewRegistry()
	registry.SetPricing(aimetrics.Pricing{
		Models:      map[string]aimetrics.Price{"fake-v1": {PromptPer1K: 1, CompletionPer1K: 2}},
		DailyBudget: 10,
	})
	fake := &fakeProvider{chatFn: func(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
		return ai.ChatResponse{Text: "ok", Provider: "fake", Model: "fake-v1", PromptTokens: 100, CompletionTokens: 50}, nil
	}}
	provider := New(fake, Config{Metrics: registry})

	if _, err := provider.Chat(context.Background(), ai.ChatRequest{Task: "content.analyze", Model: "fake-v1"}); err != nil {
		t.Fatal(err)
	}

	snapshot := registry.Snapshot()
	if len(snapshot.Usage) != 1 {
		t.Fatalf("usage = %+v", snapshot.Usage)
	}
	entry := snapshot.Usage[0]
	if entry.Task != "content.analyze" || entry.Model != "fake-v1" {
		t.Fatalf("usage key = %+v", entry)
	}
	if entry.PromptTokens != 100 || entry.CompletionTokens != 50 {
		t.Fatalf("tokens = %d/%d", entry.PromptTokens, entry.CompletionTokens)
	}
	// 100*1/1000 + 50*2/1000 = 0.2
	if entry.Cost < 0.199 || entry.Cost > 0.201 {
		t.Fatalf("cost = %v, want 0.2", entry.Cost)
	}
}

func TestChatDoesNotRetryClientError(t *testing.T) {
	fake := &fakeProvider{chatFn: func(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
		return ai.ChatResponse{}, &ai.StatusError{Provider: "fake", StatusCode: 400}
	}}
	provider := New(fake, Config{MaxRetries: 3, Backoff: 0})

	if _, err := provider.Chat(context.Background(), ai.ChatRequest{Task: "chat.rewrite"}); err == nil {
		t.Fatal("expected client error")
	}
	if chat, _, _ := fake.calls(); chat != 1 {
		t.Fatalf("client errors must not be retried, got %d calls", chat)
	}
}

func TestChatTimeoutIsApplied(t *testing.T) {
	fake := &fakeProvider{chatFn: func(ctx context.Context, _ ai.ChatRequest) (ai.ChatResponse, error) {
		<-ctx.Done()
		return ai.ChatResponse{}, ctx.Err()
	}}
	provider := New(fake, Config{RequestTimeout: 10 * time.Millisecond})

	_, err := provider.Chat(context.Background(), ai.ChatRequest{Task: "chat.rewrite"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestTaskTimeoutOverridesDefault(t *testing.T) {
	fake := &fakeProvider{chatFn: func(ctx context.Context, _ ai.ChatRequest) (ai.ChatResponse, error) {
		select {
		case <-ctx.Done():
			return ai.ChatResponse{}, ctx.Err()
		case <-time.After(20 * time.Millisecond):
			return ai.ChatResponse{Text: "ok"}, nil
		}
	}}
	provider := New(fake, Config{
		RequestTimeout: 5 * time.Millisecond,
		TaskTimeouts:   map[string]time.Duration{"content.analyze": 100 * time.Millisecond},
	})

	if _, err := provider.Chat(context.Background(), ai.ChatRequest{Task: "content.analyze"}); err != nil {
		t.Fatalf("task-specific timeout should allow the call: %v", err)
	}
}

func TestBreakerOpensAndRecovers(t *testing.T) {
	now := time.Unix(1700000000, 0)
	fake := &fakeProvider{chatFn: func(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
		return ai.ChatResponse{}, &ai.StatusError{Provider: "fake", StatusCode: 500}
	}}
	metrics := newFakeMetrics()
	provider := New(fake, Config{
		MaxRetries:       0,
		FailureThreshold: 2,
		Cooldown:         time.Second,
		RequestTimeout:   time.Second,
		Metrics:          metrics,
	})
	provider.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if _, err := provider.Chat(context.Background(), ai.ChatRequest{}); err == nil {
			t.Fatal("expected failure")
		}
	}
	if _, err := provider.Chat(context.Background(), ai.ChatRequest{}); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected circuit open, got %v", err)
	}
	if chat, _, _ := fake.calls(); chat != 2 {
		t.Fatalf("open breaker should reject before calling provider, got %d calls", chat)
	}
	if got := metrics.count(aimetrics.MetricAICircuitOpen); got != 1 {
		t.Fatalf("circuit open count = %d, want 1", got)
	}

	now = now.Add(2 * time.Second)
	fake.chatFn = func(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
		return ai.ChatResponse{Text: "ok", Provider: "fake", Model: "fake-v1"}, nil
	}
	if _, err := provider.Chat(context.Background(), ai.ChatRequest{}); err != nil {
		t.Fatalf("half-open probe should succeed: %v", err)
	}
}

func TestStreamRetriesOnlyBeforeFirstDelta(t *testing.T) {
	fake := &fakeProvider{}
	attempts := 0
	fake.streamFn = func(_ context.Context, _ ai.ChatRequest, onDelta func(string) error) error {
		attempts++
		if attempts == 1 {
			return errors.New("temporary network error")
		}
		return onDelta("ok")
	}
	provider := New(fake, Config{MaxRetries: 2, Backoff: 0})

	var deltas []string
	if err := provider.ChatStream(context.Background(), ai.ChatRequest{Task: "chat.answer"}, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}); err != nil {
		t.Fatalf("stream should recover: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if len(deltas) != 1 || deltas[0] != "ok" {
		t.Fatalf("unexpected deltas: %v", deltas)
	}

	// 已经输出过内容后失败，不能重试，否则用户会看到重复文本。
	second := &fakeProvider{streamFn: func(_ context.Context, _ ai.ChatRequest, onDelta func(string) error) error {
		if err := onDelta("partial"); err != nil {
			return err
		}
		return errors.New("stream broken")
	}}
	provider = New(second, Config{MaxRetries: 3, Backoff: 0})
	if err := provider.ChatStream(context.Background(), ai.ChatRequest{}, func(string) error { return nil }); err == nil {
		t.Fatal("expected stream error")
	}
	if _, stream, _ := second.calls(); stream != 1 {
		t.Fatalf("stream must not retry after delta, got %d calls", stream)
	}
}

func TestEmbedRetries(t *testing.T) {
	fake := &fakeProvider{}
	attempts := 0
	fake.embedFn = func(context.Context, []string) ([][]float32, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("temporary")
		}
		return [][]float32{{1, 0}}, nil
	}
	provider := New(fake, Config{MaxRetries: 1, Backoff: 0})

	vectors, err := provider.Embed(context.Background(), []string{"test"})
	if err != nil {
		t.Fatalf("embed should recover: %v", err)
	}
	if len(vectors) != 1 || len(vectors[0]) != 2 {
		t.Fatalf("unexpected vectors: %v", vectors)
	}
	if _, _, embed := fake.calls(); embed != 2 {
		t.Fatalf("embed calls = %d, want 2", embed)
	}
}
