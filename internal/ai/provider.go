package ai

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrDisabled 表示 AI 能力被配置关闭；调用方应把它当作正常分支，而不是故障。
var ErrDisabled = errors.New("ai: disabled")

// StatusError 表示上游模型返回了非 2xx 状态码。
// 调用方可以据此区分「参数错误不必重试」与「限流/5xx 可以重试」。
type StatusError struct {
	Provider   string
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	if e == nil {
		return "ai: status error"
	}
	return fmt.Sprintf("%s: status %d: %s", e.Provider, e.StatusCode, e.Body)
}

// ChatMessage 是一条对话消息。Role 取 system / user / assistant。
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ImageInput 是随消息一起发送的图像，使用 base64 传输。
type ImageInput struct {
	MIMEType string `json:"mime_type"`
	Base64   string `json:"base64"`
}

// ChatRequest 是业务向 Provider 提交的请求。
// Task 与 TaskData 只在本进程内使用，不会发送给模型：
// Task 用于 Mock 分派、日志、缓存 key；TaskData 用于 Mock 构造确定性结果。
type ChatRequest struct {
	Task        string
	TaskData    map[string]any
	Model       string
	Messages    []ChatMessage
	Images      []ImageInput
	Temperature float64
	MaxTokens   int
	RequireJSON bool
}

// ChatResponse 是模型返回结果，同时携带来源信息，便于区分 mock 与真实模型。
type ChatResponse struct {
	Text             string
	Provider         string
	Model            string
	PromptTokens     int
	CompletionTokens int
}

// Provider 是与模型厂商无关的最小能力集合。
// 标签、摘要、重排等业务任务由上层组合这些能力，不扩张本接口。
type Provider interface {
	Name() string
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
	ChatStream(ctx context.Context, req ChatRequest, onDelta func(string) error) error
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Config 是构造 Provider 所需的配置，与 config 包解耦，由启动入口负责映射。
type Config struct {
	Enabled       bool
	Provider      string
	BaseURL       string
	APIKey        string
	ChatModel     string
	VLModel       string
	EmbedModel    string
	Timeout       time.Duration
	StreamTimeout time.Duration
}
