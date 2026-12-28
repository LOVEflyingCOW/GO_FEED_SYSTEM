package aimetrics

import (
	"math"
	"sort"
	"strconv"
	"sync"
	"time"
)

// 指标名集中定义，避免埋点与运维接口出现拼写漂移。
const (
	MetricRankRequests   = "rank_requests_total"
	MetricRankSkipped    = "rank_skipped_total"
	MetricRankCacheHits  = "rank_cache_hits_total"
	MetricRankSuccess    = "rank_success_total"
	MetricRankDegraded   = "rank_degraded_total"
	MetricRankLatency    = "rank_model_latency_ms"
	MetricProfileInsert  = "profile_events_inserted_total"
	MetricProfileDup     = "profile_events_duplicate_total"
	MetricProfileRebuild = "profile_rebuild_total"
	MetricProfileFailed  = "profile_rebuild_failed_total"
	MetricProfileLatency = "profile_rebuild_latency_ms"

	// AI 调用与异步分析指标：按操作拆分，避免不同任务耗时混在一起。
	MetricAIChatRequests     = "ai_chat_requests_total"
	MetricAIChatFailures     = "ai_chat_failures_total"
	MetricAIChatLatency      = "ai_chat_latency_ms"
	MetricAIStreamRequests   = "ai_stream_requests_total"
	MetricAIStreamFailures   = "ai_stream_failures_total"
	MetricAIStreamLatency    = "ai_stream_latency_ms"
	MetricAIEmbedRequests    = "ai_embed_requests_total"
	MetricAIEmbedFailures    = "ai_embed_failures_total"
	MetricAIEmbedLatency     = "ai_embed_latency_ms"
	MetricAIRetries          = "ai_retries_total"
	MetricAICircuitOpen      = "ai_circuit_open_total"
	MetricAIPromptTokens     = "ai_prompt_tokens_total"
	MetricAICompletionTokens = "ai_completion_tokens_total"
	MetricAIAnalyzeTotal     = "ai_analyze_total"
	MetricAIAnalyzeSuccess   = "ai_analyze_success_total"
	MetricAIAnalyzeFailed    = "ai_analyze_failed_total"
	MetricAIAnalyzeDLQ       = "ai_analyze_deadletter_total"
	MetricAIAnalyzePanic     = "ai_analyze_panic_total"
	MetricAIAnalyzeLatency   = "ai_analyze_latency_ms"
)

// buckets 是毫秒级固定桶；覆盖本地缓存命中到模型超时的常见区间。
var buckets = []float64{10, 25, 50, 100, 200, 300, 500, 1000, 2000, 5000}

// Recorder 是最小埋点接口；业务模块只依赖它，不感知具体存储。
type Recorder interface {
	Incr(name string, delta int64)
	Observe(name string, duration time.Duration)
}

type histogram struct {
	counts   []int64
	overflow int64
	count    int64
	sum      float64
}

// Registry 是进程内线程安全的计数器与直方图集合。
// 不引入外部依赖，重启即清空，适合当前单体部署形态。
type Registry struct {
	mu         sync.Mutex
	counters   map[string]int64
	histograms map[string]*histogram

	// 按任务/模型汇总的用量与当日成本，用于成本核算与预算告警。
	usage   map[usageKey]*usageStat
	pricing Pricing
	day     string
	dayCost float64
}

var _ Recorder = (*Registry)(nil)

func NewRegistry() *Registry {
	return &Registry{
		counters:   make(map[string]int64),
		histograms: make(map[string]*histogram),
		usage:      make(map[usageKey]*usageStat),
		pricing:    Pricing{Currency: defaultCurrency, WarnPercent: defaultWarnPercent},
	}
}

func (r *Registry) Incr(name string, delta int64) {
	if r == nil || name == "" || delta == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counters[name] += delta
}

func (r *Registry) Observe(name string, duration time.Duration) {
	if r == nil || name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.histograms[name]
	if item == nil {
		item = newHistogram()
		r.histograms[name] = item
	}
	observeInto(item, duration)
}

