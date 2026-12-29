package comment

import (
	"context"
	"sort"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/video"
)

func newCommentBenchService() (*CommentService, *mockCommentRepo, *mockAccountRepo) {
	commentRepo := newMockCommentRepo()
	accountRepo := newMockAccountRepo()
	videoRepo := newMockVideoRepo()
	svc := NewCommentService(commentRepo, accountRepo, videoRepo)
	_ = accountRepo.CreateAccount(context.Background(), &account.Account{Username: "u1", AvatarURL: "http://x/1.png"})
	_ = videoRepo.CreateVideo(context.Background(), &video.Video{ID: 100, Title: "bench"})
	return svc, commentRepo, accountRepo
}

func commentQuantileIndex(n int, p float64) int {
	idx := int(float64(n) * p)
	if idx >= n {
		idx = n - 1
	}
	return idx
}

func summarizeDurations(ds []time.Duration) (avg, p50, p95, p99 time.Duration) {
	n := len(ds)
	if n == 0 {
		return
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	var sum int64
	for _, d := range ds {
		sum += int64(d)
	}
	avg = time.Duration(sum / int64(n))
	p50 = ds[commentQuantileIndex(n, 0.50)]
	p95 = ds[commentQuantileIndex(n, 0.95)]
	p99 = ds[commentQuantileIndex(n, 0.99)]
	return
}

func runCommentLatencyHarness(t *testing.T, name string, batch int, fn func()) {
	const BATCHES = 5000
	durations := make([]time.Duration, 0, BATCHES)
	start := time.Now()
	for b := 0; b < BATCHES; b++ {
		t0 := time.Now()
		for k := 0; k < batch; k++ {
			fn()
		}
		durations = append(durations, time.Since(t0)/time.Duration(batch))
	}
	elapsed := time.Since(start)
	totalOps := BATCHES * batch
	avg, p50, p95, p99 := summarizeDurations(durations)
	qps := float64(totalOps) / elapsed.Seconds()
	t.Logf("%s: 请求数=%d 总耗时=%s QPS=%.0f 平均=%s P50=%s P95=%s P99=%s",
		name, totalOps, elapsed, qps, avg, p50, p95, p99)
}

func TestMeasureCommentMetrics(t *testing.T) {
	ctx := context.Background()

	createSvc, _, _ := newCommentBenchService()
	runCommentLatencyHarness(t, "CreateComment(发评论)", 200, func() {
		_, _ = createSvc.CreateComment(ctx, 200, 100, "hello world benchmark", 0)
	})

	listSvc, commentRepo, _ := newCommentBenchService()
	base := time.Now()
	for i := 0; i < 100; i++ {
		_ = commentRepo.CreateCommentAndCount(ctx, &Comment{AccountID: 200, VideoID: 100, Content: "c", CreatedAt: base.Add(time.Duration(i) * time.Second)})
	}
	runCommentLatencyHarness(t, "ListComments(评论列表/100条)", 20, func() {
		_, _ = listSvc.ListComments(ctx, 100, 1, 20)
	})
}

func BenchmarkCreateComment(b *testing.B) {
	ctx := context.Background()
	svc, _, _ := newCommentBenchService()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = svc.CreateComment(ctx, 200, 100, "hello world benchmark", 0)
	}
}

func BenchmarkListComments(b *testing.B) {
	ctx := context.Background()
	svc, commentRepo, _ := newCommentBenchService()
	base := time.Now()
	for i := 0; i < 100; i++ {
		_ = commentRepo.CreateCommentAndCount(ctx, &Comment{AccountID: 200, VideoID: 100, Content: "c", CreatedAt: base.Add(time.Duration(i) * time.Second)})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = svc.ListComments(ctx, 100, 1, 20)
	}
}

func BenchmarkCreateComment_Concurrent(b *testing.B) {
	ctx := context.Background()
	svc, _, _ := newCommentBenchService()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = svc.CreateComment(ctx, 200, 100, "hello world benchmark", 0)
		}
	})
}
