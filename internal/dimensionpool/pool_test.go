package dimensionpool

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/dimension"

	goredis "github.com/redis/go-redis/v9"
)

func TestMemoryPool_AddTopRemoveTrim(t *testing.T) {
	ctx := context.Background()
	pool := NewMemoryPool()

	err := pool.AddBatch(ctx, []Entry{
		{Dimension: "forest", VideoID: 1, Score: 10},
		{Dimension: "forest", VideoID: 2, Score: 30},
		{Dimension: "forest", VideoID: 3, Score: 20},
		{Dimension: "seaside", VideoID: 4, Score: 5},
	})
	if err != nil {
		t.Fatalf("add batch failed: %v", err)
	}

	ids, err := pool.Top(ctx, "forest", 2)
	if err != nil {
		t.Fatalf("top failed: %v", err)
	}
	if len(ids) != 2 || ids[0] != 2 || ids[1] != 3 {
		t.Fatalf("top forest = %v, want [2 3]", ids)
	}

	global, err := pool.Top(ctx, GlobalDimension, 10)
	if err != nil {
		t.Fatalf("top global failed: %v", err)
	}
	if len(global) != 4 || global[0] != 2 {
		t.Fatalf("global = %v, want all videos with 2 first", global)
	}

	if err := pool.Remove(ctx, "forest", 2); err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	ids, _ = pool.Top(ctx, "forest", 10)
	if len(ids) != 2 || ids[0] != 3 {
		t.Fatalf("after remove = %v, want [3 1]", ids)
	}

	if err := pool.Trim(ctx, "forest", 1); err != nil {
		t.Fatalf("trim failed: %v", err)
	}
	ids, _ = pool.Top(ctx, "forest", 10)
	if len(ids) != 1 || ids[0] != 3 {
		t.Fatalf("after trim = %v, want [3]", ids)
	}

	dims, err := pool.Dimensions(ctx)
	if err != nil {
		t.Fatalf("dimensions failed: %v", err)
	}
	if len(dims) != 2 || dims[0] != "forest" || dims[1] != "seaside" {
		t.Fatalf("dimensions = %v, want [forest seaside]", dims)
	}
}

func TestBuilder_IndexVideoMapsTagsAndFallback(t *testing.T) {
	ctx := context.Background()
	pool := NewMemoryPool()
	builder := NewBuilder(pool, dimension.Default())

	if err := builder.IndexVideo(ctx, 1, []string{"森林", "徒步"}, "一次雨林探险", 80, 100, time.Now()); err != nil {
		t.Fatalf("index video failed: %v", err)
	}
	if err := builder.IndexVideo(ctx, 2, []string{"完全无关"}, "", 0, 0, time.Now()); err != nil {
		t.Fatalf("index video failed: %v", err)
	}

	forest, _ := pool.Top(ctx, "forest", 10)
	if len(forest) != 1 || forest[0] != 1 {
		t.Fatalf("forest pool = %v, want [1]", forest)
	}
	other, _ := pool.Top(ctx, dimension.OtherKey, 10)
	if len(other) != 1 || other[0] != 2 {
		t.Fatalf("other pool = %v, want [2]", other)
	}

	// 质量分高的视频排序应更靠前。
	if err := builder.IndexVideo(ctx, 3, []string{"森林"}, "", 10, 0, time.Now()); err != nil {
		t.Fatalf("index video failed: %v", err)
	}
	forest, _ = pool.Top(ctx, "forest", 10)
	if len(forest) != 2 || forest[0] != 1 {
		t.Fatalf("forest pool = %v, want video 1 first", forest)
	}
}

type stubWeightProvider struct {
	weights map[string]float64
	err     error
}

func (s *stubWeightProvider) DimensionWeights(context.Context, uint) (map[string]float64, error) {
	return s.weights, s.err
}

func TestRecaller_WeightedRoundRobin(t *testing.T) {
	ctx := context.Background()
	pool := NewMemoryPool()
	_ = pool.AddBatch(ctx, []Entry{
		{Dimension: "forest", VideoID: 1, Score: 30},
		{Dimension: "forest", VideoID: 2, Score: 20},
		{Dimension: "forest", VideoID: 3, Score: 10},
		{Dimension: "seaside", VideoID: 4, Score: 5},
	})

	recaller := NewRecaller(pool, &stubWeightProvider{weights: map[string]float64{
		"forest":  0.75,
		"seaside": 0.25,
	}}, dimension.Default())

	ids, err := recaller.Recall(ctx, 7, 4)
	if err != nil {
		t.Fatalf("recall failed: %v", err)
	}
	// forest 配额 3、seaside 配额 1，轮转后森林第一条优先。
	want := []uint{1, 4, 2, 3}
	if len(ids) != len(want) {
		t.Fatalf("recall = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("recall = %v, want %v", ids, want)
		}
	}
}

