package worker

import (
	"context"
	"errors"
	"time"

	"feedsystem_video_go/internal/mq/comment"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/sse"

	"gorm.io/gorm"
)

// commentHandleTimeout 是单条评论通知的处理上限。
const commentHandleTimeout = 10 * time.Second

// CommentTargets 查询评论通知该发给谁：视频作者，以及被回复的那条评论的作者。
// 由视频仓库和评论仓库适配实现；查不到（视频已删除等）时返回 gorm.ErrRecordNotFound。
type CommentTargets interface {
	VideoAuthor(ctx context.Context, videoID uint) (uint, error)
	CommentAuthor(ctx context.Context, commentID uint) (uint, error)
}

// Notifier 是给某个账号推送一条通知的能力，*sse.Hub 实现它。
type Notifier interface {
	SendTo(accountID uint, msg interface{}) bool
}

type CommentWorker struct {
	notifier  Notifier
	commentMQ *comment.CommentMQ
	targets   CommentTargets
}

// NewCommentWorker 构建评论通知 Worker。notifier、targets 为 nil 时只消费不发通知。
func NewCommentWorker(notifier Notifier, commentMQ *comment.CommentMQ, targets CommentTargets) *CommentWorker {
	return &CommentWorker{
		notifier:  notifier,
		commentMQ: commentMQ,
		targets:   targets,
	}
}

func (cw *CommentWorker) Run(ctx context.Context) {
	if cw.commentMQ == nil {
		return
	}
	logger.Info("CommentWorker", "starting")
	if err := cw.commentMQ.Consume(ctx, cw.handle); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("CommentWorker", "consumer stopped: %v", err)
		return
	}
	<-ctx.Done()
	logger.Info("CommentWorker", "stopped")
}

// handle 把新评论通知发给该收到的人：视频作者；回复别人的评论时再加上被回复的作者。
// 之前是向所有在线用户广播，等于把每个人的评论都推给了所有人。
func (cw *CommentWorker) handle(ctx context.Context, msg comment.CommentMessage) error {
	if msg.Action != "create" || cw.targets == nil || cw.notifier == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, commentHandleTimeout)
	defer cancel()

	recipients := make(map[uint]bool)
	if author, err := cw.targets.VideoAuthor(ctx, msg.VideoID); err == nil {
		recipients[author] = true
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if msg.ReplyTo != 0 {
		if author, err := cw.targets.CommentAuthor(ctx, msg.ReplyTo); err == nil {
			recipients[author] = true
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}

	notification := sse.Notification{
		Type:   "comment",
		FromID: msg.AccountID,
		Content: map[string]interface{}{
			"video_id":   msg.VideoID,
			"comment_id": msg.ID,
			"reply_to":   msg.ReplyTo,
			"content":    msg.Content,
		},
	}
	for accountID := range recipients {
		if accountID == msg.AccountID {
			continue // 自己评论自己不用通知
		}
		if cw.notifier != nil {
			cw.notifier.SendTo(accountID, notification)
		}
	}
	return nil
}
