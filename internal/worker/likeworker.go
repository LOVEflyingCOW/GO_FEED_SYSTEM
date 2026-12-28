package worker

import (
	"context"
	"feedsystem_video_go/internal/like"
	mqlike "feedsystem_video_go/internal/mq/like"
	"log"
	"time"
)

type LikeWorker struct {
	likeService *like.LikeService
	likeMQ      *mqlike.LikeMQ
}

func NewLikeWorker(likeService *like.LikeService, likeMQ *mqlike.LikeMQ) *LikeWorker {
	return &LikeWorker{
		likeService: likeService,
		likeMQ:      likeMQ,
	}
}

func (lw *LikeWorker) Run(ctx context.Context) {
	log.Println("[LikeWorker] starting...")
	err := lw.likeMQ.Consume(ctx, func(msg mqlike.LikeMessage) error {
		log.Printf("[LikeWorker] received: account=%d, video=%d, action=%s", msg.AccountID, msg.VideoID, msg.Action)

		msgCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		switch msg.Action {
		case "like":
			if err := lw.likeService.PersistLike(msgCtx, msg.AccountID, msg.VideoID); err != nil {
				log.Printf("[LikeWorker] error liking video: %v", err)
				return err
			}
		case "unlike":
			if err := lw.likeService.PersistUnlike(msgCtx, msg.AccountID, msg.VideoID); err != nil {
				log.Printf("[LikeWorker] error unliking video: %v", err)
				return err
			}
		default:
			log.Printf("[LikeWorker] unknown action: %s", msg.Action)
		}

		return nil
	})

	if err != nil {
		log.Printf("[LikeWorker] error starting consumer: %v", err)
		return
	}

	<-ctx.Done()
	log.Println("[LikeWorker] stopped")
}
