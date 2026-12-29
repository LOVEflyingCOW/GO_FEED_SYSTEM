//go:build integration

// 需要真实的 RabbitMQ。连接地址来自 TEST_RABBITMQ_URL（默认本机开发实例），
// 运行方式：go test -tags=integration ./internal/mq/...
// 所有队列都用随机名字，测试结束即删除，不会碰线上队列。
package rabbitmq_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/mq/rabbitmq"

	"github.com/rabbitmq/amqp091-go"
)

func integrationClient(t *testing.T) *rabbitmq.Client {
	t.Helper()
	raw := os.Getenv("TEST_RABBITMQ_URL")
	if raw == "" {
		raw = "amqp://admin:password123@localhost:5672/"
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("TEST_RABBITMQ_URL: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	password, ok := u.User.Password()
	if !ok || password == "" {
		password = os.Getenv("TEST_RABBITMQ_PASSWORD")
	}
	client, err := rabbitmq.NewClient(config.RabbitMQConfig{
		Host:     u.Hostname(),
		Port:     port,
		Username: u.User.Username(),
		Password: password,
	})
	if err != nil {
		t.Skipf("RabbitMQ not available: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func uniqueQueue(t *testing.T, client *rabbitmq.Client, name string) string {
	t.Helper()
	queue := fmt.Sprintf("zc_test_%s_%d_%d", name, os.Getpid(), time.Now().UnixNano())
	_, err := client.DeclareQueue(queue, true, false, false, false, nil)
	if err != nil {
		t.Fatalf("declare %s: %v", queue, err)
	}
	t.Cleanup(func() {
		_ = client.DeleteQueue(queue, false, false)
		_ = client.DeleteQueue(rabbitmq.DeadLetterQueue(queue), false, false)
	})
	return queue
}

type probe struct {
	VideoID uint `json:"video_id"`
}

func TestIntegration_PublishAndConsume(t *testing.T) {
	client := integrationClient(t)
	queue := uniqueQueue(t, client, "roundtrip")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan probe, 1)
	if err := rabbitmq.ConsumeJSON(ctx, client, rabbitmq.RetryPolicy{Queue: queue}, func(_ context.Context, m probe) error {
		got <- m
		return nil
	}); err != nil {
		t.Fatalf("ConsumeJSON: %v", err)
	}
	if err := client.PublishJSON("", queue, probe{VideoID: 42}); err != nil {
		t.Fatalf("PublishJSON: %v", err)
	}

	select {
	case m := <-got:
		if m.VideoID != 42 {
			t.Fatalf("got %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("message not delivered")
	}
	if depth, _ := client.QueueDepth(queue); depth != 0 {
		t.Fatalf("queue should be empty after ack, has %d", depth)
	}
}

// 处理失败的消息带退避重投，次数记在 header 里；到达上限后进入死信队列并带上最后一次错误。
func TestIntegration_RetryThenDeadLetter(t *testing.T) {
	client := integrationClient(t)
	queue := uniqueQueue(t, client, "retry")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	attempts := make(chan int, 10)
	if err := rabbitmq.ConsumeJSON(ctx, client, rabbitmq.RetryPolicy{Queue: queue, MaxAttempts: 3, Backoff: 50 * time.Millisecond}, func(_ context.Context, m probe) error {
		attempts <- 1
		return errors.New("always fails")
	}); err != nil {
		t.Fatalf("ConsumeJSON: %v", err)
	}
	if err := client.PublishJSON("", queue, probe{VideoID: 7}); err != nil {
		t.Fatalf("PublishJSON: %v", err)
	}

	deadline := time.After(10 * time.Second)
	for i := 0; i < 3; i++ {
		select {
		case <-attempts:
		case <-deadline:
			t.Fatalf("only %d attempts seen", i)
		}
	}
	select {
	case <-attempts:
		t.Fatal("handler must not run more than MaxAttempts times")
	case <-time.After(300 * time.Millisecond):
	}

	// 原队列清空，死信队列里有这条消息，header 带重试次数和原因
	if depth, _ := client.QueueDepth(queue); depth != 0 {
		t.Fatalf("queue should be empty, has %d", depth)
	}
	if depth, _ := client.QueueDepth(rabbitmq.DeadLetterQueue(queue)); depth != 1 {
		t.Fatalf("dead letter queue should hold exactly one message, has %d", depth)
	}
	msg, ok, err := consumeOne(t, client, rabbitmq.DeadLetterQueue(queue))
	if err != nil || !ok {
		t.Fatalf("read dead letter: ok=%v err=%v", ok, err)
	}
	if got := msg.Headers[rabbitmq.RetryHeader]; got != int64(3) {
		t.Fatalf("x-retry = %v, want 3", got)
	}
	if got := msg.Headers[rabbitmq.ReasonHeader]; got != "always fails" {
		t.Fatalf("x-reason = %v", got)
	}
	_ = msg.Ack(false)
}

// RequeueOne 把死信搬回原队列，body 原样保留。
func TestIntegration_RequeueOneFromDeadLetter(t *testing.T) {
	client := integrationClient(t)
	queue := uniqueQueue(t, client, "requeue")
	dlq := rabbitmq.DeadLetterQueue(queue)

	if err := client.PublishJSONToQueue(dlq, probe{VideoID: 99}); err != nil {
		t.Fatalf("PublishJSONToQueue: %v", err)
	}
	if err := client.RequeueOne(dlq, "", queue); err != nil {
		t.Fatalf("RequeueOne: %v", err)
	}
	if err := client.RequeueOne(dlq, "", queue); !errors.Is(err, rabbitmq.ErrQueueEmpty) {
		t.Fatalf("second RequeueOne err = %v, want ErrQueueEmpty", err)
	}

	msg, ok, err := consumeOne(t, client, queue)
	if err != nil || !ok {
		t.Fatalf("read replayed: ok=%v err=%v", ok, err)
	}
	if string(msg.Body) != `{"video_id":99}` {
		t.Fatalf("body = %s", msg.Body)
	}
	_ = msg.Ack(false)
}

func consumeOne(t *testing.T, client *rabbitmq.Client, queue string) (amqp091.Delivery, bool, error) {
	t.Helper()
	var lastErr error
	for i := 0; i < 50; i++ {
		msgs, err := client.Consume(queue, "", false, false, false, false, nil)
		if err != nil {
			return amqp091.Delivery{}, false, err
		}
		select {
		case d, ok := <-msgs:
			if !ok {
				lastErr = errors.New("channel closed")
			}
			return d, ok, nil
		case <-time.After(2 * time.Second):
			lastErr = errors.New("timeout")
		}
	}
	return amqp091.Delivery{}, false, lastErr
}
