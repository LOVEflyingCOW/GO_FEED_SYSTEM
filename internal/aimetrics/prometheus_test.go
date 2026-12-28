package aimetrics

import (
	"strings"
	"testing"
	"time"
)

func TestPrometheusExportsCountersAndHistograms(t *testing.T) {
	registry := NewRegistry()
	registry.Incr(MetricAIChatRequests, 2)
	registry.Observe(MetricAIChatLatency, 12*time.Millisecond)
	registry.Observe(MetricAIChatLatency, 30*time.Millisecond)

	output := registry.Prometheus()
	for _, want := range []string{
		"# TYPE " + MetricAIChatRequests + " counter",
		MetricAIChatRequests + " 2",
		"# TYPE " + MetricAIChatLatency + " histogram",
		MetricAIChatLatency + `_bucket{le="10"} 0`,
		MetricAIChatLatency + `_bucket{le="25"} 1`,
		MetricAIChatLatency + `_bucket{le="50"} 2`,
		MetricAIChatLatency + `_bucket{le="+Inf"} 2`,
		MetricAIChatLatency + "_count 2",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("prometheus output missing %q:\n%s", want, output)
		}
	}
}
