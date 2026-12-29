package mqai

import (
	"context"
	"encoding/json"

	"feedsystem_video_go/internal/mq/rabbitmq"
	"feedsystem_video_go/internal/pkg/logger"
)

const Exchange = "ai_exchange"
const AnalyzeQueue = "ai_analyze_queue"
const DeadLetterQueue = "ai_analyze_dlq"
const routingAnalyze = "ai.analyze"

// AnalyzeMessage 携带重试次数，避免失败消息被无限 requeue 打爆队列。
// Reason 只在进入死信队列时写入，便于人工排查。
type AnalyzeMessage struct {
	VideoID uint   `json:"video_id"`
	Attempt int    `json:"attempt"`
	Reason  string `json:"reason,omitempty"`
}

type AIAnalyzeMQ struct {
	client *rabbitmq.Client
}

func NewAIAnalyzeMQ(client *rabbitmq.Client) (*AIAnalyzeMQ, error) {
	if err := client.DeclareExchange(Exchange, "direct", true, false, false, false, nil); err != nil {
		return nil, err
	}
	if _, err := client.DeclareQueue(AnalyzeQueue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	if err := client.BindQueue(AnalyzeQueue, routingAnalyze, Exchange, false, nil); err != nil {
		return nil, err
	}
	// 死信队列只做留档，不绑定交换机；达到重试上限后由 Worker 直接投递。
	if _, err := client.DeclareQueue(DeadLetterQueue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	return &AIAnalyzeMQ{client: client}, nil
}

func (mq *AIAnalyzeMQ) PublishAnalyze(videoID uint, attempt int) error {
	message := AnalyzeMessage{VideoID: videoID, Attempt: attempt}
	return mq.client.PublishJSON(Exchange, routingAnalyze, message)
}

// PublishDeadLetter 保留最后一次失败原因，消息不再自动重试。
func (mq *AIAnalyzeMQ) PublishDeadLetter(message AnalyzeMessage, reason string) error {
	message.Reason = reason
	return mq.client.PublishJSONToQueue(DeadLetterQueue, message)
}

func (mq *AIAnalyzeMQ) Consume(ctx context.Context, handler func(AnalyzeMessage) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	go mq.client.ConsumeLoop(ctx, AnalyzeQueue, "", false, false, false, false, nil, func(body []byte) rabbitmq.DeliveryResult {
		var message AnalyzeMessage
		if err := json.Unmarshal(body, &message); err != nil {
			logger.Printf("[VideoAI] failed to unmarshal analyze message: %v", err)
			return rabbitmq.DeliveryDrop
		}
		if err := handler(message); err != nil {
			logger.Printf("[VideoAI] failed to handle analyze message: %v", err)
			return rabbitmq.DeliveryRequeue
		}
		return rabbitmq.DeliveryAck
	})
	return nil
}

// DeadLetterDepth 返回死信队列当前积压消息数。
// 队列不存在返回 0（说明还没有消息进死信）。
func (mq *AIAnalyzeMQ) DeadLetterDepth() int {
	depth, err := mq.client.QueueDepth(DeadLetterQueue)
	if err != nil {
		logger.Printf("[AIAnalyzeMQ] failed to get dead letter depth: %v", err)
		return 0
	}
	return depth
}

// ReplayDeadLetter 从死信队列取出 count 条消息，重置 attempt 后重新投递到分析队列。
// count<=0 时重放全部。返回实际重放的条数。
func (mq *AIAnalyzeMQ) ReplayDeadLetter(count int) (int, error) {
	replayed := 0
	for {
		if count > 0 && replayed >= count {
			break
		}
		err := mq.client.RequeueOne(DeadLetterQueue, Exchange, routingAnalyze)
		if err != nil {
			if err == rabbitmq.ErrQueueEmpty {
				break
			}
			return replayed, err
		}
		replayed++
	}
	return replayed, nil
}
