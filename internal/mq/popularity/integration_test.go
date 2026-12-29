//go:build integration

// 需要真实的 RabbitMQ（TEST_RABBITMQ_HOST/USER/PASSWORD），队列名随机。
package mqpopularity_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"feedsystem_video_go/internal/config"
	mqpopularity "feedsystem_video_go/internal/mq/popularity"
	"feedsystem_video_go/internal/mq/rabbitmq"
)

func TestIntegration_PopularityRoundTrip(t *testing.T) {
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
	queue := fmt.Sprintf("zc_test_popularity_%d_%d", os.Getpid(), time.Now().UnixNano())
	mq, err := mqpopularity.NewPopularityMQOnQueue(client, queue)
	if err != nil {
		t.Fatalf("NewPopularityMQOnQueue: %v", err)
	}
	t.Cleanup(func() {
		_ = client.DeleteQueue(queue, false, false)
		_ = client.DeleteQueue(rabbitmq.DeadLetterQueue(queue), false, false)
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan mqpopularity.PopularityMessage, 4)
	if err := mq.Consume(ctx, func(_ context.Context, m mqpopularity.PopularityMessage) error {
		got <- m
		return nil
	}); err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if err := mq.PublishComment(9, 1); err != nil {
		t.Fatalf("PublishComment: %v", err)
	}
	select {
	case m := <-got:
		if m.Action != "comment" || m.Score != 10 || m.VideoID != 9 || m.EventID == "" {
			t.Fatalf("got %+v, want a comment event with a generated event id", m)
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
