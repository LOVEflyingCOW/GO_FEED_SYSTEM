package airank

import (
	"context"
	"math"
	"sort"
	"time"
)

// EvalCase 是一条离线评测样本：候选按基线顺序给出，Relevant 为人工标注的相关 ID。
// ExpectEmpty 标记"应当无可召回内容"的样本（长尾/越权场景），只计数不参与命中率计算。
type EvalCase struct {
	Name        string          `json:"name"`
	Profile     string          `json:"profile"`
	Candidates  []RankCandidate `json:"candidates"`
	Relevant    []uint          `json:"relevant"`
	ExpectEmpty bool            `json:"expect_empty,omitempty"`
}

// EvalReport 对比重排前后在 top-k 上的命中情况；指标越高越好。
type EvalReport struct {
	Cases         int     `json:"cases"`
	K             int     `json:"k"`
	BaseHitRate   float64 `json:"base_hit_rate"`
	RerankHitRate float64 `json:"rerank_hit_rate"`
	BaseMRR       float64 `json:"base_mrr"`
	RerankMRR     float64 `json:"rerank_mrr"`
	Degraded      int     `json:"degraded"`
	DegradedRate  float64 `json:"degraded_rate"`
	EmptyCases    int     `json:"empty_cases"`
	AvgLatencyMS  float64 `json:"avg_latency_ms"`
	P95LatencyMS  float64 `json:"p95_latency_ms"`
}

// Evaluate 用固定样本集对比基线顺序与重排结果。
// 任何一次重排失败都按基线计分并累加 Degraded，保证评测不会掩盖线上降级。
func Evaluate(ctx context.Context, reranker Reranker, cases []EvalCase, k int) EvalReport {
	if k <= 0 {
		k = 10
	}
	report := EvalReport{Cases: len(cases), K: k}
	if len(cases) == 0 {
		return report
	}

	var baseHits, rerankHits int
	var baseMRR, rerankMRR float64
	var latencyTotal time.Duration
	var latencies []float64
	calls := 0
	scored := 0

	for _, evalCase := range cases {
		baseline := candidateIDs(evalCase.Candidates)
		if evalCase.ExpectEmpty || len(evalCase.Relevant) == 0 {
			report.EmptyCases++
			continue
		}
		scored++

		relevant := make(map[uint]bool, len(evalCase.Relevant))
		for _, id := range evalCase.Relevant {
			relevant[id] = true
		}

		baseHit, baseRR := hitAtK(baseline, relevant, k)
		if baseHit {
			baseHits++
		}
		baseMRR += baseRR

		rerankOrder := baseline
		if reranker != nil {
			started := time.Now()
			ordered, err := reranker.Rerank(ctx, RankContext{
				Profile:      evalCase.Profile,
				Scene:        "eval",
				CandidateIDs: baseline,
			}, evalCase.Candidates)
			latencyTotal += time.Since(started)
			latencies = append(latencies, float64(time.Since(started))/float64(time.Millisecond))
			calls++

			if err != nil || validateOrder(ordered, evalCase.Candidates) != nil {
				report.Degraded++
			} else {
				rerankOrder = ordered
			}
		}

		rerankHit, rerankRR := hitAtK(rerankOrder, relevant, k)
		if rerankHit {
			rerankHits++
		}
		rerankMRR += rerankRR
	}

	if scored == 0 {
		return report
	}
	total := float64(scored)
	report.BaseHitRate = roundRate(float64(baseHits) / total)
	report.RerankHitRate = roundRate(float64(rerankHits) / total)
	report.BaseMRR = roundRate(baseMRR / total)
	report.RerankMRR = roundRate(rerankMRR / total)
	if calls > 0 {
		report.AvgLatencyMS = roundRate(float64(latencyTotal) / float64(calls) / float64(time.Millisecond))
		report.DegradedRate = roundRate(float64(report.Degraded) / float64(calls))
		report.P95LatencyMS = roundRate(percentile(latencies, 0.95))
	}
	return report
}

// percentile 返回升序样本的 p 分位值；样本为空返回 0。
func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	index := int(math.Ceil(p*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

// hitAtK 返回 top-k 内是否命中，以及首个相关项倒数的排名分。
func hitAtK(order []uint, relevant map[uint]bool, k int) (bool, float64) {
	limit := k
	if len(order) < limit {
		limit = len(order)
	}
	for index := 0; index < limit; index++ {
		if relevant[order[index]] {
			return true, 1 / float64(index+1)
		}
	}
	return false, 0
}

func roundRate(value float64) float64 {
	return math.Round(value*10000) / 10000
}
