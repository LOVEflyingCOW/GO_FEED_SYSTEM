package comment

import (
	"context"
	"time"

	"feedsystem_video_go/internal/mq/rabbitmq"
)

const CommentExchange = "comment_exchange"
const CommentQueue = "comment_queue"

type CommentMessage struct {
	ID        uint   `json:"id"`
	AccountID uint   `json:"account_id"`
	VideoID   uint   `json:"video_id"`
	Content   string `json:"content"`
	ReplyTo   uint   `json:"reply_to,omitempty"`
	Mentioned string `json:"mentioned,omitempty"`
	Action    string `json:"action"` // "create" or "delete"
}

type CommentMQ struct {
	client *rabbitmq.Client
	queue  string
}

func NewCommentMQ(client *rabbitmq.Client) (*CommentMQ, error) {
	return NewCommentMQOnQueue(client, CommentQueue)
}

// NewCommentMQOnQueue 在指定队列上构建，集成测试用独立的队列名。
func NewCommentMQOnQueue(client *rabbitmq.Client, queue string) (*CommentMQ, error) {
	if err := client.DeclareExchange(CommentExchange, "direct", true, false, false, false, nil); err != nil {
		return nil, err
	}
	if _, err := client.DeclareQueue(queue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	if err := client.EnsureDeadLetterQueue(queue); err != nil {
		return nil, err
	}
	if err := client.BindQueue(queue, "comment", CommentExchange, false, nil); err != nil {
		return nil, err
	}
	return &CommentMQ{client: client, queue: queue}, nil
}

func (mq *CommentMQ) PublishCreate(comment CommentMessage) error {
	comment.Action = "create"
	return mq.client.PublishJSON(CommentExchange, "comment", comment)
}

func (mq *CommentMQ) PublishDelete(comment CommentMessage) error {
	comment.Action = "delete"
	return mq.client.PublishJSON(CommentExchange, "comment", comment)
}

// Consume 消费评论消息。处理失败按 RetryPolicy 重试，超过次数后进 <queue>.dlq 留档。
func (mq *CommentMQ) Consume(ctx context.Context, handler func(ctx context.Context, msg CommentMessage) error) error {
	return rabbitmq.ConsumeJSON(ctx, mq.client, rabbitmq.RetryPolicy{Queue: mq.queue, Timeout: 30 * time.Second}, handler)
}
