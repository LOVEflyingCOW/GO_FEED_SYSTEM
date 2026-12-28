package dimensionpool

import (
	"context"

	"feedsystem_video_go/internal/dimension"
)

// Admin 暴露维度池的运维能力：查看规模、全量重建、按热度裁剪。
type Admin struct {
	pool      Pool
	rebuilder *Rebuilder
	taxonomy  *dimension.Taxonomy
}

func NewAdmin(pool Pool, rebuilder *Rebuilder, taxonomy *dimension.Taxonomy) *Admin {
	if taxonomy == nil {
		taxonomy = dimension.Default()
	}
	return &Admin{pool: pool, rebuilder: rebuilder, taxonomy: taxonomy}
}

// Stats 统计每个维度当前可召回的视频数；Redis 实现也通过 Top 计数，避免额外维护计数键。
func (a *Admin) Stats(ctx context.Context) (map[string]int, error) {
	result := make(map[string]int)
	if a == nil || a.pool == nil {
		return result, nil
	}
	for _, dim := range a.taxonomy.All() {
		ids, err := a.pool.Top(ctx, dim.Key, 10000)
		if err != nil {
			return nil, err
		}
		result[dim.Key] = len(ids)
	}
	global, err := a.pool.Top(ctx, GlobalDimension, 10000)
	if err != nil {
		return nil, err
	}
	result["global"] = len(global)
	return result, nil
}

// Rebuild 从最近视频与 AI 元数据重建维度池。
func (a *Admin) Rebuild(ctx context.Context, limit int) (int, error) {
	if a == nil || a.rebuilder == nil {
		return 0, nil
	}
	return a.rebuilder.Rebuild(ctx, limit)
}

// Trim 每个维度只保留分数最高的 keep 条，控制池子规模。
func (a *Admin) Trim(ctx context.Context, keep int) error {
	if a == nil || a.pool == nil {
		return nil
	}
	for _, dim := range a.taxonomy.All() {
		if err := a.pool.Trim(ctx, dim.Key, keep); err != nil {
			return err
		}
	}
	return a.pool.Trim(ctx, GlobalDimension, keep)
}
