package worker

import (
	"context"
	"log"
	"strconv"

	"feedsystem_video_go/internal/middleware/redis"
	mqpopularity "feedsystem_video_go/internal/mq/popularity"
)

const hotVideosKey = "hot:videos"

type PopularityWorker struct {
	cache        *redis.Client
	popularityMQ *mqpopularity.PopularityMQ
}

func NewPopularityWorker(cache *redis.Client, popularityMQ *mqpopularity.PopularityMQ) *PopularityWorker {
	return &PopularityWorker{
		cache:        cache,
		popularityMQ: popularityMQ,
	}
}

func (pw *PopularityWorker) Run(ctx context.Context) {
	log.Println("[PopularityWorker] starting...")
	err := pw.popularityMQ.Consume(ctx, func(msg mqpopularity.PopularityMessage) error {
		log.Printf("[PopularityWorker] received: video=%d, action=%s, score=%d", msg.VideoID, msg.Action, msg.Score)

		if err := pw.applyScore(ctx, msg.VideoID, msg.Score); err != nil {
			log.Printf("[PopularityWorker] failed to apply popularity score: %v", err)
			return err
		}

		return nil
	})

	if err != nil {
		log.Printf("[PopularityWorker] error starting consumer: %v", err)
		return
	}

	<-ctx.Done()
	log.Println("[PopularityWorker] stopped")
}

func (pw *PopularityWorker) applyScore(ctx context.Context, videoID uint, score int) error {
	if pw.cache == nil || score == 0 {
		return nil
	}

	key := pw.cache.Key(hotVideosKey)
	return pw.cache.ZIncrBy(ctx, key, strconv.FormatUint(uint64(videoID), 10), float64(score))
}
