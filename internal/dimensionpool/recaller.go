package dimensionpool

import (
	"context"
	"math"
	"sort"

	"feedsystem_video_go/internal/dimension"
	"feedsystem_video_go/internal/pkg/logger"
)

// WeightProvider 提供用户的维度偏好权重；由 aiprofile.Service 实现。
type WeightProvider interface {
	DimensionWeights(ctx context.Context, accountID uint) (map[string]float64, error)
}

// Recaller 按用户维度权重从各维度池取候选，再做轮转交错，避免单一维度刷屏。
type Recaller struct {
	pool      Pool
	weights   WeightProvider
	taxonomy  *dimension.Taxonomy
	minWeight float64
}

func NewRecaller(pool Pool, weights WeightProvider, taxonomy *dimension.Taxonomy) *Recaller {
	if taxonomy == nil {
		taxonomy = dimension.Default()
	}
	return &Recaller{pool: pool, weights: weights, taxonomy: taxonomy, minWeight: 0.02}
}

// Recall 返回按维度偏好加权采样后的视频 ID；没有画像或池子为空时返回空列表。
func (r *Recaller) Recall(ctx context.Context, accountID uint, limit int) ([]uint, error) {
	if r == nil || r.pool == nil || r.weights == nil || limit <= 0 {
		return nil, nil
	}

	weights, err := r.weights.DimensionWeights(ctx, accountID)
	if err != nil {
		return nil, err
	}
	normalized := r.taxonomy.Normalize(weights)
	if len(normalized) == 0 {
		return nil, nil
	}

	order := make([]string, 0, len(normalized))
	for key, weight := range normalized {
		if weight < r.minWeight {
			continue
		}
		order = append(order, key)
	}
	if len(order) == 0 {
		return nil, nil
	}
	sort.Slice(order, func(i, j int) bool {
		if normalized[order[i]] == normalized[order[j]] {
			return order[i] < order[j]
		}
		return normalized[order[i]] > normalized[order[j]]
	})

	buckets := make(map[string][]uint, len(order))
	for _, key := range order {
		quota := int(math.Round(normalized[key] * float64(limit)))
		if quota < 1 {
			quota = 1
		}
		ids, err := r.pool.Top(ctx, key, quota)
		if err != nil {
			// 单个维度不可用不应拖垮整个召回，跳过该维度继续。
			logger.Warn("DimensionPool", "load dimension %s failed: %v", key, err)
			continue
		}
		buckets[key] = ids
	}

	out := make([]uint, 0, limit)
	seen := make(map[uint]bool, limit)
	for len(out) < limit {
		progressed := false
		for _, key := range order {
			ids := buckets[key]
			if len(ids) == 0 {
				continue
			}
			progressed = true
			id := ids[0]
			buckets[key] = ids[1:]
			if id == 0 || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
			if len(out) >= limit {
				break
			}
		}
		if !progressed {
			break
		}
	}

	// 维度池候选不足时用全局池补齐，保证召回数量稳定。
	if len(out) < limit {
		if ids, err := r.pool.Top(ctx, GlobalDimension, limit); err == nil {
			for _, id := range ids {
				if id == 0 || seen[id] {
					continue
				}
				seen[id] = true
				out = append(out, id)
				if len(out) >= limit {
					break
				}
			}
		}
	}
	return out, nil
}
