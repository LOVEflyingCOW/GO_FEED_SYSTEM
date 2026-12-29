package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rabbitmq/amqp091-go"

	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/pkg/logger"
)

type Client struct {
	cfg     config.RabbitMQConfig
	mu      sync.RWMutex
	conn    *amqp091.Connection
	channel *amqp091.Channel
}

func NewClient(cfg config.RabbitMQConfig) (*Client, error) {
	c := &Client{cfg: cfg}
	if err := c.connectLocked(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) dsn() string {
	return fmt.Sprintf("amqp://%s:%s@%s:%d/",
		c.cfg.Username, c.cfg.Password, c.cfg.Host, c.cfg.Port)
}

func (c *Client) connectLocked() error {
	if c.conn != nil && !c.conn.IsClosed() && c.channel != nil && !c.channel.IsClosed() {
		return nil
	}

	if c.conn != nil {
		_ = c.conn.Close()
	}

	conn, err := amqp091.Dial(c.dsn())
	if err != nil {
		return err
	}

	channel, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return err
	}

	c.conn = conn
	c.channel = channel
	return nil
}

// Reconnect 关闭现有连接并重建，供断线后自动恢复。
func (c *Client) Reconnect() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.channel != nil {
		_ = c.channel.Close()
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}

	c.conn = nil
	c.channel = nil
	return c.connectLocked()
}

// DeclareQueue 允许调用方传入被动声明参数；queueDeclare 是 amqp091 的 Queue.Declare 被动变体。
// QueueInfo 用 QueueDeclare 查询已声明队列的积压数（durable=true 匹配现有队列参数）。
func (c *Client) QueueInfo(name string) (amqp091.Queue, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return amqp091.Queue{}, fmt.Errorf("channel is nil")
	}
	return c.channel.QueueDeclare(name, true, false, false, false, nil)
}

// QueueDepth 返回指定队列当前积压的消息数。
// 队列不存在时返回 error（调用方决定是否算 0 条）。
func (c *Client) QueueDepth(name string) (int, error) {
	info, err := c.QueueInfo(name)
	if err != nil {
		return 0, err
	}
	return info.Messages, nil
}

// RequeueOne 从 sourceQueue 取一条消息，重新投递到 targetExchange/targetRoutingKey，
// 然后 ack 原消息。用于死信重放。
// 队列为空时返回 ErrQueueEmpty（由调用方决定是否特殊处理）。
func (c *Client) RequeueOne(sourceQueue, targetExchange, targetRoutingKey string) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return fmt.Errorf("channel is nil")
	}

	// noAck=true：收到即自动确认，省掉手动 ack 的步骤
	msg, ok, err := c.channel.Get(sourceQueue, false)
	if err != nil {
		return err
	}
	if !ok {
		return ErrQueueEmpty
	}

	if err := c.channel.PublishWithContext(context.Background(), targetExchange, targetRoutingKey, false, false, amqp091.Publishing{
		ContentType: msg.ContentType,
		Body:        msg.Body,
	}); err != nil {
		// 重投递失败，Nack + requeue 让它还留在死信队列
		_ = msg.Nack(false, true)
		return err
	}
	return msg.Ack(false)
}

// ErrQueueEmpty 队列为空时 RequeueOne 返回这个哨兵错误，调用方可以检查它做友好处理。
var ErrQueueEmpty = errors.New("rabbitmq: queue is empty")

// DeclareQueue 允许调用方传入 passive 等声明参数；passive=true 时只查询不创建。
func (c *Client) DeclareQueue(name string, durable, autoDelete, exclusive, noWait bool, args amqp091.Table) (amqp091.Queue, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return amqp091.Queue{}, fmt.Errorf("channel is nil")
	}
	return c.channel.QueueDeclare(name, durable, autoDelete, exclusive, noWait, args)
}

func (c *Client) DeclareExchange(name, kind string, durable, autoDelete, internal, noWait bool, args amqp091.Table) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return fmt.Errorf("channel is nil")
	}
	return c.channel.ExchangeDeclare(name, kind, durable, autoDelete, internal, noWait, args)
}

func (c *Client) BindQueue(queueName, routingKey, exchangeName string, noWait bool, args amqp091.Table) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return fmt.Errorf("channel is nil")
	}
	return c.channel.QueueBind(queueName, routingKey, exchangeName, noWait, args)
}

func (c *Client) Publish(exchange, routingKey string, mandatory, immediate bool, msg amqp091.Publishing) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return fmt.Errorf("channel is nil")
	}
	return c.channel.PublishWithContext(context.Background(), exchange, routingKey, mandatory, immediate, msg)
}

func (c *Client) Consume(queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp091.Table) (<-chan amqp091.Delivery, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return nil, fmt.Errorf("channel is nil")
	}
	return c.channel.Consume(queue, consumer, autoAck, exclusive, noLocal, noWait, args)
}

