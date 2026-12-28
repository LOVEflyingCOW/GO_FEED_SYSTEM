package aimetrics

import (
	"strings"
	"testing"
	"time"
)

func TestRegistry_UsageCostAndBudgetAlert(t *testing.T) {
	registry := NewRegistry()
	registry.SetPricing(Pricing{
		Currency: "USD",
		Default:  Price{PromptPer1K: 1, CompletionPer1K: 2},
		Models: map[string]Price{
			"vl-7b": {PromptPer1K: 3, CompletionPer1K: 6},
		},
		DailyBudget: 1,
		WarnPercent: 80,
	})

	registry.RecordUsage(Usage{
		Task: "content.analyze", Model: "vl-7b",
		PromptTokens: 100, CompletionTokens: 50,
		Latency: 120 * time.Millisecond,
	})
	registry.RecordUsage(Usage{
		Task: "content.analyze", Model: "vl-7b",
		PromptTokens: 100, CompletionTokens: 50,
		Latency: 300 * time.Millisecond,
		Failed:  true,
	})
	registry.RecordUsage(Usage{
		Task: "feed.rerank", Model: "chat-7b",
		PromptTokens: 0, CompletionTokens: 0,
		Latency: 20 * time.Millisecond,
	})

	snapshot := registry.Snapshot()
	if len(snapshot.Usage) != 2 {
		t.Fatalf("usage groups = %d, want 2", len(snapshot.Usage))
	}

	analyze := snapshot.Usage[0]
	if analyze.Task != "content.analyze" || analyze.Model != "vl-7b" {
		t.Fatalf("first group = %+v", analyze)
	}
	if analyze.Requests != 2 || analyze.Failures != 1 {
		t.Fatalf("requests/failures = %d/%d", analyze.Requests, analyze.Failures)
	}
	// 两组用量：每组 100*3/1000 + 50*6/1000 = 0.6，总计 1.2
	if !approx(analyze.Cost, 1.2, 1e-9) {
		t.Fatalf("cost = %v, want 1.2", analyze.Cost)
	}
	if analyze.LatencyMS.Count != 2 || analyze.LatencyMS.P95MS <= 0 {
		t.Fatalf("latency = %+v", analyze.LatencyMS)
	}

	// 1.2 / 1.0 已超预算，必须给出告警
	if !approx(snapshot.Cost.TodayCost, 1.2, 1e-9) || snapshot.Cost.BudgetUsedPercent != 120 {
		t.Fatalf("cost snapshot = %+v", snapshot.Cost)
	}
	if len(snapshot.Cost.Alerts) == 0 || !strings.Contains(snapshot.Cost.Alerts[0], "预算已用尽") {
		t.Fatalf("expected budget alert, got %+v", snapshot.Cost.Alerts)
	}
}

func TestRegistry_UsageWithoutBudgetHasNoAlert(t *testing.T) {
	registry := NewRegistry()
	registry.SetPricing(Pricing{Currency: "CNY", Default: Price{PromptPer1K: 1}})
	registry.RecordUsage(Usage{Task: "content.analyze", Model: "m", PromptTokens: 1000, Latency: time.Millisecond})

	snapshot := registry.Snapshot()
	if snapshot.Cost.Currency != "CNY" {
		t.Fatalf("currency = %s", snapshot.Cost.Currency)
	}
	if len(snapshot.Cost.Alerts) != 0 {
		t.Fatalf("no budget should produce no alert: %+v", snapshot.Cost.Alerts)
	}
	if !approx(snapshot.Cost.TodayCost, 1, 1e-9) {
		t.Fatalf("today cost = %v, want 1", snapshot.Cost.TodayCost)
	}
}

func TestPrometheusExportsUsage(t *testing.T) {
	registry := NewRegistry()
	registry.SetPricing(Pricing{
		Models:      map[string]Price{"vl-7b": {PromptPer1K: 1}},
		DailyBudget: 5,
	})
	registry.RecordUsage(Usage{Task: "content.analyze", Model: "vl-7b", PromptTokens: 1000, Latency: 50 * time.Millisecond})

	output := registry.Prometheus()
	for _, want := range []string{
		`ai_usage_requests_total{task="content.analyze",model="vl-7b"} 1`,
		`ai_usage_cost_total{task="content.analyze",model="vl-7b"} 1`,
		`ai_usage_latency_ms{task="content.analyze",model="vl-7b",quantile="0.95"}`,
		`ai_cost_today{currency="USD"} 1`,
		`ai_budget_used_percent{currency="USD"} 20`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("prometheus output missing %q:\n%s", want, output)
		}
	}
}
