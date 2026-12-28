package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/aimetrics"
	mqai "feedsystem_video_go/internal/mq/ai"
)

type fakeQueue struct {
	mu        sync.Mutex
	retries   []int
	dead      []mqai.AnalyzeMessage
	deadCause []string
}

func (q *fakeQueue) Consume(context.Context, func(mqai.AnalyzeMessage) error) error { return nil }

func (q *fakeQueue) PublishAnalyze(_ uint, attempt int) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.retries = append(q.retries, attempt)
	return nil
}

func (q *fakeQueue) PublishDeadLetter(message mqai.AnalyzeMessage, reason string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	message.Reason = reason
	q.dead = append(q.dead, message)
	q.deadCause = append(q.deadCause, reason)
	return nil
}

func (q *fakeQueue) snapshot() ([]int, []mqai.AnalyzeMessage) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]int(nil), q.retries...), append([]mqai.AnalyzeMessage(nil), q.dead...)
}

type fakeAnalyzer struct {
	calls int
	fn    func(context.Context, uint) error
}

func (a *fakeAnalyzer) Analyze(ctx context.Context, videoID uint) error {
	a.calls++
	if a.fn != nil {
		return a.fn(ctx, videoID)
	}
	return nil
}

type fakeMetrics struct {
	mu       sync.Mutex
	counters map[string]int64
}

func (m *fakeMetrics) Incr(name string, delta int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.counters == nil {
		m.counters = make(map[string]int64)
	}
	m.counters[name] += delta
}

func (m *fakeMetrics) Observe(string, time.Duration) {}

func (m *fakeMetrics) count(name string) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.counters[name]
}

func newTestWorker(analyzer *fakeAnalyzer, queue *fakeQueue) *AIAnalyzeWorker {
	worker := NewAIAnalyzeWorker(analyzer, queue, time.Second)
	worker.retryDelay = func(int) time.Duration { return 0 }
	return worker
}

func TestWorkerSucceedsWithoutRetry(t *testing.T) {
	analyzer := &fakeAnalyzer{}
	queue := &fakeQueue{}
	metrics := &fakeMetrics{}
	worker := newTestWorker(analyzer, queue)
	worker.SetMetrics(metrics)

	if err := worker.handle(context.Background(), mqai.AnalyzeMessage{VideoID: 7}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	retries, dead := queue.snapshot()
	if len(retries) != 0 || len(dead) != 0 {
		t.Fatalf("unexpected queue activity: retries=%v dead=%v", retries, dead)
	}
	if got := metrics.count(aimetrics.MetricAIAnalyzeSuccess); got != 1 {
		t.Fatalf("success = %d, want 1", got)
	}
}

func TestWorkerRetriesThenSucceeds(t *testing.T) {
	analyzer := &fakeAnalyzer{}
	analyzer.fn = func(context.Context, uint) error {
		if analyzer.calls < 3 {
			return errors.New("temporary")
		}
		return nil
	}
	queue := &fakeQueue{}
	metrics := &fakeMetrics{}
	worker := newTestWorker(analyzer, queue)
	worker.SetMetrics(metrics)

	// 每次消息只处理一次；重试由队列重新投递，因此这里模拟连续三次消费。
	for attempt := 0; attempt < 3; attempt++ {
		if err := worker.handle(context.Background(), mqai.AnalyzeMessage{VideoID: 7, Attempt: attempt}); err != nil {
			t.Fatalf("unexpected error at attempt %d: %v", attempt, err)
		}
	}
	retries, dead := queue.snapshot()
	if len(retries) != 2 || retries[0] != 1 || retries[1] != 2 {
		t.Fatalf("retries = %v, want [1 2]", retries)
	}
	if len(dead) != 0 {
		t.Fatalf("dead letters = %v, want none", dead)
	}
	if got := metrics.count(aimetrics.MetricAIAnalyzeSuccess); got != 1 {
		t.Fatalf("success = %d, want 1", got)
	}
	if got := metrics.count(aimetrics.MetricAIAnalyzeFailed); got != 2 {
		t.Fatalf("failed = %d, want 2", got)
	}
}

func TestWorkerDeadLettersAfterMaxAttempts(t *testing.T) {
	analyzer := &fakeAnalyzer{fn: func(context.Context, uint) error {
		return errors.New("permanent")
	}}
	queue := &fakeQueue{}
	worker := newTestWorker(analyzer, queue)

	if err := worker.handle(context.Background(), mqai.AnalyzeMessage{VideoID: 9, Attempt: MaxAnalyzeAttempts - 1}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	retries, dead := queue.snapshot()
	if len(retries) != 0 {
		t.Fatalf("retries = %v, want none", retries)
	}
	if len(dead) != 1 || dead[0].VideoID != 9 || dead[0].Reason == "" {
		t.Fatalf("dead letters = %+v, want one with reason", dead)
	}
}

func TestWorkerRecoversPanic(t *testing.T) {
	analyzer := &fakeAnalyzer{fn: func(context.Context, uint) error {
		panic("boom")
	}}
	queue := &fakeQueue{}
	metrics := &fakeMetrics{}
	worker := newTestWorker(analyzer, queue)
	worker.SetMetrics(metrics)

	if err := worker.handle(context.Background(), mqai.AnalyzeMessage{VideoID: 3, Attempt: MaxAnalyzeAttempts - 1}); err != nil {
		t.Fatalf("panic should be recovered, got %v", err)
	}
	_, dead := queue.snapshot()
	if len(dead) != 1 {
		t.Fatalf("dead letters = %+v, want one", dead)
	}
	if got := metrics.count(aimetrics.MetricAIAnalyzePanic); got != 1 {
		t.Fatalf("panic metric = %d, want 1", got)
	}
}
