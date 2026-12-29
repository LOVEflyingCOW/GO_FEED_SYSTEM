//go:build integration

// 需要真实的 RabbitMQ（TEST_RABBITMQ_HOST/USER/PASSWORD），队列名随机。
package comment_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/mq/comment"
	"feedsystem_video_go/internal/mq/rabbitmq"
)

func TestIntegration_CommentRoundTrip(t *testing.T) {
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
	queue := fmt.Sprintf("zc_test_comment_%d_%d", os.Getpid(), time.Now().UnixNano())
	mq, err := comment.NewCommentMQOnQueue(client, queue)
	if err != nil {
		t.Fatalf("NewCommentMQOnQueue: %v", err)
	}
	t.Cleanup(func() {
		_ = client.DeleteQueue(queue, false, false)
		_ = client.DeleteQueue(rabbitmq.DeadLetterQueue(queue), false, false)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan comment.CommentMessage, 4)
	if err := mq.Consume(ctx, func(_ context.Context, m comment.CommentMessage) error {
		got <- m
		return nil
	}); err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if err := mq.PublishCreate(comment.CommentMessage{ID: 5, AccountID: 1, VideoID: 9, Content: "hi", ReplyTo: 3}); err != nil {
		t.Fatalf("PublishCreate: %v", err)
	}
	select {
	case m := <-got:
		if m.Action != "create" || m.ID != 5 || m.ReplyTo != 3 || m.Content != "hi" {
			t.Fatalf("got %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
