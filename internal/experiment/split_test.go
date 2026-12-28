package experiment

import "testing"

func TestSplit_StableAssignment(t *testing.T) {
	split := NewPercentSplit("rerank", 50)
	for accountID := uint(1); accountID <= 20; accountID++ {
		first := split.Variant(accountID)
		if second := split.Variant(accountID); second != first {
			t.Fatalf("account %d changed variant: %s -> %s", accountID, first, second)
		}
	}
}

func TestSplit_Boundaries(t *testing.T) {
	zero := NewPercentSplit("rerank", -1)
	if zero.Enrolled(7) {
		t.Fatal("percent 0 should enroll nobody")
	}
	full := NewPercentSplit("rerank", 150)
	if !full.Enrolled(7) {
		t.Fatal("percent 100 should enroll everybody")
	}
	var nilSplit *Split
	if !nilSplit.Enrolled(7) {
		t.Fatal("nil split should be treated as full rollout")
	}
}

func TestSplit_Distribution(t *testing.T) {
	split := NewPercentSplit("rerank", 30)
	enrolled := 0
	for accountID := uint(1); accountID <= 1000; accountID++ {
		if split.Enrolled(accountID) {
			enrolled++
		}
	}
	if enrolled < 200 || enrolled > 400 {
		t.Fatalf("enrolled %d/1000, want roughly 30%%", enrolled)
	}
}

func TestBucket_DependsOnExperimentName(t *testing.T) {
	different := 0
	for accountID := uint(1); accountID <= 100; accountID++ {
		if Bucket("a", accountID) != Bucket("b", accountID) {
			different++
		}
	}
	if different == 0 {
		t.Fatal("different experiments should not produce identical buckets")
	}
}
