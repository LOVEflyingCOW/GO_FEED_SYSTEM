package worker

import (
	"context"
	"errors"
	"strconv"
	"time"

	"feedsystem_video_go/internal/middleware/redis"
	mqpopularity "feedsystem_video_go/internal/mq/popularity"
	"feedsystem_video_go/internal/pkg/logger"
)

const hotVideosKey = "hot:videos"

// popularityDedupeTTL 是热度事件去重记录的保留时间：覆盖消息过期（60 秒）和死信重放的时间尺度。
const popularityDedupeTTL = 24 * time.Hour

// EventDeduper 记录已经处理过的事件。FirstSeen 在第一次见到 key 时返回 true，之后返回 false；
// 存储不可用时返回错误，调用方决定是否照常处理。
type EventDeduper interface {
	FirstSeen(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// ScoreCache 是加热度分用到的缓存能力，*redis.Client 实现它。
type ScoreCache interface {
	Key(format string, args ...interface{}) string
	ZIncrBy(ctx context.Context, key, member string, increment float64) error
}

type PopularityWorker struct {
	cache        ScoreCache
	deduper      EventDeduper
	popularityMQ *mqpopularity.PopularityMQ
}

func NewPopularityWorker(cache *redis.Client, popularityMQ *mqpopularity.PopularityMQ) *PopularityWorker {
	return &PopularityWorker{
		cache:        cache,
		deduper:      newRedisEventDeduper(cache),
		popularityMQ: popularityMQ,
	}
}

// SetDeduper 替换去重存储，测试用。
func (pw *PopularityWorker) SetDeduper(d EventDeduper) {
	pw.deduper = d
}

func (pw *PopularityWorker) Run(ctx context.Context) {
	if pw.popularityMQ == nil {
		return
	}
	logger.Info("PopularityWorker", "starting")
	if err := pw.popularityMQ.Consume(ctx, pw.handle); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("PopularityWorker", "consumer stopped: %v", err)
		return
	}
	<-ctx.Done()
	logger.Info("PopularityWorker", "stopped")
}

// handle 给视频加热度分。分数是累加的，而消息至少投递一次，所以先按 EventID 去重：
// 同一个事件只算一次。去重存储不可用时照常加分——宁可多算一次，也不丢掉这次事件。
func (pw *PopularityWorker) handle(ctx context.Context, msg mqpopularity.PopularityMessage) error {
	if msg.Score == 0 {
		return nil
	}
	if pw.deduper != nil && msg.EventID != "" {
		first, err := pw.deduper.FirstSeen(ctx, "popularity:done:"+msg.EventID, popularityDedupeTTL)
		if err != nil {
			logger.Warn("PopularityWorker", "dedupe store unavailable, applying score anyway: %v", err)
		} else if !first {
			return nil
		}
	}
	return pw.applyScore(ctx, msg.VideoID, msg.Score)
}

func (pw *PopularityWorker) applyScore(ctx context.Context, videoID uint, score int) error {
	if pw.cache == nil {
		return nil
	}
	key := pw.cache.Key(hotVideosKey)
	return pw.cache.ZIncrBy(ctx, key, strconv.FormatUint(uint64(videoID), 10), float64(score))
}

// redisEventDeduper 用 Redis 的 SET NX 实现事件去重。
type redisEventDeduper struct {
	cache *redis.Client
}

func newRedisEventDeduper(cache *redis.Client) EventDeduper {
	if cache == nil {
		return nil
	}
	return &redisEventDeduper{cache: cache}
}

func (d *redisEventDeduper) FirstSeen(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	cacheCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	return d.cache.TryLock(cacheCtx, d.cache.Key("%s", key), "1", ttl)
}