// fakeZSetStore 用内存 map 模拟 Redis ZSET，验证 RedisPool 的读写与裁剪逻辑。
type fakeZSetStore struct {
	mu   sync.Mutex
	sets map[string]map[string]float64
}

func (f *fakeZSetStore) Key(format string, args ...interface{}) string {
	return fmt.Sprintf(format, args...)
}

func (f *fakeZSetStore) ZAdd(_ context.Context, key string, members ...interface{}) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sets == nil {
		f.sets = make(map[string]map[string]float64)
	}
	set, ok := f.sets[key]
	if !ok {
		set = make(map[string]float64)
		f.sets[key] = set
	}
	for _, member := range members {
		z, ok := member.(goredis.Z)
		if !ok {
			continue
		}
		set[fmt.Sprint(z.Member)] = z.Score
	}
	return nil
}

func (f *fakeZSetStore) ZRevRange(_ context.Context, key string, start, stop int64) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	set := f.sets[key]
	type pair struct {
		member string
		score  float64
	}
	list := make([]pair, 0, len(set))
	for member, score := range set {
		list = append(list, pair{member: member, score: score})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score == list[j].score {
			return list[i].member < list[j].member
		}
		return list[i].score > list[j].score
	})
	if stop < 0 {
		stop = int64(len(list)) + stop
	}
	if start < 0 {
		start = 0
	}
	if stop >= int64(len(list)) {
		stop = int64(len(list)) - 1
	}
	if start > stop || start >= int64(len(list)) {
		return nil, nil
	}
	result := make([]string, 0, stop-start+1)
	for i := start; i <= stop; i++ {
		result = append(result, list[i].member)
	}
	return result, nil
}

func (f *fakeZSetStore) ZRem(_ context.Context, key string, members ...interface{}) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	set := f.sets[key]
	for _, member := range members {
		delete(set, fmt.Sprint(member))
	}
	return nil
}

func TestRedisPool_AddTopTrimRemove(t *testing.T) {
	ctx := context.Background()
	store := &fakeZSetStore{}
	pool := NewRedisPool(store)

	if err := pool.AddBatch(ctx, []Entry{
		{Dimension: "forest", VideoID: 1, Score: 10},
		{Dimension: "forest", VideoID: 2, Score: 30},
		{Dimension: "seaside", VideoID: 3, Score: 20},
	}); err != nil {
		t.Fatalf("add batch failed: %v", err)
	}

	forest, err := pool.Top(ctx, "forest", 10)
	if err != nil {
		t.Fatalf("top failed: %v", err)
	}
	if len(forest) != 2 || forest[0] != 2 || forest[1] != 1 {
		t.Fatalf("forest = %v, want [2 1]", forest)
	}

	global, err := pool.Top(ctx, GlobalDimension, 10)
	if err != nil {
		t.Fatalf("top global failed: %v", err)
	}
	if len(global) != 3 || global[0] != 2 {
		t.Fatalf("global = %v, want 3 entries with 2 first", global)
	}

	if err := pool.Trim(ctx, "forest", 1); err != nil {
		t.Fatalf("trim failed: %v", err)
	}
	forest, _ = pool.Top(ctx, "forest", 10)
	if len(forest) != 1 || forest[0] != 2 {
		t.Fatalf("after trim = %v, want [2]", forest)
	}

	if err := pool.Remove(ctx, "forest", 2); err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	forest, _ = pool.Top(ctx, "forest", 10)
	if len(forest) != 0 {
		t.Fatalf("after remove = %v, want empty", forest)
	}
}

func TestRecaller_NoProfileReturnsEmpty(t *testing.T) {
	ctx := context.Background()
	pool := NewMemoryPool()
	_ = pool.Add(ctx, "forest", 1, 10)

	recaller := NewRecaller(pool, &stubWeightProvider{weights: map[string]float64{}}, dimension.Default())
	ids, err := recaller.Recall(ctx, 7, 5)
	if err != nil {
		t.Fatalf("recall failed: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("recall = %v, want empty", ids)
	}
}

func TestRecaller_FillsFromGlobalPool(t *testing.T) {
	ctx := context.Background()
	pool := NewMemoryPool()
	_ = pool.Add(ctx, "seaside", 9, 10)

	recaller := NewRecaller(pool, &stubWeightProvider{weights: map[string]float64{"forest": 1}}, dimension.Default())
	ids, err := recaller.Recall(ctx, 7, 2)
	if err != nil {
		t.Fatalf("recall failed: %v", err)
	}
	if len(ids) != 1 || ids[0] != 9 {
		t.Fatalf("recall = %v, want [9] from global pool", ids)
	}
}
