package aimock

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"time"

	"feedsystem_video_go/internal/ai"
)

// Provider 是确定性的模型替身：相同输入必然得到相同输出。
// 它只用于验证接口契约、异步编排、缓存与降级，不代表任何真实模型效果。
type Provider struct {
	// Delay 用于演示流式打字效果；测试与 CI 应保持 0。
	Delay time.Duration
}

func New() *Provider { return &Provider{} }

func (p *Provider) Name() string { return "mock" }

func (p *Provider) Chat(ctx context.Context, req ai.ChatRequest) (ai.ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return ai.ChatResponse{}, err
	}

	payload := p.payload(req)
	body, err := json.Marshal(payload)
	if err != nil {
		return ai.ChatResponse{}, err
	}
	return ai.ChatResponse{
		Text:     string(body),
		Provider: p.Name(),
		Model:    "mock-v1",
	}, nil
}

func (p *Provider) payload(req ai.ChatRequest) any {
	switch req.Task {
	case "content.analyze":
		return map[string]any{
			"tags":           []string{"生活", "记录", "待人工复核"},
			"summary":        "Mock 摘要：用于验证内容理解链路，并非真实视频理解。",
			"quality_score":  80,
			"quality_reason": "mock-fixed-score",
		}
	case "video.summary":
		return map[string]any{"summary": "Mock 视频摘要"}
	case "feed.rerank":
		// 原样返回本地元数据中的候选 ID，使“完整排列”校验可以被测试覆盖。
		ids, _ := req.TaskData["candidate_ids"].([]uint)
		if ids == nil {
			ids = []uint{}
		}
		return map[string]any{"ordered_ids": ids}
	default:
		return map[string]any{"text": "Mock AI 响应"}
	}
}

func (p *Provider) ChatStream(ctx context.Context, req ai.ChatRequest, onDelta func(string) error) error {
	chunks := []string{"Mock ", "流式 ", "响应"}
	for _, chunk := range chunks {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if err := onDelta(chunk); err != nil {
			return err
		}
		if p.Delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(p.Delay):
			}
		}
	}
	return nil
}

// Embed 返回按文本哈希生成的归一化向量。
// 它能验证向量维度、稳定性和余弦检索链路，但没有任何语义能力。
func (p *Provider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	result := make([][]float32, 0, len(texts))
	for _, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		seed := sha256.Sum256([]byte(text))
		vector := make([]float32, 64)
		var norm float64
		for i := range vector {
			b := seed[i%len(seed)] + byte(i/len(seed))
			value := float64(b)/255.0 - 0.5
			vector[i] = float32(value)
			norm += value * value
		}
		norm = math.Sqrt(norm)
		if norm == 0 {
			norm = 1
		}
		for i := range vector {
			vector[i] = float32(float64(vector[i]) / norm)
		}
		result = append(result, vector)
	}
	return result, nil
}