func (c *Client) PublishJSON(exchange, routingKey string, body interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}

	return c.Publish(exchange, routingKey, false, false, amqp091.Publishing{
		ContentType: "application/json",
		Body:        data,
		Expiration:  "60000",
	})
}

// PublishJSONToQueue 直接投递到指定队列（默认交换机），用于死信留档。
// 不设置消息过期时间，避免死信在被排查前自动消失。
func (c *Client) PublishJSONToQueue(queue string, body interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.Publish("", queue, false, false, amqp091.Publishing{
		ContentType: "application/json",
		Body:        data,
	})
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.channel != nil {
		if err := c.channel.Close(); err != nil {
			logger.Printf("warning: failed to close channel: %v", err)
		}
	}
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *Client) Ping() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.conn == nil {
		return fmt.Errorf("connection is nil")
	}
	if c.conn.IsClosed() {
		return fmt.Errorf("connection is closed")
	}
	return nil
}

// DeliveryResult 描述一条消息的处理结果，用于统一 Ack/Nack 语义。
type DeliveryResult int

const (
	// DeliveryAck 处理成功，确认消息。
	DeliveryAck DeliveryResult = iota
	// DeliveryRequeue 处理失败，重新入队稍后重试。
	DeliveryRequeue
	// DeliveryDrop 消息无法解析，丢弃。
	DeliveryDrop
)

// WaitCtx 等待 d 时长，若 ctx 先取消则返回 false。
func WaitCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		select {
		case <-ctx.Done():
			return false
		default:
			return true
		}
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// ConsumeLoop 持续消费 queue，直到 ctx 取消；连接/通道断开时自动重连。
// handler 返回 DeliveryResult 以决定 Ack/Nack。只需要消息体的简单消费者用它；
// 需要读 header（如重试次数）的用 ConsumeDelivery 或 ConsumeJSON。
func (c *Client) ConsumeLoop(ctx context.Context, queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp091.Table, handler func(body []byte) DeliveryResult) {
	c.ConsumeDelivery(ctx, queue, consumer, autoAck, exclusive, noLocal, noWait, args, func(d amqp091.Delivery) DeliveryResult {
		return handler(d.Body)
	})
}

// ConsumeDelivery 与 ConsumeLoop 相同，但把整条消息（含 header）交给 handler。
func (c *Client) ConsumeDelivery(ctx context.Context, queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp091.Table, handler func(d amqp091.Delivery) DeliveryResult) {
	const reconnectDelay = 2 * time.Second

	for {
		if err := ctx.Err(); err != nil {
			logger.Printf("consumer stopped for queue %s: %v", queue, err)
			return
		}

		msgs, err := c.Consume(queue, consumer, autoAck, exclusive, noLocal, noWait, args)
		if err != nil {
			logger.Printf("failed to consume queue %s: %v, reconnecting...", queue, err)
			if rerr := c.Reconnect(); rerr != nil {
				logger.Printf("failed to reconnect rabbitmq: %v", rerr)
			}
			if !WaitCtx(ctx, reconnectDelay) {
				return
			}
			continue
		}

		func() {
			for {
				select {
				case <-ctx.Done():
					return
				case d, ok := <-msgs:
					if !ok {
						return
					}

					switch handler(d) {
					case DeliveryAck:
						if err := d.Ack(false); err != nil {
							logger.Printf("failed to ack message: %v", err)
						}
					case DeliveryRequeue:
						if err := d.Nack(false, true); err != nil {
							logger.Printf("failed to nack message: %v", err)
						}
					case DeliveryDrop:
						if err := d.Nack(false, false); err != nil {
							logger.Printf("failed to nack message: %v", err)
						}
					default:
						if err := d.Nack(false, false); err != nil {
							logger.Printf("failed to nack message: %v", err)
						}
					}
				}
			}
		}()

		if ctx.Err() != nil {
			logger.Printf("consumer stopped for queue %s: %v", queue, ctx.Err())
			return
		}

		logger.Printf("consume channel closed for queue %s, reconnecting...", queue)
		if rerr := c.Reconnect(); rerr != nil {
			logger.Printf("failed to reconnect rabbitmq: %v", rerr)
		}
		if !WaitCtx(ctx, reconnectDelay) {
			return
		}
	}
}

// DeleteQueue 删除队列；ifUnused / ifEmpty 为 true 时只在无消费者 / 无消息时删除。集成测试清理用。
func (c *Client) DeleteQueue(name string, ifUnused, ifEmpty bool) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.channel == nil {
		return fmt.Errorf("channel is nil")
	}
	_, err := c.channel.QueueDelete(name, ifUnused, ifEmpty, false)
	return err
}
