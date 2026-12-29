//go:build integration

package ai_test

import (
	"os"
	"testing"

	aiollama "feedsystem_video_go/internal/ai/ollama"
)

// TestOllamaProvider_Contract 需要本机 Ollama，属于集成测试：
// 只有带 -tags=integration 才会编译进来，默认的 go test ./... 不会出现跳过的用例。
// 运行：AI_TEST_OLLAMA_URL=http://127.0.0.1:11434/v1 go test -tags=integration ./internal/ai/
func TestOllamaProvider_Contract(t *testing.T) {
	baseURL := os.Getenv("AI_TEST_OLLAMA_URL")
	if baseURL == "" {
		t.Fatal("AI_TEST_OLLAMA_URL is required (e.g. http://127.0.0.1:11434/v1)")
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
