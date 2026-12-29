package vectorindex

import (
	"context"
	"testing"
)

func TestLocalIndex_SearchOrdersBySimilarity(t *testing.T) {
	index := NewLocal()
	ctx := context.Background()

	mustUpsert(t, index, 1, []float32{1, 0})
	mustUpsert(t, index, 2, []float32{0.8, 0.6})
	mustUpsert(t, index, 3, []float32{0, 1})

	matches, err := index.Search(ctx, []float32{1, 0}, 2)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if matches[0].VideoID != 1 || matches[1].VideoID != 2 {
		t.Fatalf("unexpected order: %+v", matches)
	}
	if matches[0].Score < matches[1].Score {
		t.Fatalf("score should descend: %+v", matches)
	}
}

func TestLocalIndex_SkipsNonPositiveScores(t *testing.T) {
	index := NewLocal()
	ctx := context.Background()

	mustUpsert(t, index, 1, []float32{1, 0})
	mustUpsert(t, index, 2, []float32{-1, 0})

	matches, err := index.Search(ctx, []float32{1, 0}, 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(matches) != 1 || matches[0].VideoID != 1 {
		t.Fatalf("negative similarity should be dropped: %+v", matches)
	}
}

func TestLocalIndex_DeleteAndEmptyVector(t *testing.T) {
	index := NewLocal()
	ctx := context.Background()

	mustUpsert(t, index, 1, []float32{1, 0})
	if err := index.Upsert(ctx, 2, []float32{0, 0}); err != nil {
		t.Fatalf("zero vector should be ignored without error: %v", err)
	}
	if index.Len() != 1 {
		t.Fatalf("zero vector must not enter index, len=%d", index.Len())
	}

	if err := index.Delete(ctx, 1); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if index.Len() != 0 {
		t.Fatalf("expected empty index, len=%d", index.Len())
	}

	matches, err := index.Search(ctx, []float32{1, 0}, 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected no matches, got %+v", matches)
	}
}

func TestFuse_PrefersResultsFromBothSources(t *testing.T) {
	// 1 只出现在关键词结果，2 只出现在向量结果，3 两路都出现
	fused := FuseWeighted([]uint{1, 3}, []uint{3, 2}, 60, 0.5, 0.5)
	if len(fused) != 3 {
		t.Fatalf("expected 3 ids, got %v", fused)
	}
	if fused[0] != 3 {
		t.Fatalf("id present in both lists should rank first, got %v", fused)
	}
}

func TestFuse_DeduplicatesAndHandlesSingleRoute(t *testing.T) {
	fused := FuseWeighted(nil, []uint{7, 7, 8}, 60, 0.5, 0.5)
	if len(fused) != 2 {
		t.Fatalf("duplicates must be removed: %v", fused)
	}
	if fused[0] != 7 {
		t.Fatalf("unexpected order: %v", fused)
	}

	if got := FuseWeighted(nil, nil, 60, 0.5, 0.5); len(got) != 0 {
		t.Fatalf("empty inputs should return empty result: %v", got)
	}
}

func mustUpsert(t *testing.T, index Index, videoID uint, vector []float32) {
	t.Helper()
	if err := index.Upsert(context.Background(), videoID, vector); err != nil {
		t.Fatalf("upsert failed: %v", err)
	}
}
