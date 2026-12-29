package mqpopularity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"feedsystem_video_go/internal/mq/rabbitmq"
)

const PopularityExchange = "popularity_exchange"
const PopularityQueue = "popularity_queue"

type PopularityMessage struct {
	// EventID 标识一次热度事件。消息可能被重投，消费端用它去重，分数只加一次。
	EventID   string `json:"event_id"`
	VideoID   uint   `json:"video_id"`
	AccountID uint   `json:"account_id"`
	Action    string `json:"action"` // "view", "like", "comment", "share"
	Score     int    `json:"score"`  // 权重分数
}

type PopularityMQ struct {
	client *rabbitmq.Client
	queue  string
}

func NewPopularityMQ(client *rabbitmq.Client) (*PopularityMQ, error) {
	return NewPopularityMQOnQueue(client, PopularityQueue)
}

// NewPopularityMQOnQueue 在指定队列上构建，集成测试用独立的队列名。
func NewPopularityMQOnQueue(client *rabbitmq.Client, queue string) (*PopularityMQ, error) {
	if err := client.DeclareExchange(PopularityExchange, "direct", true, false, false, false, nil); err != nil {
		return nil, err
	}
	if _, err := client.DeclareQueue(queue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	if err := client.EnsureDeadLetterQueue(queue); err != nil {
		return nil, err
	}
	if err := client.BindQueue(queue, "popularity", PopularityExchange, false, nil); err != nil {
		return nil, err
	}
	return &PopularityMQ{client: client, queue: queue}, nil
}

// Publish 投递一条热度事件；没有 EventID 的消息在这里补一个随机 ID。
func (mq *PopularityMQ) Publish(msg PopularityMessage) error {
	if msg.EventID == "" {
		msg.EventID = newEventID()
	}
	return mq.client.PublishJSON(PopularityExchange, "popularity", msg)
}

func (mq *PopularityMQ) PublishView(videoID, accountID uint) error {
	return mq.Publish(PopularityMessage{VideoID: videoID, AccountID: accountID, Action: "view", Score: 1})
}

func (mq *PopularityMQ) PublishLike(videoID, accountID uint) error {
	return mq.Publish(PopularityMessage{VideoID: videoID, AccountID: accountID, Action: "like", Score: 5})
}

func (mq *PopularityMQ) PublishComment(videoID, accountID uint) error {
	return mq.Publish(PopularityMessage{VideoID: videoID, AccountID: accountID, Action: "comment", Score: 10})
}

// Consume 消费热度消息。处理失败按 RetryPolicy 重试，超过次数后进 <queue>.dlq 留档。
func (mq *PopularityMQ) Consume(ctx context.Context, handler func(ctx context.Context, msg PopularityMessage) error) error {
	return rabbitmq.ConsumeJSON(ctx, mq.client, rabbitmq.RetryPolicy{Queue: mq.queue, Timeout: 15 * time.Second}, handler)
}

// newEventID 生成消息去重用的随机 ID。
func newEventID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
