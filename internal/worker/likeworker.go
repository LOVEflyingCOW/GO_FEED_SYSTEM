package worker

import (
	"context"
	"errors"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/like"
	mqlike "feedsystem_video_go/internal/mq/like"
	"feedsystem_video_go/internal/pkg/logger"

	"gorm.io/gorm"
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
	if lw.likeMQ == nil {
		return
	}
	logger.Info("LikeWorker", "starting")
	if err := lw.likeMQ.Consume(ctx, lw.handle); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("LikeWorker", "consumer stopped: %v", err)
		return
	}
	<-ctx.Done()
	logger.Info("LikeWorker", "stopped")
}

// handle 把点赞 / 取消点赞落库。消息至少投递一次，所以处理必须能重复执行：
// 点赞本身是幂等的（已点过就直接返回）；取消一个不存在的点赞也按成功处理，而不是让它重试到死信。
func (lw *LikeWorker) handle(ctx context.Context, msg mqlike.LikeMessage) error {
	switch msg.Action {
	case "like":
		if err := lw.likeService.PersistLike(ctx, msg.AccountID, msg.VideoID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, apierror.ErrVideoNotFound) {
				logger.Warn("LikeWorker", "like for a missing video skipped: account=%d video=%d", msg.AccountID, msg.VideoID)
				return nil
			}
			return err
		}
	case "unlike":
		if err := lw.likeService.PersistUnlike(ctx, msg.AccountID, msg.VideoID); err != nil {
			return err
		}
	default:
		logger.Warn("LikeWorker", "unknown action %q ignored: account=%d video=%d", msg.Action, msg.AccountID, msg.VideoID)
	}
	return nil
}
