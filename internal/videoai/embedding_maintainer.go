package videoai

import (
	"context"
	"encoding/json"
	"strings"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/videoai/vectorindex"
)

// embeddingRepo 是重建流程需要的存储能力，便于测试替换。
type embeddingRepo interface {
	EmbeddingStats(ctx context.Context, model string) (EmbeddingStats, error)
	FindStaleEmbeddings(ctx context.Context, model string, limit int) ([]*VideoAIMeta, error)
	UpdateEmbedding(ctx context.Context, videoID uint, embedding string, model string, dim int) error
	LoadEmbeddingsForModel(ctx context.Context, model string) (map[uint][]float32, error)
}

// ReembedResult 是一次重建任务的执行结果。
type ReembedResult struct {
	Scanned int    `json:"scanned"`
	Updated int    `json:"updated"`
	Failed  int    `json:"failed"`
	Model   string `json:"model"`
}

// EmbeddingMaintainer 负责 embedding 版本切换后的后台重建与索引刷新。
// 只处理已落库的摘要与标签，不再调用视觉模型，成本低、可分批执行。
type EmbeddingMaintainer struct {
	provider ai.Provider
	repo     embeddingRepo
	index    vectorindex.Index
	model    string
}

// NewEmbeddingMaintainer 创建维护器。
func NewEmbeddingMaintainer(provider ai.Provider, repo embeddingRepo, index vectorindex.Index, model string) *EmbeddingMaintainer {
	return &EmbeddingMaintainer{provider: provider, repo: repo, index: index, model: model}
}

// Stats 返回当前模型的向量覆盖情况。
func (m *EmbeddingMaintainer) Stats(ctx context.Context) (EmbeddingStats, error) {
	return m.repo.EmbeddingStats(ctx, m.model)
}

// Health 返回索引状态；未实现健康检查的索引只返回条数。
func (m *EmbeddingMaintainer) Health(ctx context.Context) (vectorindex.Health, error) {
	if hc, ok := m.index.(vectorindex.HealthChecker); ok {
		return hc.Health(ctx)
	}
	return vectorindex.Health{Count: m.index.Len()}, nil
}

// Reload 从数据库重新加载当前模型的所有向量并整体替换索引。
// 用于多实例部署下手工触发索引刷新，不需要重启服务。
func (m *EmbeddingMaintainer) Reload(ctx context.Context) (int, error) {
	vectors, err := m.repo.LoadEmbeddingsForModel(ctx, m.model)
	if err != nil {
		return 0, err
	}
	if replacer, ok := m.index.(vectorindex.Replacer); ok {
		if err := replacer.Replace(ctx, vectors); err != nil {
			return 0, err
		}
	} else {
		for id, vector := range vectors {
			if err := m.index.Upsert(ctx, id, vector); err != nil {
				return 0, err
			}
		}
	}
	return len(vectors), nil
}

// Rebuild 把一批旧模型向量重新生成为当前模型向量。
// limit<=0 时默认 100 条；重复调用直到 Stale=0 即完成全量回填。
func (m *EmbeddingMaintainer) Rebuild(ctx context.Context, limit int) (ReembedResult, error) {
	result := ReembedResult{Model: m.model}
	if m.provider == nil {
		return result, nil
	}
	if limit <= 0 {
		limit = 100
	}

	stale, err := m.repo.FindStaleEmbeddings(ctx, m.model, limit)
	if err != nil {
		return result, err
	}
	result.Scanned = len(stale)
	if len(stale) == 0 {
		return result, nil
	}

	for _, meta := range stale {
		texts := embeddingTexts(meta)
		if len(texts) == 0 {
			result.Failed++
			continue
		}
		vectors, err := m.provider.Embed(ctx, texts)
		if err != nil {
			logger.Printf("[VideoAI] re-embed video %d failed: %v", meta.VideoID, err)
			result.Failed++
			continue
		}
		if len(vectors) != len(texts) || len(vectors[0]) == 0 {
			logger.Printf("[VideoAI] re-embed video %d size mismatch: got %d want %d", meta.VideoID, len(vectors), len(texts))
			result.Failed++
			continue
		}

		encoded, err := json.Marshal(vectors[0])
		if err != nil {
			result.Failed++
			continue
		}
		if err := m.repo.UpdateEmbedding(ctx, meta.VideoID, string(encoded), m.model, len(vectors[0])); err != nil {
			logger.Printf("[VideoAI] update embedding for video %d failed: %v", meta.VideoID, err)
			result.Failed++
			continue
		}
		// 索引是派生数据：写失败只影响本次召回，向量已落库，下次 Reload 可补
		if segmented, ok := m.index.(vectorindex.SegmentIndex); ok {
			if err := segmented.UpsertSegments(ctx, meta.VideoID, vectors); err != nil {
				logger.Printf("[VideoAI] index rebuilt segments for video %d failed: %v", meta.VideoID, err)
			}
		} else if err := m.index.Upsert(ctx, meta.VideoID, vectors[0]); err != nil {
			logger.Printf("[VideoAI] index rebuilt vector for video %d failed: %v", meta.VideoID, err)
		}
		result.Updated++
	}
	return result, nil
}

// embeddingTexts 生成摘要与标签两段向量文本，与多向量索引保持一致。
func embeddingTexts(meta *VideoAIMeta) []string {
	var tags []string
	if err := json.Unmarshal([]byte(meta.Tags), &tags); err != nil {
		tags = nil
	}
	joined := strings.Join(tags, " ")
	if joined == "" {
		joined = strings.TrimSpace(meta.Tags)
	}

	texts := make([]string, 0, 2)
	seen := make(map[string]bool, 2)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		if runes := []rune(s); len(runes) > maxEmbeddingTextRunes {
			s = string(runes[:maxEmbeddingTextRunes])
		}
		seen[s] = true
		texts = append(texts, s)
	}
	add(joined)
	add(meta.Summary)
	return texts
}
