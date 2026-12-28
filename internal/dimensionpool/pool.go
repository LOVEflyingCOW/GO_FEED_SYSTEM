package dimensionpool

import (
	"context"
	"math"
	"sort"
	"sync"
)

// GlobalDimension 是所有维度共享的全局池，用于新用户冷启动与候选补齐。
const GlobalDimension = "__global__"

// Entry 是一条维度池写入记录：视频在某个维度下的排序分。
type Entry struct {
	Dimension string
	VideoID   uint
	Score     float64
}

// Pool 是维度内容池的最小能力集合。
// 每个维度是一个按 score 倒序的有序集合；视频分析完成后增量写入，
// 召回时按用户维度权重从对应池子取候选。
type Pool interface {
	Add(ctx context.Context, dimension string, videoID uint, score float64) error
	AddBatch(ctx context.Context, entries []Entry) error
	Top(ctx context.Context, dimension string, limit int) ([]uint, error)
	Remove(ctx context.Context, dimension string, videoID uint) error
	Trim(ctx context.Context, dimension string, keep int) error
	Dimensions(ctx context.Context) ([]string, error)
}

// MemoryPool 是进程内实现，用于单测与无 Redis 场景。
type MemoryPool struct {
	mu   sync.RWMutex
	dims map[string]map[uint]float64
}

// NewMemoryPool 创建空的内存维度池。
func NewMemoryPool() *MemoryPool {
	return &MemoryPool{dims: make(map[string]map[uint]float64)}
}

var _ Pool = (*MemoryPool)(nil)

func (p *MemoryPool) Add(_ context.Context, dimension string, videoID uint, score float64) error {
	return p.AddBatch(context.Background(), []Entry{{Dimension: dimension, VideoID: videoID, Score: score}})
}

func (p *MemoryPool) AddBatch(_ context.Context, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	globalScores := make(map[uint]float64, len(entries))
	for _, entry := range entries {
		if entry.Dimension == "" || entry.VideoID == 0 {
			continue
		}
		score := normalizeScore(entry.Score)
		p.setLocked(entry.Dimension, entry.VideoID, score)
		// 同一视频可能命中多个维度，全局池只保留最高分。
		if previous, ok := globalScores[entry.VideoID]; !ok || score > previous {
			globalScores[entry.VideoID] = score
		}
	}
	for videoID, score := range globalScores {
		p.setLocked(GlobalDimension, videoID, score)
	}
	return nil
}

// setLocked 写入单个成员；调用方必须持有写锁。
func (p *MemoryPool) setLocked(dimension string, videoID uint, score float64) {
	if dimension == "" || videoID == 0 {
		return
	}
	items, ok := p.dims[dimension]
	if !ok {
		items = make(map[uint]float64)
		p.dims[dimension] = items
	}
	// 同一视频重复写入时保留更高分，避免旧任务覆盖新分数。
	if previous, exists := items[videoID]; !exists || score > previous {
		items[videoID] = score
	}
}

func (p *MemoryPool) Top(_ context.Context, dimension string, limit int) ([]uint, error) {
	if limit <= 0 {
		return nil, nil
	}
	p.mu.RLock()
	items, ok := p.dims[dimension]
	if !ok || len(items) == 0 {
		p.mu.RUnlock()
		return nil, nil
	}
	type scored struct {
		id    uint
		score float64
	}
	list := make([]scored, 0, len(items))
	for id, score := range items {
		list = append(list, scored{id: id, score: score})
	}
	p.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].score == list[j].score {
			return list[i].id < list[j].id
		}
		return list[i].score > list[j].score
	})
	if limit > len(list) {
		limit = len(list)
	}
	ids := make([]uint, 0, limit)
	for i := 0; i < limit; i++ {
		ids = append(ids, list[i].id)
	}
	return ids, nil
}

func (p *MemoryPool) Remove(_ context.Context, dimension string, videoID uint) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if items, ok := p.dims[dimension]; ok {
		delete(items, videoID)
	}
	return nil
}

func (p *MemoryPool) Trim(_ context.Context, dimension string, keep int) error {
	if keep < 0 {
		keep = 0
	}
	ids, err := p.Top(context.Background(), dimension, keep)
	if err != nil {
		return err
	}
	kept := make(map[uint]bool, len(ids))
	for _, id := range ids {
		kept[id] = true
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	items, ok := p.dims[dimension]
	if !ok {
		return nil
	}
	for id := range items {
		if !kept[id] {
			delete(items, id)
		}
	}
	return nil
}

func (p *MemoryPool) Dimensions(_ context.Context) ([]string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	result := make([]string, 0, len(p.dims))
	for dimension := range p.dims {
		if dimension == GlobalDimension {
			continue
		}
		result = append(result, dimension)
	}
	sort.Strings(result)
	return result, nil
}

func normalizeScore(score float64) float64 {
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return 0
	}
	if score < 0 {
		return 0
	}
	return score
}
