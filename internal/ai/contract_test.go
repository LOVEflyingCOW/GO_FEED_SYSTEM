package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"testing"

	"feedsystem_video_go/internal/ai"
	aifactory "feedsystem_video_go/internal/ai/factory"
	aimock "feedsystem_video_go/internal/ai/mock"
	aiollama "feedsystem_video_go/internal/ai/ollama"
)

// runProviderContract 是所有实现的公共契约：Mock 与真实模型都必须满足。
func runProviderContract(t *testing.T, provider ai.Provider) {
	t.Helper()

	t.Run("name is not empty", func(t *testing.T) {
		if provider.Name() == "" {
			t.Fatal("provider name should not be empty")
		}
	})

	t.Run("chat returns text", func(t *testing.T) {
		resp, err := provider.Chat(context.Background(), ai.ChatRequest{
			Task:        "content.analyze",
			Messages:    []ai.ChatMessage{{Role: "user", Content: "测试内容"}},
			RequireJSON: true,
		})
		if err != nil {
			t.Fatalf("chat failed: %v", err)
		}
		if resp.Text == "" {
			t.Fatal("chat returned empty text")
		}
		if resp.Provider != provider.Name() {
			t.Fatalf("provider name mismatch: %s vs %s", resp.Provider, provider.Name())
		}
		if resp.Model == "" {
			t.Fatal("response should carry model name")
		}
	})

	t.Run("embed returns consistent dimensions", func(t *testing.T) {
		vectors, err := provider.Embed(context.Background(), []string{"海边露营", "城市夜景"})
		if err != nil {
			t.Fatalf("embed failed: %v", err)
		}
		if len(vectors) != 2 {
			t.Fatalf("expected 2 vectors, got %d", len(vectors))
		}
		if len(vectors[0]) == 0 || len(vectors[0]) != len(vectors[1]) {
			t.Fatalf("inconsistent dimensions: %d and %d", len(vectors[0]), len(vectors[1]))
		}
	})

	t.Run("empty embed input returns empty", func(t *testing.T) {
		vectors, err := provider.Embed(context.Background(), nil)
		if err != nil {
			t.Fatalf("embed nil failed: %v", err)
		}
		if len(vectors) != 0 {
			t.Fatalf("expected empty result, got %d", len(vectors))
		}
	})

	t.Run("canceled context is respected", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := provider.Chat(ctx, ai.ChatRequest{Task: "video.summary"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("stream emits at least one delta", func(t *testing.T) {
		var builder []string
		err := provider.ChatStream(context.Background(), ai.ChatRequest{
			Task:     "video.summary",
			Messages: []ai.ChatMessage{{Role: "user", Content: "总结"}},
		}, func(delta string) error {
			builder = append(builder, delta)
			return nil
		})
		if err != nil {
			t.Fatalf("stream failed: %v", err)
		}
		if len(builder) == 0 {
			t.Fatal("stream produced no delta")
		}
	})
}

func TestMockProvider_Contract(t *testing.T) {
	runProviderContract(t, aimock.New())
}

func TestMockProvider_Deterministic(t *testing.T) {
	provider := aimock.New()
	req := ai.ChatRequest{Task: "content.analyze", Messages: []ai.ChatMessage{{Role: "user", Content: "同一个输入"}}}

	first, err := provider.Chat(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := provider.Chat(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Text != second.Text {
		t.Fatalf("mock should be deterministic:\n%s\n%s", first.Text, second.Text)
	}

	var payload struct {
		Tags         []string `json:"tags"`
		Summary      string   `json:"summary"`
		QualityScore int      `json:"quality_score"`
	}
	if err := json.Unmarshal([]byte(first.Text), &payload); err != nil {
		t.Fatalf("mock output should be valid JSON: %v", err)
	}
	if payload.QualityScore < 0 || payload.QualityScore > 100 {
		t.Fatalf("quality score out of range: %d", payload.QualityScore)
	}
	if payload.Summary == "" || len(payload.Tags) == 0 {
		t.Fatal("mock analyze output should contain summary and tags")
	}
}

func TestMockProvider_EmbedNormalizedAndStable(t *testing.T) {
	provider := aimock.New()
	vectors, err := provider.Embed(context.Background(), []string{"海边露营", "海边露营"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(vectors[0], vectors[1]) {
		t.Fatal("same text should produce identical vectors")
	}

	var norm float64
	for _, value := range vectors[0] {
		norm += float64(value) * float64(value)
	}
	if math.Abs(math.Sqrt(norm)-1) > 1e-5 {
		t.Fatalf("vector should be normalized, got norm %f", math.Sqrt(norm))
	}
}

func TestMockProvider_RerankEchoesCandidates(t *testing.T) {
	provider := aimock.New()
	ids := []uint{7, 3, 9}
	resp, err := provider.Chat(context.Background(), ai.ChatRequest{
		Task:     "feed.rerank",
		TaskData: map[string]any{"candidate_ids": ids},
	})
	if err != nil {
		t.Fatal(err)
	}

	var payload struct {
		OrderedIDs []uint `json:"ordered_ids"`
	}
	if err := json.Unmarshal([]byte(resp.Text), &payload); err != nil {
		t.Fatalf("rerank output should be valid JSON: %v", err)
	}
	if !reflect.DeepEqual(payload.OrderedIDs, ids) {
		t.Fatalf("mock rerank should echo candidates: %v vs %v", payload.OrderedIDs, ids)
	}
}

func TestFactory(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		provider, err := aifactory.Build(ai.Config{Enabled: false})
		if !errors.Is(err, ai.ErrDisabled) {
			t.Fatalf("expected ErrDisabled, got %v", err)
		}
		if provider != nil {
			t.Fatal("disabled build should return nil provider")
		}
	})

	t.Run("mock default", func(t *testing.T) {
		provider, err := aifactory.Build(ai.Config{Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		if provider.Name() != "mock" {
			t.Fatalf("expected mock provider, got %s", provider.Name())
		}
	})

	t.Run("unsupported provider", func(t *testing.T) {
		if _, err := aifactory.Build(ai.Config{Enabled: true, Provider: "unknown"}); err == nil {
			t.Fatal("expected error for unsupported provider")
		}
	})
}

// TestOllamaProvider_Contract 需要本机 Ollama。
// 未设置 AI_TEST_OLLAMA_URL 时跳过，保证无模型环境也能跑完整测试。
func TestOllamaProvider_Contract(t *testing.T) {
	baseURL := os.Getenv("AI_TEST_OLLAMA_URL")
	if baseURL == "" {
		t.Skip("set AI_TEST_OLLAMA_URL (e.g. http://127.0.0.1:11434/v1) to run")
	}
	provider, err := aiollama.New(aiollama.Config{
		BaseURL:    baseURL,
		ChatModel:  os.Getenv("AI_TEST_CHAT_MODEL"),
		EmbedModel: os.Getenv("AI_TEST_EMBED_MODEL"),
	})
	if err != nil {
		t.Fatalf("failed to create provider: %v", err)
	}
	runProviderContract(t, provider)
}
