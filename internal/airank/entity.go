package airank

import "context"

const (
	// 候选太少时重排没有收益，直接返回基线顺序。
	MinCandidates = 2
	// DefaultMaxCandidates 是默认重排窗口；20 条足够覆盖首页首屏且控制 prompt 长度。
	DefaultMaxCandidates = 20
	// MaxCandidates 是可配置重排窗口的硬上限，避免 prompt 过长与延迟失控。
	MaxCandidates = 100
)

// RankCandidate 是重排阶段需要的最小视频信息，不依赖 feed 的内部结构。
type RankCandidate struct {
	ID           uint   `json:"id"`
	Title        string `json:"title"`
	Tags         string `json:"tags"`
	HotScore     int64  `json:"hot_score"`
	QualityScore *int   `json:"quality_score,omitempty"`
	AuthorID     uint   `json:"author_id,omitempty"`
}

// RankContext 描述一次重排请求；Profile 为空时由 Reranker 自行读取。
type RankContext struct {
	AccountID    uint
	Profile      string
	Scene        string
	CandidateIDs []uint
}

// Reranker 是可替换的重排阶段：成功返回完整排列，失败必须回退基线。
type Reranker interface {
	Rerank(ctx context.Context, rankCtx RankContext, candidates []RankCandidate) ([]uint, error)
}
