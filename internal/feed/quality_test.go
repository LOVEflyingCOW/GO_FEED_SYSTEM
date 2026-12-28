package feed

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeQualityProvider struct {
	factors map[uint]float64
	err     error
	calls   int
	lastIDs []uint
}

func (f *fakeQualityProvider) QualityFactors(_ context.Context, videoIDs []uint) (map[uint]float64, error) {
	f.calls++
	f.lastIDs = videoIDs
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[uint]float64)
	for _, id := range videoIDs {
		if v, ok := f.factors[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

func TestApplyQualityFactors_NoProvider(t *testing.T) {
	items := []FeedItem{{VideoID: 1}}
	(&FeedService{}).applyQualityFactors(context.Background(), items)
	if items[0].QualityFactor != 0 {
		t.Fatalf("expected zero factor without provider, got %v", items[0].QualityFactor)
	}
}

func TestApplyQualityFactors_FillsKnownOnly(t *testing.T) {
	provider := &fakeQualityProvider{factors: map[uint]float64{1: 0.9}}
	fs := &FeedService{quality: provider}

	items := []FeedItem{{VideoID: 1}, {VideoID: 2}}
	fs.applyQualityFactors(context.Background(), items)

	if items[0].QualityFactor != 0.9 {
		t.Fatalf("expected 0.9, got %v", items[0].QualityFactor)
	}
	// 缺失质量分保持 0，排序时按 1.0 处理，不降权
	if items[1].QualityFactor != 0 {
		t.Fatalf("missing factor should stay 0, got %v", items[1].QualityFactor)
	}
}

// 一次批量查询：不能在循环里逐条查库
func TestApplyQualityFactors_BatchOnce(t *testing.T) {
	provider := &fakeQualityProvider{}
	fs := &FeedService{quality: provider}

	items := make([]FeedItem, 0, 20)
	for i := 1; i <= 20; i++ {
		items = append(items, FeedItem{VideoID: uint(i)})
	}
	fs.applyQualityFactors(context.Background(), items)

	if provider.calls != 1 {
		t.Fatalf("expected exactly 1 batch query, got %d", provider.calls)
	}
	if len(provider.lastIDs) != 20 {
		t.Fatalf("expected 20 ids in one query, got %d", len(provider.lastIDs))
	}
}

func TestApplyQualityFactors_ErrorKeepsZero(t *testing.T) {
	provider := &fakeQualityProvider{err: errors.New("db down")}
	fs := &FeedService{quality: provider}

	items := []FeedItem{{VideoID: 1}}
	fs.applyQualityFactors(context.Background(), items)

	if items[0].QualityFactor != 0 {
		t.Fatalf("error should leave factor 0, got %v", items[0].QualityFactor)
	}
}

func TestCalculateHotScore_QualityFactor(t *testing.T) {
	fs := &FeedService{}
	item := FeedItem{
		VideoID:   1,
		LikeCount: 1000,
		ViewCount: 10000,
		CreatedAt: time.Now(),
	}

	item.QualityFactor = 0
	full := fs.calculateHotScore(item)

	item.QualityFactor = 1.0
	explicitFull := fs.calculateHotScore(item)

	item.QualityFactor = 0.5
	half := fs.calculateHotScore(item)

	if full != explicitFull {
		t.Fatalf("zero factor should behave as 1.0: %d vs %d", full, explicitFull)
	}
	if half >= full {
		t.Fatalf("half factor should lower score: %d vs %d", half, full)
	}
	if half < full/2-1 {
		t.Fatalf("half factor should roughly halve score: %d vs %d", half, full)
	}
}

func TestSortByHotScore_QualityChangesOrder(t *testing.T) {
	fs := &FeedService{}
	now := time.Now()
	items := []FeedItem{
		{VideoID: 1, LikeCount: 100, ViewCount: 1000, CreatedAt: now, QualityFactor: 0.5},
		{VideoID: 2, LikeCount: 100, ViewCount: 1000, CreatedAt: now, QualityFactor: 1.0},
	}

	fs.sortByHotScore(items)
	if items[0].VideoID != 2 {
		t.Fatalf("expected high quality video first, got order %d, %d", items[0].VideoID, items[1].VideoID)
	}
}
