package feed

import (
	"context"
	"testing"
	"time"
)

func TestFeedCacheHitRate(t *testing.T) {
	videoRepo := newBenchmarkVideoRepo(1000)
	accountRepo := newBenchmarkAccountRepo()
	likeRepo := newBenchmarkLikeRepo()
	socialRepo := newBenchmarkSocialRepo()
	cache := newMockRedis()
	svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cache, "http://test.com")
	ctx := context.Background()

	const distinctKeys = 100
	const rounds = 100
	total := distinctKeys * rounds

	hits := 0
	misses := 0
	var coldTotal time.Duration
	var warmTotal time.Duration
	var warmCount int

	for r := 0; r < rounds; r++ {
		for c := 0; c < distinctKeys; c++ {
			cursor := int64(c + 1)
			key := svc.cacheKey("feed:latest:%d:%d:%d", uint(0), cursor, 20)
			_, willHit := svc.localCache.get(key)
			if willHit {
				hits++
			} else {
				misses++
			}

			t0 := time.Now()
			_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 20, Cursor: cursor})
			d := time.Since(t0)
			if r == 0 {
				coldTotal += d
			} else {
				warmTotal += d
				warmCount++
			}
		}
	}

	hitRate := float64(hits) / float64(total) * 100
	t.Logf("Feed 缓存命中率(L1): %d/%d = %.2f%%", hits, total, hitRate)
	t.Logf("Feed 冷启动未命中(含DB+异步回写)单次平均: %s", coldTotal/time.Duration(distinctKeys))
	t.Logf("Feed L1 热命中单次平均: %s (共 %d 次)", warmTotal/time.Duration(warmCount), warmCount)

	time.Sleep(20 * time.Millisecond)

	const l2Trials = 1000
	var l2Total time.Duration
	for i := 0; i < l2Trials; i++ {
		svc.localCache.mu.Lock()
		svc.localCache.items = make(map[string]localCacheEntry)
		svc.localCache.mu.Unlock()

		t0 := time.Now()
		_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 20, Cursor: 1})
		l2Total += time.Since(t0)
	}
	t.Logf("Feed Redis(L2) 命中单次平均(清除L1后回源Redis): %s", l2Total/time.Duration(l2Trials))
}
