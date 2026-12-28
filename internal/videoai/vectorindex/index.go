package vectorindex

import (
	"context"
	"math"
	"sort"
	"sync"
)

// Match 是一次向量检索的命中项，Score 为余弦相似度。
type Match struct {
	VideoID uint
	Score   float64
}

// Index 是向量索引的最小抽象。
// 本地实现用于单机与测试，未来替换为向量数据库时无需改动调用方。
type Index interface {
	Upsert(ctx context.Context, videoID uint, vector []float32) error
	Delete(ctx context.Context, videoID uint) error
	Search(ctx context.Context, vector []float32, limit int) ([]Match, error)
	Len() int
}

// LocalIndex 是进程内向量索引：写入时做 L2 归一化，检索时用点积等价余弦相似度。
// 每个视频支持多个向量（标题/简介/标签/摘要），检索时取该视频所有向量的最高分。
// 万级以内的数据量足够用，且没有外部依赖，作为默认实现。
type LocalIndex struct {
	mu      sync.RWMutex
	vectors map[uint][][]float32
}

func NewLocal() *LocalIndex {
	return &LocalIndex{vectors: make(map[uint][][]float32)}
}

func (l *LocalIndex) Upsert(_ context.Context, videoID uint, vector []float32) error {
	normalized := normalize(vector)
	if videoID == 0 || len(normalized) == 0 {
		return nil
	}
	l.mu.Lock()
	l.vectors[videoID] = [][]float32{normalized}
	l.mu.Unlock()
	return nil
}

// UpsertSegments 为同一视频写入多条向量；空向量会被丢弃，全部为空时等同于删除。
func (l *LocalIndex) UpsertSegments(_ context.Context, videoID uint, vectors [][]float32) error {
	if videoID == 0 {
		return nil
	}
	normalized := make([][]float32, 0, len(vectors))
	for _, vector := range vectors {
		if v := normalize(vector); len(v) > 0 {
			normalized = append(normalized, v)
		}
	}

	l.mu.Lock()
	if len(normalized) == 0 {
		delete(l.vectors, videoID)
	} else {
		l.vectors[videoID] = normalized
	}
	l.mu.Unlock()
	return nil
}

func (l *LocalIndex) Delete(_ context.Context, videoID uint) error {
	l.mu.Lock()
	delete(l.vectors, videoID)
	l.mu.Unlock()
	return nil
}

func (l *LocalIndex) Search(_ context.Context, vector []float32, limit int) ([]Match, error) {
	query := normalize(vector)
	if len(query) == 0 || limit <= 0 {
		return []Match{}, nil
	}

	l.mu.RLock()
	matches := make([]Match, 0, len(l.vectors))
	for id, segments := range l.vectors {
		best := 0.0
		for _, stored := range segments {
			// 维度不一致说明换过 embedding 模型，旧向量不能参与比较
			if len(stored) != len(query) {
				continue
			}
			if score := dot(query, stored); score > best {
				best = score
			}
		}
		// 同一视频多条向量命中只保留最高分，天然去重
		if best <= 0 {
			continue
		}
		matches = append(matches, Match{VideoID: id, Score: best})
	}
	l.mu.RUnlock()

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score == matches[j].Score {
			return matches[i].VideoID < matches[j].VideoID
		}
		return matches[i].Score > matches[j].Score
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

func (l *LocalIndex) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.vectors)
}

func normalize(vector []float32) []float32 {
	var sum float64
	for _, v := range vector {
		sum += float64(v) * float64(v)
	}
	if sum == 0 {
		return nil
	}
	norm := math.Sqrt(sum)
	out := make([]float32, len(vector))
	for i, v := range vector {
		out[i] = float32(float64(v) / norm)
	}
	return out
}

func dot(a, b []float32) float64 {
	var sum float64
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

// Fuse 用 RRF（Reciprocal Rank Fusion）融合两路召回结果。
// score = Σ 1/(k+rank)，rank 从 1 开始；k 越小越偏向头部结果，k<=0 时取常用值 60。
// 同一个视频在两路都出现时会累加分数；输出按融合分降序，同分时按 ID 升序保证稳定。
func Fuse(keywordIDs, vectorIDs []uint, k int) []uint {
	return FuseWeighted(keywordIDs, vectorIDs, k, 1, 1)
}

// FuseWeighted 是 Fuse 的加权版本：两路分数分别乘以权重后再相加。
// 权重 <=0 时按 0 处理；两路权重都为 0 时退化为等权，避免全部结果为 0 分。
func FuseWeighted(keywordIDs, vectorIDs []uint, k int, keywordWeight, vectorWeight float64) []uint {
	if k <= 0 {
		k = 60
	}
	if keywordWeight < 0 {
		keywordWeight = 0
	}
	if vectorWeight < 0 {
		vectorWeight = 0
	}
	if keywordWeight == 0 && vectorWeight == 0 {
		keywordWeight, vectorWeight = 1, 1
	}

	scores := make(map[uint]float64, len(keywordIDs)+len(vectorIDs))
	for rank, id := range keywordIDs {
		if id == 0 {
			continue
		}
		scores[id] += keywordWeight / float64(k+rank+1)
	}
	for rank, id := range vectorIDs {
		if id == 0 {
			continue
		}
		scores[id] += vectorWeight / float64(k+rank+1)
	}

	ids := make([]uint, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if scores[ids[i]] == scores[ids[j]] {
			return ids[i] < ids[j]
		}
		return scores[ids[i]] > scores[ids[j]]
	})
	return ids
}
