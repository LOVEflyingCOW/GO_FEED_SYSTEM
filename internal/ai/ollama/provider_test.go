package aiollama

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"feedsystem_video_go/internal/ai"
)

func newTestProvider(t *testing.T, handler http.HandlerFunc) (*Provider, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	provider, err := New(Config{
		BaseURL:    server.URL,
		APIKey:     "test-key",
		ChatModel:  "test-chat",
		EmbedModel: "test-embed",
		Timeout:    2 * time.Second,
	})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	return provider, server
}

func TestChatContract(t *testing.T) {
	provider, _ := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	})

	response, err := provider.Chat(context.Background(), ai.ChatRequest{
		Task: "chat.rewrite",
		Messages: []ai.ChatMessage{
			{Role: "user", Content: "hi"},
		},
	})
	if err != nil {
		t.Fatalf("chat failed: %v", err)
	}
	if response.Text != "你好" || response.Provider != "ollama" || response.Model != "test-chat" {
		t.Fatalf("unexpected response: %+v", response)
	}
	if response.PromptTokens != 3 || response.CompletionTokens != 2 {
		t.Fatalf("unexpected usage: %+v", response)
	}
}

func TestChatDoesNotShortenParentDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(30 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()

	provider, err := New(Config{BaseURL: server.URL, ChatModel: "test-chat", Timeout: 10 * time.Millisecond})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	// 上层按任务给了更长超时时，底层默认 10ms 不能把它截断。
	if _, err := provider.Chat(ctx, ai.ChatRequest{}); err != nil {
		t.Fatalf("parent deadline should win: %v", err)
	}
}

func TestChatStatusErrorIsTyped(t *testing.T) {
	provider, _ := newTestProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, "rate limited")
	})

	_, err := provider.Chat(context.Background(), ai.ChatRequest{})
	var status *ai.StatusError
	if !errors.As(err, &status) {
		t.Fatalf("expected StatusError, got %T: %v", err, err)
	}
	if status.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", status.StatusCode)
	}
}

func TestEmbedContractKeepsRequestOrder(t *testing.T) {
	provider, _ := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		// 故意乱序返回，Provider 需要按 index 还原成输入顺序。
		fmt.Fprint(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
	})

	vectors, err := provider.Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatalf("embed failed: %v", err)
	}
	if len(vectors) != 2 || vectors[0][0] != 1 || vectors[1][1] != 1 {
		t.Fatalf("unexpected vectors: %v", vectors)
	}
}

func TestEmbedRejectsCountMismatch(t *testing.T) {
	provider, _ := newTestProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"index":0,"embedding":[1,0]}]}`)
	})

	if _, err := provider.Embed(context.Background(), []string{"a", "b"}); err == nil {
		t.Fatal("expected count mismatch error")
	}
}

func TestChatStreamContract(t *testing.T) {
	provider, _ := newTestProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})

	var deltas []string
	if err := provider.ChatStream(context.Background(), ai.ChatRequest{}, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}); err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(deltas) != 2 || deltas[0] != "你" || deltas[1] != "好" {
		t.Fatalf("unexpected deltas: %v", deltas)
	}
}
