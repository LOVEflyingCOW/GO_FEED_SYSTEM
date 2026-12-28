package aimetrics

import (
	"math"
	"sync"
	"testing"
	"time"
)

func approx(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func TestRegistry_CountersAndHistogram(t *testing.T) {
	registry := NewRegistry()
	registry.Incr(MetricRankRequests, 2)
	registry.Incr(MetricRankRequests, 3)
	registry.Incr("", 1)

	registry.Observe(MetricRankLatency, 5*time.Millisecond)
	registry.Observe(MetricRankLatency, 15*time.Millisecond)
	registry.Observe(MetricRankLatency, 300*time.Millisecond)

	snapshot := registry.Snapshot()
	if got := snapshot.Counters[MetricRankRequests]; got != 5 {
		t.Fatalf("counter = %d, want 5", got)
	}
	if _, ok := snapshot.Counters[""]; ok {
		t.Fatal("empty metric name should be ignored")
	}

	histogram, ok := snapshot.Histograms[MetricRankLatency]
	if !ok {
		t.Fatal("missing latency histogram")
	}
	if histogram.Count != 3 {
		t.Fatalf("count = %d, want 3", histogram.Count)
	}
	if !approx(histogram.SumMS, 320, 0.01) {
		t.Fatalf("sum = %v, want 320", histogram.SumMS)
	}
	if !approx(histogram.AvgMS, 106.67, 0.02) {
		t.Fatalf("avg = %v, want 106.67", histogram.AvgMS)
	}
	if !approx(histogram.P50MS, 17.5, 0.01) {
		t.Fatalf("p50 = %v, want 17.5", histogram.P50MS)
	}
	if !approx(histogram.P95MS, 285, 0.01) {
		t.Fatalf("p95 = %v, want 285", histogram.P95MS)
	}
	if histogram.Buckets["+Inf"] != 3 {
		t.Fatalf("+Inf bucket = %d, want 3", histogram.Buckets["+Inf"])
	}
}

func TestRegistry_ConcurrentWrites(t *testing.T) {
	registry := NewRegistry()
	var group sync.WaitGroup
	for worker := 0; worker < 50; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := 0; i < 100; i++ {
				registry.Incr(MetricProfileInsert, 1)
				registry.Observe(MetricProfileLatency, time.Millisecond)
			}
		}()
	}
	group.Wait()

	snapshot := registry.Snapshot()
	if got := snapshot.Counters[MetricProfileInsert]; got != 5000 {
		t.Fatalf("counter = %d, want 5000", got)
	}
	if got := snapshot.Histograms[MetricProfileLatency].Count; got != 5000 {
		t.Fatalf("histogram count = %d, want 5000", got)
	}
}

func TestRegistry_EmptySnapshot(t *testing.T) {
	snapshot := (&Registry{}).Snapshot()
	if len(snapshot.Counters) != 0 || len(snapshot.Histograms) != 0 {
		t.Fatalf("snapshot = %+v, want empty maps", snapshot)
	}

	var nilRegistry *Registry
	if got := nilRegistry.Snapshot(); got.Counters == nil || got.Histograms == nil {
		t.Fatal("nil registry should still return usable maps")
	}
	nilRegistry.Incr(MetricRankRequests, 1)
	nilRegistry.Observe(MetricRankLatency, time.Millisecond)
}
