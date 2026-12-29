package rabbitmq

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rabbitmq/amqp091-go"
)

func TestDecideRetry(t *testing.T) {
	policy := RetryPolicy{Queue: "q", MaxAttempts: 3, Backoff: time.Second, MaxBackoff: 5 * time.Second}

	if out, n, _ := DecideRetry(policy, amqp091.Delivery{}, nil); out != OutcomeAck || n != 0 {
		t.Fatalf("success: outcome=%v attempt=%d, want ack", out, n)
	}

	// 第一次失败：重投，次数变 1，退避 1s
	out, n, backoff := DecideRetry(policy, amqp091.Delivery{}, errors.New("boom"))
	if out != OutcomeRetry || n != 1 || backoff != time.Second {
		t.Fatalf("first failure: outcome=%v attempt=%d backoff=%v", out, n, backoff)
	}

	// 第二次失败：次数变 2，退避翻倍到 2s；已重试 2 次（等于上限 3）时进死信
	out, n, backoff = DecideRetry(policy, amqp091.Delivery{Headers: amqp091.Table{RetryHeader: int64(1)}}, errors.New("boom"))
	if out != OutcomeRetry || n != 2 || backoff != 2*time.Second {
		t.Fatalf("second failure: outcome=%v attempt=%d backoff=%v", out, n, backoff)
	}
	out, n, _ = DecideRetry(policy, amqp091.Delivery{Headers: amqp091.Table{RetryHeader: int64(2)}}, errors.New("boom"))
	if out != OutcomeDeadLetter || n != 3 {
		t.Fatalf("third failure: outcome=%v attempt=%d, want dead letter", out, n)
	}

	// 退避有上限
	slow := RetryPolicy{Queue: "q", MaxAttempts: 10, Backoff: time.Second, MaxBackoff: 3 * time.Second}
	_, _, backoff = DecideRetry(slow, amqp091.Delivery{Headers: amqp091.Table{RetryHeader: int64(6)}}, errors.New("boom"))
	if backoff != 3*time.Second {
		t.Fatalf("backoff should cap at MaxBackoff, got %v", backoff)
	}

	// header 里的类型不认或者次数是 0 都按首次处理
	for _, v := range []interface{}{"garbage", nil} {
		if out, n, _ := DecideRetry(policy, amqp091.Delivery{Headers: amqp091.Table{RetryHeader: v}}, errors.New("boom")); out != OutcomeRetry || n != 1 {
			t.Fatalf("header %v: outcome=%v attempt=%d", v, out, n)
		}
	}
}

func TestRetryPolicyDefaults(t *testing.T) {
	p := RetryPolicy{Queue: "q"}.withDefaults()
	if p.MaxAttempts != DefaultMaxAttempts || p.Backoff != DefaultBackoff || p.MaxBackoff != DefaultMaxBackoff {
		t.Fatalf("defaults not applied: %+v", p)
	}
	if DeadLetterQueue("like_queue") != "like_queue.dlq" {
		t.Fatal("unexpected dead letter queue name")
	}
}

// fakePublisher 记录重投 / 死信投递，并按测试需要失败。
type fakePublisher struct {
	failDLQ      bool
	failRetry    bool
	published    []amqp091.Publishing
	destinations []string
}

func (f *fakePublisher) Publish(exchange, routingKey string, mandatory, immediate bool, msg amqp091.Publishing) error {
	if f.failDLQ && routingKey == "q.dlq" {
		return errors.New("dlq unavailable")
	}
	if f.failRetry && routingKey == "q" {
		return errors.New("republish failed")
	}
	f.published = append(f.published, msg)
	f.destinations = append(f.destinations, exchange+">"+routingKey)
	return nil
}

