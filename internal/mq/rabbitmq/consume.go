package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rabbitmq/amqp091-go"

	"feedsystem_video_go/internal/pkg/logger"
)

// 消息 header 里记录重试信息的键。重投时次数随消息一起走，不依赖消费者自身的内存。
const (
	RetryHeader  = "x-retry"
	ReasonHeader = "x-reason"
	// DefaultMaxAttempts 是含首次在内的默认最大尝试次数。
	DefaultMaxAttempts = 5
	// DefaultBackoff 是第一次重试前的等待；之后按次数翻倍，最长 DefaultMaxBackoff。
	DefaultBackoff    = 2 * time.Second
	DefaultMaxBackoff = 30 * time.Second
)

// RetryPolicy 描述一条消息处理失败后怎么办：带退避重投几次，超过上限后进死信队列留档。
type RetryPolicy struct {
	Queue       string        // 消费的队列，重投时投回这里
	MaxAttempts int           // 含首次在内的最大尝试次数；<=0 时按 DefaultMaxAttempts
	Backoff     time.Duration // 第一次重试前的等待；<=0 时按 DefaultBackoff
	MaxBackoff  time.Duration // 退避上限；<=0 时按 DefaultMaxBackoff
	Timeout     time.Duration // 单条消息的处理超时；<=0 表示不限制
}

// DeadLetterQueue 返回队列对应的死信队列名。
func DeadLetterQueue(queue string) string {
	return queue + ".dlq"
}

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = DefaultMaxAttempts
	}
	if p.Backoff <= 0 {
		p.Backoff = DefaultBackoff
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = DefaultMaxBackoff
	}
	return p
}

// EnsureDeadLetterQueue 声明队列的死信队列（已存在时什么都不做）。死信只留档，不绑定交换机。
func (c *Client) EnsureDeadLetterQueue(queue string) error {
	_, err := c.DeclareQueue(DeadLetterQueue(queue), true, false, false, false, nil)
	return err
}

// Attempt 读出消息已经重试过的次数（首次投递为 0）。
func Attempt(d amqp091.Delivery) int {
	if d.Headers == nil {
		return 0
	}
	switch v := d.Headers[RetryHeader].(type) {
	case int64:
		return int(v)
	case int32:
		return int(v)
	case int:
		return v
	case float64:
		return int(v)
	}
	return 0
}

// Outcome 是一条失败消息的去向。
type Outcome int

const (
	OutcomeAck        Outcome = iota // 处理成功，确认
	OutcomeRetry                     // 重投回原队列，次数加一
	OutcomeDeadLetter                // 到达上限，投递到死信队列
)

// DecideRetry 是失败处理的决策：成功就确认；未到上限就带退避重投；到了上限进死信。
// 它是纯函数，方便单独测试；真正做 AMQP 操作的是 HandleWithRetry。
func DecideRetry(policy RetryPolicy, d amqp091.Delivery, err error) (Outcome, int, time.Duration) {
	if err == nil {
		return OutcomeAck, 0, 0
	}
	policy = policy.withDefaults()
	next := Attempt(d) + 1
	if next >= policy.MaxAttempts {
		return OutcomeDeadLetter, next, 0
	}
	// 2s、4s、8s……避免持续失败的消息在队列里热循环
	backoff := policy.Backoff
	for i := 1; i < next; i++ {
		backoff *= 2
		if backoff >= policy.MaxBackoff {
			backoff = policy.MaxBackoff
			break
		}
	}
	return OutcomeRetry, next, backoff
}

// publisher 是重投 / 投死信用到的最小能力，*Client 实现它；测试里用假实现替换。
type publisher interface {
	Publish(exchange, routingKey string, mandatory, immediate bool, msg amqp091.Publishing) error
}

// HandleWithRetry 按 DecideRetry 的结果处理一条已经执行过 handler 的消息：
// 重投时把次数写进 header 再投回原队列并确认原消息；进死信时把最后一次错误写进 header 投到死信队列。
// 投递失败就 nack 重回队列（次数不变），宁可多试一次也不丢消息。
func (c *Client) HandleWithRetry(ctx context.Context, d amqp091.Delivery, policy RetryPolicy, err error) DeliveryResult {
	return handleWithRetry(ctx, c, d, policy, err)
}

func handleWithRetry(ctx context.Context, pub publisher, d amqp091.Delivery, policy RetryPolicy, err error) DeliveryResult {
	outcome, attempt, backoff := DecideRetry(policy, d, err)
	switch outcome {
	case OutcomeAck:
		return DeliveryAck
	case OutcomeDeadLetter:
		reason := ""
		if err != nil {
			reason = err.Error()
		}
		if perr := pub.Publish("", DeadLetterQueue(policy.Queue), false, false, amqp091.Publishing{
			ContentType: d.ContentType,
			Body:        d.Body,
			Headers: amqp091.Table{
				RetryHeader:  int64(attempt),
				ReasonHeader: reason,
			},
		}); perr != nil {
			logger.Error("rabbitmq", "failed to move message to dead letter queue: queue=%s err=%v", policy.Queue, perr)
			return DeliveryRequeue
		}
		logger.Error("rabbitmq", "message moved to dead letter queue: queue=%s dlq=%s attempts=%d err=%v", policy.Queue, DeadLetterQueue(policy.Queue), attempt, reason)
		return DeliveryAck
	default:
		if !WaitCtx(ctx, backoff) {
			return DeliveryRequeue
		}
		headers := amqp091.Table{}
		for k, v := range d.Headers {
			headers[k] = v
		}
		headers[RetryHeader] = int64(attempt)
		if perr := pub.Publish("", policy.Queue, false, false, amqp091.Publishing{
			ContentType: d.ContentType,
			Body:        d.Body,
			Headers:     headers,
		}); perr != nil {
			logger.Warn("rabbitmq", "failed to republish message for retry, requeueing instead: queue=%s err=%v", policy.Queue, perr)
			return DeliveryRequeue
		}
		logger.Warn("rabbitmq", "message handler failed, will retry: queue=%s attempt=%d backoff=%s err=%v", policy.Queue, attempt, backoff, err)
		return DeliveryAck
	}
}

// ConsumeJSON 在 queue 上持续消费 JSON 消息并交给 handler。失败按 RetryPolicy 重试，
// 处理 panic 也算失败；ctx 取消后停止，连接断开时自动重连。
func ConsumeJSON[T any](ctx context.Context, c *Client, policy RetryPolicy, handler func(ctx context.Context, msg T) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	policy = policy.withDefaults()

	go c.ConsumeDelivery(ctx, policy.Queue, "", false, false, false, false, nil, func(d amqp091.Delivery) DeliveryResult {
		var msg T
		if err := json.Unmarshal(d.Body, &msg); err != nil {
			// 解析不了的消息重试也没用，但仍走统一路径：到上限后进死信留档
			return handleWithRetry(ctx, c, d, policy, fmt.Errorf("invalid message: %w", err))
		}

		msgCtx, cancel := ctx, context.CancelFunc(func() {})
		if policy.Timeout > 0 {
			msgCtx, cancel = context.WithTimeout(ctx, policy.Timeout)
		}
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("panic: %v", r)
				}
			}()
			return handler(msgCtx, msg)
		}()
		cancel()

		return handleWithRetry(ctx, c, d, policy, err)
	})
	return nil
}