func newHistogram() *histogram {
	return &histogram{counts: make([]int64, len(buckets))}
}

func observeInto(item *histogram, duration time.Duration) {
	ms := float64(duration) / float64(time.Millisecond)
	if ms < 0 {
		ms = 0
	}
	item.count++
	item.sum += ms
	index := sort.SearchFloat64s(buckets, ms)
	if index < len(buckets) {
		item.counts[index]++
	} else {
		item.overflow++
	}
}

// HistogramSnapshot 是单个直方图的只读视图。
// Buckets 为累积计数（le），与 Prometheus 的 histogram 语义一致。
type HistogramSnapshot struct {
	Count   int64            `json:"count"`
	SumMS   float64          `json:"sum_ms"`
	AvgMS   float64          `json:"avg_ms"`
	P50MS   float64          `json:"p50_ms"`
	P95MS   float64          `json:"p95_ms"`
	Buckets map[string]int64 `json:"buckets"`
}

// Snapshot 是 /metrics 的响应主体。
type Snapshot struct {
	Counters   map[string]int64             `json:"counters"`
	Histograms map[string]HistogramSnapshot `json:"histograms"`
	// Usage 按任务/模型拆分 token 成本与延迟分位，Cost 是当日预算使用情况。
	Usage []UsageSnapshot `json:"usage"`
	Cost  CostSnapshot    `json:"cost"`
}

func (r *Registry) Snapshot() Snapshot {
	snapshot := Snapshot{
		Counters:   make(map[string]int64),
		Histograms: make(map[string]HistogramSnapshot),
	}
	if r == nil {
		return snapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	for name, value := range r.counters {
		snapshot.Counters[name] = value
	}
	for name, item := range r.histograms {
		snapshot.Histograms[name] = histogramSnapshot(item)
	}
	snapshot.Usage = r.usageSnapshotLocked()
	snapshot.Cost = r.costSnapshotLocked(time.Now())
	return snapshot
}

// histogramSnapshot 把内部直方图转成只读视图，供 /metrics 与按任务/模型拆分复用。
func histogramSnapshot(item *histogram) HistogramSnapshot {
	entry := HistogramSnapshot{
		Count:   item.count,
		SumMS:   round(item.sum, 2),
		Buckets: make(map[string]int64, len(buckets)+1),
	}
	if item.count > 0 {
		entry.AvgMS = round(item.sum/float64(item.count), 2)
	}
	entry.P50MS = round(quantile(item, 0.50), 2)
	entry.P95MS = round(quantile(item, 0.95), 2)

	var cumulative int64
	for index, bound := range buckets {
		cumulative += item.counts[index]
		entry.Buckets[bucketLabel(bound)] = cumulative
	}
	entry.Buckets["+Inf"] = item.count
	return entry
}

// quantile 在固定桶内做线性插值，得到近似分位数。
func quantile(item *histogram, q float64) float64 {
	if item == nil || item.count == 0 {
		return 0
	}
	rank := q * float64(item.count)
	if rank < 1 {
		rank = 1
	}

	var cumulative int64
	lower := 0.0
	for index, bound := range buckets {
		inBucket := item.counts[index]
		cumulative += inBucket
		if float64(cumulative) >= rank {
			if inBucket == 0 || bound <= lower {
				return bound
			}
			fraction := (rank - float64(cumulative-inBucket)) / float64(inBucket)
			if fraction < 0 {
				fraction = 0
			}
			if fraction > 1 {
				fraction = 1
			}
			return lower + (bound-lower)*fraction
		}
		lower = bound
	}
	return lower
}

func bucketLabel(bound float64) string {
	return "le_" + strconv.FormatFloat(bound, 'f', -1, 64) + "ms"
}

func round(value float64, digits int) float64 {
	if digits < 0 {
		return value
	}
	factor := math.Pow10(digits)
	return math.Round(value*factor) / factor
}
