package aimetrics

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Prometheus 把当前快照渲染成 Prometheus 文本格式。
// 这里不引入官方客户端，保持零依赖；指标名与 JSON 接口一致。
func (r *Registry) Prometheus() string {
	snapshot := r.Snapshot()

	var builder strings.Builder
	counterNames := make([]string, 0, len(snapshot.Counters))
	for name := range snapshot.Counters {
		counterNames = append(counterNames, name)
	}
	sort.Strings(counterNames)
	for _, name := range counterNames {
		fmt.Fprintf(&builder, "# TYPE %s counter\n%s %d\n", name, name, snapshot.Counters[name])
	}

	histogramNames := make([]string, 0, len(snapshot.Histograms))
	for name := range snapshot.Histograms {
		histogramNames = append(histogramNames, name)
	}
	sort.Strings(histogramNames)
	for _, name := range histogramNames {
		histogram := snapshot.Histograms[name]
		fmt.Fprintf(&builder, "# TYPE %s histogram\n", name)
		for _, key := range sortedBucketKeys(histogram.Buckets) {
			fmt.Fprintf(&builder, "%s_bucket{le=%q} %d\n", name, bucketValue(key), histogram.Buckets[key])
		}
		fmt.Fprintf(&builder, "%s_sum %g\n", name, histogram.SumMS)
		fmt.Fprintf(&builder, "%s_count %d\n", name, histogram.Count)
	}
	appendUsageMetrics(&builder, snapshot)
	return builder.String()
}

// appendUsageMetrics 输出按任务/模型拆分的用量、成本与 P95 延迟。
// 这些指标自带 task/model 标签，便于外部采集器直接做成本分摊。
func appendUsageMetrics(builder *strings.Builder, snapshot Snapshot) {
	for _, usage := range snapshot.Usage {
		fmt.Fprintf(builder, "ai_usage_requests_total{task=%q,model=%q} %d\n", usage.Task, usage.Model, usage.Requests)
		fmt.Fprintf(builder, "ai_usage_failures_total{task=%q,model=%q} %d\n", usage.Task, usage.Model, usage.Failures)
		fmt.Fprintf(builder, "ai_usage_prompt_tokens_total{task=%q,model=%q} %d\n", usage.Task, usage.Model, usage.PromptTokens)
		fmt.Fprintf(builder, "ai_usage_completion_tokens_total{task=%q,model=%q} %d\n", usage.Task, usage.Model, usage.CompletionTokens)
		fmt.Fprintf(builder, "ai_usage_cost_total{task=%q,model=%q} %g\n", usage.Task, usage.Model, usage.Cost)
		fmt.Fprintf(builder, "ai_usage_latency_ms{task=%q,model=%q,quantile=\"0.95\"} %g\n", usage.Task, usage.Model, usage.LatencyMS.P95MS)
	}
	if snapshot.Cost.DailyBudget > 0 {
		fmt.Fprintf(builder, "ai_cost_today{currency=%q} %g\n", snapshot.Cost.Currency, snapshot.Cost.TodayCost)
		fmt.Fprintf(builder, "ai_budget_used_percent{currency=%q} %g\n", snapshot.Cost.Currency, snapshot.Cost.BudgetUsedPercent)
	}
}

// sortedBucketKeys 按桶上界数值排序，+Inf 放最后。
func sortedBucketKeys(buckets map[string]int64) []string {
	keys := make([]string, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return bucketSortValue(keys[i]) < bucketSortValue(keys[j])
	})
	return keys
}

func bucketSortValue(key string) float64 {
	value := bucketValue(key)
	if value == "+Inf" {
		return 1e18
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 1e17
	}
	return parsed
}

// bucketValue 把内部键 le_100ms 转成 Prometheus 标签值 100。
func bucketValue(key string) string {
	value := strings.TrimPrefix(key, "le_")
	value = strings.TrimSuffix(value, "ms")
	return value
}
