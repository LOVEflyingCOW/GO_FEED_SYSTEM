package dimensionpool

import (
	"context"
	"strconv"

	goredis "github.com/redis/go-redis/v9"
)

// ZSetStore 是 Redis ZSET 所需的最小能力集合，便于用内存假实现做单测。
type ZSetStore interface {
	Key(format string, args ...interface{}) string
	ZAdd(ctx context.Context, key string, members ...interface{}) error
	ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error)
	ZRem(ctx context.Context, key string, members ...interface{}) error
}

// RedisPool 用 Redis ZSET 存放维度池，支持多实例共享与持久化。
type RedisPool struct {
	store ZSetStore
}

var _ Pool = (*RedisPool)(nil)

func NewRedisPool(store ZSetStore) *RedisPool {
	return &RedisPool{store: store}
}

func (p *RedisPool) key(dimension string) string {
	return p.store.Key("dimension:pool:%s", dimension)
}

func poolMember(videoID uint) string {
	return strconv.FormatUint(uint64(videoID), 10)
}

func (p *RedisPool) Add(ctx context.Context, dimension string, videoID uint, score float64) error {
	return p.AddBatch(ctx, []Entry{{Dimension: dimension, VideoID: videoID, Score: score}})
}

func (p *RedisPool) AddBatch(ctx context.Context, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	type group struct {
		members []interface{}
	}
	groups := make(map[string]*group, len(entries))
	global := make(map[uint]float64, len(entries))
	for _, entry := range entries {
		if entry.Dimension == "" || entry.VideoID == 0 {
			continue
		}
		score := normalizeScore(entry.Score)
		item, ok := groups[entry.Dimension]
		if !ok {
			item = &group{}
			groups[entry.Dimension] = item
		}
		item.members = append(item.members, goredis.Z{Score: score, Member: poolMember(entry.VideoID)})
		if previous, exists := global[entry.VideoID]; !exists || score > previous {
			global[entry.VideoID] = score
		}
	}

	for dimension, item := range groups {
		if len(item.members) == 0 {
			continue
		}
		if err := p.store.ZAdd(ctx, p.key(dimension), item.members...); err != nil {
			return err
		}
	}
	globalMembers := make([]interface{}, 0, len(global))
	for videoID, score := range global {
		globalMembers = append(globalMembers, goredis.Z{Score: score, Member: poolMember(videoID)})
	}
	if len(globalMembers) == 0 {
		return nil
	}
	return p.store.ZAdd(ctx, p.key(GlobalDimension), globalMembers...)
}

func (p *RedisPool) Top(ctx context.Context, dimension string, limit int) ([]uint, error) {
	if limit <= 0 {
		return nil, nil
	}
	members, err := p.store.ZRevRange(ctx, p.key(dimension), 0, int64(limit-1))
	if err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(members))
	for _, member := range members {
		value, err := strconv.ParseUint(member, 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, uint(value))
	}
	return ids, nil
}

func (p *RedisPool) Remove(ctx context.Context, dimension string, videoID uint) error {
	return p.store.ZRem(ctx, p.key(dimension), poolMember(videoID))
}

func (p *RedisPool) Trim(ctx context.Context, dimension string, keep int) error {
	if keep < 0 {
		keep = 0
	}
	members, err := p.store.ZRevRange(ctx, p.key(dimension), int64(keep), -1)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return nil
	}
	values := make([]interface{}, 0, len(members))
	for _, member := range members {
		values = append(values, member)
	}
	return p.store.ZRem(ctx, p.key(dimension), values...)
}

// Dimensions 无法在不扫描全库的前提下枚举全部 key，返回 nil 由调用方按维度体系遍历。
func (p *RedisPool) Dimensions(context.Context) ([]string, error) {
	return nil, nil
}
