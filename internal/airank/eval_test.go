package airank

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

type reverseReranker struct{}

func (reverseReranker) Rerank(_ context.Context, _ RankContext, candidates []RankCandidate) ([]uint, error) {
	ids := candidateIDs(candidates)
	for left, right := 0, len(ids)-1; left < right; left, right = left+1, right-1 {
		ids[left], ids[right] = ids[right], ids[left]
	}
	return ids, nil
}

type failingReranker struct{}

func (failingReranker) Rerank(context.Context, RankContext, []RankCandidate) ([]uint, error) {
	return nil, errors.New("model unavailable")
}

func loadEvalCases(t *testing.T) []EvalCase {
	t.Helper()
	payload, err := os.ReadFile("testdata/eval_cases.json")
	if err != nil {
		t.Fatalf("read testdata failed: %v", err)
	}
	cases := make([]EvalCase, 0)
	if err := json.Unmarshal(payload, &cases); err != nil {
		t.Fatalf("decode testdata failed: %v", err)
	}
	return cases
}

func TestEvaluate_ReverseRerankerBeatsBaseline(t *testing.T) {
	cases := loadEvalCases(t)
	report := Evaluate(context.Background(), reverseReranker{}, cases, 3)

	if report.Cases != len(cases) || report.K != 3 {
		t.Fatalf("report = %+v", report)
	}
	if report.BaseHitRate != 0 {
		t.Fatalf("base hit rate = %v, want 0", report.BaseHitRate)
	}
	if report.RerankHitRate != 1 {
		t.Fatalf("rerank hit rate = %v, want 1", report.RerankHitRate)
	}
	if report.RerankMRR < report.BaseMRR {
		t.Fatalf("rerank MRR %v should not be lower than base %v", report.RerankMRR, report.BaseMRR)
	}
	if report.Degraded != 0 {
		t.Fatalf("degraded = %d, want 0", report.Degraded)
	}

	encoded, _ := json.Marshal(report)
	t.Logf("eval report: %s", encoded)
}

func TestEvaluate_FailingRerankerEqualsBaseline(t *testing.T) {
	cases := loadEvalCases(t)
	report := Evaluate(context.Background(), failingReranker{}, cases, 3)

	scored := 0
	for _, evalCase := range cases {
		if !evalCase.ExpectEmpty && len(evalCase.Relevant) > 0 {
			scored++
		}
	}
	if report.Degraded != scored {
		t.Fatalf("degraded = %d, want %d", report.Degraded, scored)
	}
	if report.RerankHitRate != report.BaseHitRate || report.RerankMRR != report.BaseMRR {
		t.Fatalf("failed rerank should equal baseline: %+v", report)
	}
}

func TestEvaluate_NilReranker(t *testing.T) {
	cases := loadEvalCases(t)
	report := Evaluate(context.Background(), nil, cases, 3)
	if report.Degraded != 0 {
		t.Fatalf("degraded = %d, want 0", report.Degraded)
	}
	if report.RerankHitRate != report.BaseHitRate || report.RerankMRR != report.BaseMRR {
		t.Fatalf("nil reranker should equal baseline: %+v", report)
	}
}

func TestEvalCases_AreValid(t *testing.T) {
	cases := loadEvalCases(t)
	if len(cases) < 100 {
		t.Fatalf("eval set has %d cases, want >= 100", len(cases))
	}
	emptyCases := 0
	for _, evalCase := range cases {
		if len(evalCase.Candidates) < MinCandidates {
			t.Fatalf("case %q has too few candidates", evalCase.Name)
		}
		known := make(map[uint]bool, len(evalCase.Candidates))
		for _, candidate := range evalCase.Candidates {
			known[candidate.ID] = true
		}
		if evalCase.ExpectEmpty {
			emptyCases++
			if len(evalCase.Relevant) != 0 {
				t.Fatalf("empty case %q should not declare relevant ids", evalCase.Name)
			}
			continue
		}
		if len(evalCase.Relevant) == 0 {
			t.Fatalf("case %q has no relevant ids", evalCase.Name)
		}
		for _, id := range evalCase.Relevant {
			if !known[id] {
				t.Fatalf("case %q relevant id %d not in candidates", evalCase.Name, id)
			}
		}
	}
	if emptyCases < 5 {
		t.Fatalf("eval set has %d empty cases, want >= 5", emptyCases)
	}
}

// TestEvalReport_Gate 是 CI 发布门禁：重排不允许比基线差，且降级率为 0。
// 真实模型联调时替换 reranker 即可复用同一门禁。
func TestEvalReport_Gate(t *testing.T) {
	cases := loadEvalCases(t)
	report := Evaluate(context.Background(), reverseReranker{}, cases, 3)

	if report.RerankHitRate < report.BaseHitRate {
		t.Fatalf("rerank hit rate %.4f below baseline %.4f", report.RerankHitRate, report.BaseHitRate)
	}
	if report.RerankMRR < report.BaseMRR {
		t.Fatalf("rerank MRR %.4f below baseline %.4f", report.RerankMRR, report.BaseMRR)
	}
	if report.DegradedRate > 0 {
		t.Fatalf("degraded rate %.4f exceeds 0", report.DegradedRate)
	}
	if report.P95LatencyMS > 300 {
		t.Fatalf("p95 latency %.2fms exceeds 300ms budget", report.P95LatencyMS)
	}
	if report.EmptyCases < 5 {
		t.Fatalf("empty cases = %d, want >= 5", report.EmptyCases)
	}
}
