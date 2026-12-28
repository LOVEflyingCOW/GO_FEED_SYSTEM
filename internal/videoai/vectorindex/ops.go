package vectorindex

import (
	"context"
)

// BatchIndexer 是 Index 的可选批量写入扩展。
// 保持 Index 接口不变，实现方按需提供；调用方用类型断言探测。
type BatchIndexer interface {
	UpsertBatch(ctx context.Context, vectors map[uint][]float32) error
}

// SegmentIndex 是"一个视频多向量"的可选扩展。
// 用于标题/简介/标签/摘要分别向量化，检索时聚合为视频级结果。
type SegmentIndex interface {
	UpsertSegments(ctx context.Context, videoID uint, vectors [][]float32) error
}

// HealthChecker 是 Index 的可选健康检查扩展。
type HealthChecker interface {
	Health(ctx context.Context) (Health, error)
}

// Replacer 是 Index 的可选全量替换扩展，用于管理端重建索引。
type Replacer interface {
	Replace(ctx context.Context, vectors map[uint][]float32) error
}

// Health 描述索引当前状态：向量条数与维度。
// 维度为 0 表示索引为空；多个维度共存时返回出现次数最多的维度。
type Health struct {
	Count      int `json:"count"`
	Dimensions int `json:"dimensions"`
}

// UpsertBatch 批量写入，单次加锁，避免大批量回填时逐条争抢。
func (l *LocalIndex) UpsertBatch(_ context.Context, vectors map[uint][]float32) error {
	if len(vectors) == 0 {
		return nil
	}
	normalized := make(map[uint][][]float32, len(vectors))
	for id, vector := range vectors {
		if id == 0 {
			continue
		}
		if v := normalize(vector); len(v) > 0 {
			normalized[id] = [][]float32{v}
		}
	}

	l.mu.Lock()
	for id, segments := range normalized {
		l.vectors[id] = segments
	}
	l.mu.Unlock()
	return nil
}

// Replace 用给定集合整体替换索引内容。
// 先构建新 map 再原子替换，检索方不会读到半成品。
func (l *LocalIndex) Replace(_ context.Context, vectors map[uint][]float32) error {
	next := make(map[uint][][]float32, len(vectors))
	for id, vector := range vectors {
		if id == 0 {
			continue
		}
		if v := normalize(vector); len(v) > 0 {
			next[id] = [][]float32{v}
		}
	}

	l.mu.Lock()
	l.vectors = next
	l.mu.Unlock()
	return nil
}

// Health 返回条数与被检索实际使用的维度。
func (l *LocalIndex) Health(_ context.Context) (Health, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	counts := make(map[int]int)
	for _, segments := range l.vectors {
		for _, vector := range segments {
			counts[len(vector)]++
		}
	}
	dim, best := 0, 0
	for d, n := range counts {
		if n > best {
			dim, best = d, n
		}
	}
	return Health{Count: len(l.vectors), Dimensions: dim}, nil
}

// 编译期确保 LocalIndex 实现了所有可选能力。
var (
	_ BatchIndexer  = (*LocalIndex)(nil)
	_ SegmentIndex  = (*LocalIndex)(nil)
	_ HealthChecker = (*LocalIndex)(nil)
	_ Replacer      = (*LocalIndex)(nil)
)
