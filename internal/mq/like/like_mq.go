package like

import (
	"context"
	"time"

	"feedsystem_video_go/internal/mq/rabbitmq"
)

const LikeExchange = "like_exchange"
const LikeQueue = "like_queue"

type LikeMessage struct {
	AccountID uint   `json:"account_id"`
	VideoID   uint   `json:"video_id"`
	Action    string `json:"action"` // "like" or "unlike"
}

type LikeMQ struct {
	client *rabbitmq.Client
	queue  string
}

func NewLikeMQ(client *rabbitmq.Client) (*LikeMQ, error) {
	return NewLikeMQOnQueue(client, LikeQueue)
}

// NewLikeMQOnQueue 在指定队列上构建。线上用默认的 LikeQueue；集成测试用独立的队列名，
// 避免测试消费者和线上 Worker 抢同一条队列里的消息。
func NewLikeMQOnQueue(client *rabbitmq.Client, queue string) (*LikeMQ, error) {
	if err := client.DeclareExchange(LikeExchange, "direct", true, false, false, false, nil); err != nil {
		return nil, err
	}
	if _, err := client.DeclareQueue(queue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	if err := client.EnsureDeadLetterQueue(queue); err != nil {
		return nil, err
	}
	if err := client.BindQueue(queue, "like", LikeExchange, false, nil); err != nil {
		return nil, err
	}
	return &LikeMQ{client: client, queue: queue}, nil
}

func (mq *LikeMQ) PublishLike(accountID, videoID uint) error {
	return mq.client.PublishJSON(LikeExchange, "like", LikeMessage{AccountID: accountID, VideoID: videoID, Action: "like"})
}

func (mq *LikeMQ) PublishUnlike(accountID, videoID uint) error {
	return mq.client.PublishJSON(LikeExchange, "like", LikeMessage{AccountID: accountID, VideoID: videoID, Action: "unlike"})
}

// Consume 消费点赞消息。处理失败按 RetryPolicy 重试，超过次数后进 <queue>.dlq 留档。
func (mq *LikeMQ) Consume(ctx context.Context, handler func(ctx context.Context, msg LikeMessage) error) error {
	return rabbitmq.ConsumeJSON(ctx, mq.client, rabbitmq.RetryPolicy{Queue: mq.queue, Timeout: 30 * time.Second}, handler)
}
