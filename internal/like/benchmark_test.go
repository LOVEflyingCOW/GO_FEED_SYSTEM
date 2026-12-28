package like

import (
	"context"
	"sort"
	"testing"
	"time"

	"feedsystem_video_go/internal/video"
)

type mockPublisher struct{}

func (m *mockPublisher) PublishLike(accountID, videoID uint) error   { return nil }
func (m *mockPublisher) PublishUnlike(accountID, videoID uint) error { return nil }

func newLikeBenchService(withPublisher bool) *LikeService {
	likeRepo := newMockLikeRepo()
	videoRepo := newMockVideoRepoForLike()
	_ = videoRepo.CreateVideo(context.Background(), &video.Video{Title: "bench video"})
	svc := NewLikeService(likeRepo, videoRepo, nil)
	if withPublisher {
		svc.SetPublisher(&mockPublisher{})
	}
	return svc
}

func likeQuantileIndex(n int, p float64) int {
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
	p50 = ds[likeQuantileIndex(n, 0.50)]
	p95 = ds[likeQuantileIndex(n, 0.95)]
	p99 = ds[likeQuantileIndex(n, 0.99)]
	return
}

func runLikeLatencyHarness(t *testing.T, name string, batch int, fn func(accountID uint)) {
	const BATCHES = 5000
	durations := make([]time.Duration, 0, BATCHES)
	start := time.Now()
	for b := 0; b < BATCHES; b++ {
		t0 := time.Now()
		base := uint(b * batch)
		for k := 0; k < batch; k++ {
			fn(base + uint(k) + 1)
		}
		durations = append(durations, time.Since(t0))
	}
	elapsed := time.Since(start)
	totalOps := BATCHES * batch

	perOp := make([]time.Duration, 0, BATCHES)
	for _, d := range durations {
		perOp = append(perOp, d/time.Duration(batch))
	}
	avg, p50, p95, p99 := summarizeDurations(perOp)
	qps := float64(totalOps) / elapsed.Seconds()
	t.Logf("%s: 请求数=%d 总耗时=%s QPS=%.0f 平均=%s P50=%s P95=%s P99=%s",
		name, totalOps, elapsed, qps, avg, p50, p95, p99)
}

func TestMeasureLikeMetrics(t *testing.T) {
	ctx := context.Background()

	asyncSvc := newLikeBenchService(true)
	runLikeLatencyHarness(t, "LikeAsync(点赞接口快速路径)", 1000, func(accountID uint) {
		_, _ = asyncSvc.LikeAsync(ctx, accountID, 1)
	})

	syncSvc := newLikeBenchService(false)
	_, _ = syncSvc.LikeVideo(ctx, 1, 1)
	runLikeLatencyHarness(t, "LikeVideo(幂等重复点赞)", 1000, func(accountID uint) {
		_, _ = syncSvc.LikeVideo(ctx, 1, 1)
	})
}

func BenchmarkLikeAsync(b *testing.B) {
	ctx := context.Background()
	svc := newLikeBenchService(true)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = svc.LikeAsync(ctx, uint(i+1), 1)
	}
}

func BenchmarkLikeVideo_AlreadyLiked(b *testing.B) {
	ctx := context.Background()
	svc := newLikeBenchService(false)
	_, _ = svc.LikeVideo(ctx, 1, 1)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = svc.LikeVideo(ctx, 1, 1)
	}
}

func BenchmarkLikeAsync_Concurrent(b *testing.B) {
	ctx := context.Background()
	svc := newLikeBenchService(true)
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := uint(1)
		for pb.Next() {
			_, _ = svc.LikeAsync(ctx, i%100000+1, 1)
			i++
		}
	})
}