func TestHandleWithRetry_RetriesWithBackoffHeader(t *testing.T) {
	pub := &fakePublisher{}
	policy := RetryPolicy{Queue: "q", MaxAttempts: 3, Backoff: time.Millisecond}
	body := []byte(`{"a":1}`)
	d := amqp091.Delivery{ContentType: "application/json", Body: body, Headers: amqp091.Table{"keep": "me"}}

	res := handleWithRetry(context.Background(), pub, d, policy, errors.New("boom"))
	if res != DeliveryAck {
		t.Fatalf("result = %v, want ack (message is republished)", res)
	}
	if len(pub.published) != 1 || pub.destinations[0] != ">q" {
		t.Fatalf("expected one republish to the queue, got %+v", pub.destinations)
	}
	got := pub.published[0]
	if string(got.Body) != string(body) || got.ContentType != "application/json" {
		t.Fatal("republished message must keep body and content type")
	}
	if got.Headers[RetryHeader] != int64(1) || got.Headers["keep"] != "me" {
		t.Fatalf("republished headers = %v, want retry=1 and original headers kept", got.Headers)
	}
}

func TestHandleWithRetry_MovesToDeadLetter(t *testing.T) {
	pub := &fakePublisher{}
	policy := RetryPolicy{Queue: "q", MaxAttempts: 2}
	d := amqp091.Delivery{Body: []byte(`{}`), Headers: amqp091.Table{RetryHeader: int64(1)}}

	res := handleWithRetry(context.Background(), pub, d, policy, errors.New("still failing"))
	if res != DeliveryAck {
		t.Fatalf("result = %v, want ack (message is parked in the dlq)", res)
	}
	if len(pub.published) != 1 || pub.destinations[0] != ">q.dlq" {
		t.Fatalf("expected one publish to the dead letter queue, got %+v", pub.destinations)
	}
	if pub.published[0].Headers[ReasonHeader] != "still failing" || pub.published[0].Headers[RetryHeader] != int64(2) {
		t.Fatalf("dead letter headers = %v", pub.published[0].Headers)
	}
}

// 投递失败时不能确认消息：退回到 nack 重回队列，宁可多试一次也不丢。
func TestHandleWithRetry_RequeuesWhenPublishFails(t *testing.T) {
	d := amqp091.Delivery{Body: []byte(`{}`)}

	retryPub := &fakePublisher{failRetry: true}
	if res := handleWithRetry(context.Background(), retryPub, d, RetryPolicy{Queue: "q"}, errors.New("boom")); res != DeliveryRequeue {
		t.Fatalf("republish failure: result = %v, want requeue", res)
	}

	dlqPub := &fakePublisher{failDLQ: true}
	exhausted := amqp091.Delivery{Body: []byte(`{}`), Headers: amqp091.Table{RetryHeader: int64(10)}}
	if res := handleWithRetry(context.Background(), dlqPub, exhausted, RetryPolicy{Queue: "q", MaxAttempts: 2}, errors.New("boom")); res != DeliveryRequeue {
		t.Fatalf("dead letter failure: result = %v, want requeue", res)
	}
}

// ctx 取消时不再等待退避，直接把消息放回队列。
func TestHandleWithRetry_ContextCancelledDuringBackoff(t *testing.T) {
	pub := &fakePublisher{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := handleWithRetry(ctx, pub, amqp091.Delivery{}, RetryPolicy{Queue: "q", Backoff: time.Hour}, errors.New("boom"))
	if res != DeliveryRequeue || len(pub.published) != 0 {
		t.Fatalf("result = %v published=%d, want requeue without republishing", res, len(pub.published))
	}
}

func TestAttempt(t *testing.T) {
	if Attempt(amqp091.Delivery{}) != 0 {
		t.Fatal("no headers means first attempt")
	}
	for _, v := range []interface{}{int64(3), int32(3), 3, float64(3)} {
		if Attempt(amqp091.Delivery{Headers: amqp091.Table{RetryHeader: v}}) != 3 {
			t.Fatalf("header %v (%T) should read as 3", v, v)
		}
	}
}
