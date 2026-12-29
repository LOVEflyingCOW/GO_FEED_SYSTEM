package aiollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"feedsystem_video_go/internal/ai"
)

// Config 是 Ollama 的 OpenAI 兼容入口配置。
// 更换为其他兼容 /v1 的服务（如云端网关）时通常只需改 BaseURL、APIKey 与模型名。
type Config struct {
	BaseURL    string
	APIKey     string
	ChatModel  string
	EmbedModel string
	Timeout    time.Duration
}

type Provider struct {
	cfg    Config
	client *http.Client
}

func New(cfg Config) (*Provider, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, errors.New("ollama: base url is required")
	}
	if cfg.ChatModel == "" {
		cfg.ChatModel = "qwen2.5:7b"
	}
	if cfg.EmbedModel == "" {
		cfg.EmbedModel = "nomic-embed-text"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 8 * time.Second
	}
	cfg.BaseURL = base
	return &Provider{cfg: cfg, client: &http.Client{}}, nil
}

func (p *Provider) Name() string { return "ollama" }

// Probe 是启动时的连通性探测：调用 /v1/models 确认服务可达且返回 2xx。
// 不校验模型列表内容——不同部署形态下模型名不同，能拿到响应就够了。
func (p *Provider) Probe(ctx context.Context) error {
	baseCtx, cancel := p.requestContext(ctx)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(baseCtx, http.MethodGet, p.cfg.BaseURL+"/models", nil)
	if err != nil {
		return err
	}
	if p.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("%s: /models request failed: %w", p.Name(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 500 {
		// 4xx（如 404 或 401）——服务在线但路径或鉴权有问题，算通了。
		// 5xx 才算服务故障。
		return &ai.StatusError{Provider: p.Name(), StatusCode: resp.StatusCode, Body: readSnippet(resp.Body)}
	}
	return nil
}

type apiMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

type chatRequest struct {
	Model          string            `json:"model"`
	Messages       []apiMessage      `json:"messages"`
	Temperature    float64           `json:"temperature"`
	MaxTokens      int               `json:"max_tokens,omitempty"`
	Stream         bool              `json:"stream"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (p *Provider) buildMessages(req ai.ChatRequest) []apiMessage {
	messages := make([]apiMessage, 0, len(req.Messages))
	for i, message := range req.Messages {
		withImages := len(req.Images) > 0 && message.Role == "user" && i == lastUserIndex(req.Messages)
		if !withImages {
			messages = append(messages, apiMessage{Role: message.Role, Content: message.Content})
			continue
		}
		parts := []contentPart{{Type: "text", Text: message.Content}}
		for _, image := range req.Images {
			parts = append(parts, contentPart{
				Type:     "image_url",
				ImageURL: &imageURL{URL: fmt.Sprintf("data:%s;base64,%s", image.MIMEType, image.Base64)},
			})
		}
		messages = append(messages, apiMessage{Role: message.Role, Content: parts})
	}
	return messages
}

func lastUserIndex(messages []ai.ChatMessage) int {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return i
		}
	}
	return -1
}

func (p *Provider) Chat(ctx context.Context, req ai.ChatRequest) (ai.ChatResponse, error) {
	model := req.Model
	if model == "" {
		model = p.cfg.ChatModel
	}
	body := chatRequest{
		Model:       model,
		Messages:    p.buildMessages(req),
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
		Stream:      false,
	}
	if req.RequireJSON {
		body.ResponseFormat = map[string]string{"type": "json_object"}
	}

	ctx, cancel := p.requestContext(ctx)
	defer cancel()

	var response chatResponse
	if err := p.postJSON(ctx, "/chat/completions", body, &response); err != nil {
		return ai.ChatResponse{}, err
	}
	if len(response.Choices) == 0 {
		return ai.ChatResponse{}, errors.New("ollama: empty choices")
	}
	return ai.ChatResponse{
		Text:             response.Choices[0].Message.Content,
		Provider:         p.Name(),
		Model:            model,
		PromptTokens:     response.Usage.PromptTokens,
		CompletionTokens: response.Usage.CompletionTokens,
	}, nil
}

func (p *Provider) ChatStream(ctx context.Context, req ai.ChatRequest, onDelta func(string) error) error {
	model := req.Model
	if model == "" {
		model = p.cfg.ChatModel
	}
	body := chatRequest{
		Model:       model,
		Messages:    p.buildMessages(req),
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
		Stream:      true,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ai.StatusError{Provider: p.Name(), StatusCode: resp.StatusCode, Body: readSnippet(resp.Body)}
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return nil
		}
		var chunk chatResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			continue
		}
		if err := onDelta(delta); err != nil {
			return err
		}
	}
	return scanner.Err()
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

func (p *Provider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}

	ctx, cancel := p.requestContext(ctx)
	defer cancel()

	var response embedResponse
	body := embedRequest{Model: p.cfg.EmbedModel, Input: texts}
	if err := p.postJSON(ctx, "/embeddings", body, &response); err != nil {
		return nil, err
	}
	if len(response.Data) != len(texts) {
		return nil, fmt.Errorf("ollama: expected %d embeddings, got %d", len(texts), len(response.Data))
	}

	vectors := make([][]float32, len(texts))
	for _, item := range response.Data {
		if item.Index < 0 || item.Index >= len(vectors) {
			return nil, errors.New("ollama: embedding index out of range")
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors, nil
}

// requestContext 只在调用方没有设置 deadline 时套用默认超时。
// 上层可靠性包装会按任务传入更长的超时（例如视觉分析），不能在这里被默认值截断。
func (p *Provider) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, p.cfg.Timeout)
}

func (p *Provider) postJSON(ctx context.Context, path string, in any, out any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ai.StatusError{Provider: p.Name(), StatusCode: resp.StatusCode, Body: readSnippet(resp.Body)}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

// readSnippet 只读取有限长度的错误片段，避免把上游大响应带进日志。
func readSnippet(body io.Reader) string {
	data, _ := io.ReadAll(io.LimitReader(body, 512))
	return strings.TrimSpace(string(data))
}
