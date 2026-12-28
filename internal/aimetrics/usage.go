package aimetrics

import (
	"fmt"
	"sort"
	"time"
)

const (
	defaultCurrency    = "USD"
	defaultWarnPercent = 80.0
)

// Usage 是一次模型调用的用量记录，用于按任务/模型汇总成本与延迟。
type Usage struct {
	Task             string
	Model            string
	PromptTokens     int
	CompletionTokens int
	Latency          time.Duration
	Failed           bool
}

// UsageRecorder 是 Recorder 的可选扩展：Provider 探测到后上报每次调用的用量。
type UsageRecorder interface {
	RecordUsage(usage Usage)
}

// Price 是每千 token 的单价，货币单位由 Pricing.Currency 决定。
type Price struct {
	PromptPer1K     float64 `json:"prompt_per_1k"`
	CompletionPer1K float64 `json:"completion_per_1k"`
}

// Pricing 是成本核算配置：按模型定价，未命中时用默认价；预算只告警不阻断。
type Pricing struct {
	Currency    string
	Default     Price
	Models      map[string]Price
	DailyBudget float64
	WarnPercent float64
}

// UsageSnapshot 是单个「任务 + 模型」的只读汇总。
type UsageSnapshot struct {
	Task             string            `json:"task"`
	Model            string            `json:"model"`
	Requests         int64             `json:"requests"`
	Failures         int64             `json:"failures"`
	PromptTokens     int64             `json:"prompt_tokens"`
	CompletionTokens int64             `json:"completion_tokens"`
	Cost             float64           `json:"cost"`
	LatencyMS        HistogramSnapshot `json:"latency_ms"`
}

// CostSnapshot 是当日成本与预算状态。
type CostSnapshot struct {
	Currency          string   `json:"currency"`
	Day               string   `json:"day"`
	TodayCost         float64  `json:"today_cost"`
	DailyBudget       float64  `json:"daily_budget"`
	BudgetUsedPercent float64  `json:"budget_used_percent"`
	Alerts            []string `json:"alerts,omitempty"`
}

type usageKey struct {
	task  string
	model string
}

type usageStat struct {
	requests         int64
	failures         int64
	promptTokens     int64
	completionTokens int64
	latency          *histogram
}

// SetPricing 更新成本核算配置；未设置的字段使用安全默认值。
func (r *Registry) SetPricing(pricing Pricing) {
	if r == nil {
		return
	}
	if pricing.Currency == "" {
		pricing.Currency = defaultCurrency
	}
	if pricing.WarnPercent <= 0 || pricing.WarnPercent > 100 {
		pricing.WarnPercent = defaultWarnPercent
	}
	if pricing.Models == nil {
		pricing.Models = make(map[string]Price)
	}

	r.mu.Lock()
	r.pricing = pricing
	r.mu.Unlock()
}

// RecordUsage 记录一次模型调用。并发安全；当日成本按本地日期自然清零。
func (r *Registry) RecordUsage(usage Usage) {
	if r == nil {
		return
	}
	if usage.Task == "" {
		usage.Task = "unlabeled"
	}
	if usage.Model == "" {
		usage.Model = "unknown"
	}
	if usage.PromptTokens < 0 {
		usage.PromptTokens = 0
	}
	if usage.CompletionTokens < 0 {
		usage.CompletionTokens = 0
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.usage == nil {
		r.usage = make(map[usageKey]*usageStat)
	}
	key := usageKey{task: usage.Task, model: usage.Model}
	stat := r.usage[key]
	if stat == nil {
		stat = &usageStat{latency: newHistogram()}
		r.usage[key] = stat
	}
	stat.requests++
	if usage.Failed {
		stat.failures++
	}
	stat.promptTokens += int64(usage.PromptTokens)
	stat.completionTokens += int64(usage.CompletionTokens)
	observeInto(stat.latency, usage.Latency)

	r.rollDayLocked(time.Now())
	price := r.priceLocked(usage.Model)
	r.dayCost += price.cost(usage.PromptTokens, usage.CompletionTokens)
}

func (p Price) cost(promptTokens, completionTokens int) float64 {
	return float64(promptTokens)/1000*p.PromptPer1K + float64(completionTokens)/1000*p.CompletionPer1K
}

func (r *Registry) priceLocked(model string) Price {
	if price, ok := r.pricing.Models[model]; ok {
		return price
	}
	return r.pricing.Default
}

func (r *Registry) rollDayLocked(now time.Time) {
	day := now.Format("2006-01-02")
	if r.day != day {
		r.day = day
		r.dayCost = 0
	}
}

func (r *Registry) usageSnapshotLocked() []UsageSnapshot {
	if len(r.usage) == 0 {
		return []UsageSnapshot{}
	}

	out := make([]UsageSnapshot, 0, len(r.usage))
	for key, stat := range r.usage {
		entry := UsageSnapshot{
			Task:             key.task,
			Model:            key.model,
			Requests:         stat.requests,
			Failures:         stat.failures,
			PromptTokens:     stat.promptTokens,
			CompletionTokens: stat.completionTokens,
			Cost:             round(r.priceLocked(key.model).cost(int(stat.promptTokens), int(stat.completionTokens)), 6),
			LatencyMS:        histogramSnapshot(stat.latency),
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Task == out[j].Task {
			return out[i].Model < out[j].Model
		}
		return out[i].Task < out[j].Task
	})
	return out
}

func (r *Registry) costSnapshotLocked(now time.Time) CostSnapshot {
	currency := r.pricing.Currency
	if currency == "" {
		currency = defaultCurrency
	}
	warnPercent := r.pricing.WarnPercent
	if warnPercent <= 0 || warnPercent > 100 {
		warnPercent = defaultWarnPercent
	}
	r.rollDayLocked(now)

	snapshot := CostSnapshot{
		Currency:    currency,
		Day:         r.day,
		TodayCost:   round(r.dayCost, 6),
		DailyBudget: r.pricing.DailyBudget,
	}
	if snapshot.DailyBudget <= 0 {
		return snapshot
	}

	usedPercent := r.dayCost / snapshot.DailyBudget * 100
	snapshot.BudgetUsedPercent = round(usedPercent, 2)
	switch {
	case usedPercent >= 100:
		snapshot.Alerts = append(snapshot.Alerts, fmt.Sprintf(
			"AI 日预算已用尽：%.4f / %.4f %s", r.dayCost, snapshot.DailyBudget, currency))
	case usedPercent >= warnPercent:
		snapshot.Alerts = append(snapshot.Alerts, fmt.Sprintf(
			"AI 日预算已使用 %.1f%%，接近上限 %.4f %s", usedPercent, snapshot.DailyBudget, currency))
	}
	return snapshot
}
