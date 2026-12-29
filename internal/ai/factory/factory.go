// Package aifactory 负责按配置选择 AI Provider。
// 业务包只依赖 ai.Provider，不感知 Mock 或 Ollama 的存在。
package aifactory

import (
	"fmt"
	"strings"
	"time"

	"feedsystem_video_go/internal/ai"
	aimock "feedsystem_video_go/internal/ai/mock"
	aiollama "feedsystem_video_go/internal/ai/ollama"
)

// Build 返回可用的 Provider；AI 关闭时返回 ai.ErrDisabled。
// 启用时会对支持 Probe 的 Provider（如 ollama）做一次连通性探测，
// 探测失败会把 Provider 降级为 nil 并返回错误，由调用方决定是否跳过 AI 能力继续启动。
func Build(cfg ai.Config) (ai.Provider, error) {
	if !cfg.Enabled {
		return nil, ai.ErrDisabled
	}

	var provider ai.Provider
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "", "mock":
		provider = aimock.New()
	case "ollama", "openai", "deepseek", "claude", "qwen":
		// 这几类都是 OpenAI /v1 兼容格式，同一个 ollama 实现可复用，
		// 只是 Provider 名字和默认模型不同。
		p, perr := aiollama.New(aiollama.Config{
			BaseURL:    cfg.BaseURL,
			APIKey:     cfg.APIKey,
			ChatModel:  cfg.ChatModel,
			EmbedModel: cfg.EmbedModel,
			Timeout:    cfg.Timeout,
		})
		if perr != nil {
			return nil, perr
		}
		provider = p
	default:
		return nil, fmt.Errorf("ai: unsupported provider %q", cfg.Provider)
	}

	// 启动自检：确保 Provider 可达再放行，避免首请求才报错。
	probeTimeout := cfg.Timeout
	if probeTimeout <= 0 {
		probeTimeout = 5 * time.Second
	}
	if probeErr := ai.SelfCheck(provider, probeTimeout); probeErr != nil {
		return nil, probeErr
	}
	return provider, nil
}
