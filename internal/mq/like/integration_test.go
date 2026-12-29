//go:build integration

// 需要真实的 RabbitMQ（TEST_RABBITMQ_URL），队列名随机，不会碰线上队列。
// 运行方式：go test -tags=integration ./internal/mq/...
package like_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/mq/like"
	"feedsystem_video_go/internal/mq/rabbitmq"
)

func integrationClient(t *testing.T) *rabbitmq.Client {
	t.Helper()
	client, err := rabbitmq.NewClient(config.RabbitMQConfig{
		Host:     envOr("TEST_RABBITMQ_HOST", "localhost"),
		Port:     5672,
		Username: envOr("TEST_RABBITMQ_USER", "admin"),
		Password: envOr("TEST_RABBITMQ_PASSWORD", "password123"),
	})
	if err != nil {
		t.Skipf("RabbitMQ not available: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func TestIntegration_LikeRoundTrip(t *testing.T) {
	client := integrationClient(t)
	queue := fmt.Sprintf("zc_test_like_%d_%d", os.Getpid(), time.Now().UnixNano())
	mq, err := like.NewLikeMQOnQueue(client, queue)
	if err != nil {
		t.Fatalf("NewLikeMQOnQueue: %v", err)
	}
	t.Cleanup(func() {
		_ = client.DeleteQueue(queue, false, false)
		_ = client.DeleteQueue(rabbitmq.DeadLetterQueue(queue), false, false)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan like.LikeMessage, 4)
	if err := mq.Consume(ctx, func(_ context.Context, m like.LikeMessage) error {
		got <- m
		return nil
	}); err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if err := mq.PublishLike(1, 100); err != nil {
		t.Fatalf("PublishLike: %v", err)
	}
	if err := mq.PublishUnlike(2, 200); err != nil {
		t.Fatalf("PublishUnlike: %v", err)
	}
	for _, want := range []like.LikeMessage{{AccountID: 1, VideoID: 100, Action: "like"}, {AccountID: 2, VideoID: 200, Action: "unlike"}} {
		select {
		case m := <-got:
			if m != want {
				t.Fatalf("got %+v, want %+v", m, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %+v", want)
		}
	}
}
