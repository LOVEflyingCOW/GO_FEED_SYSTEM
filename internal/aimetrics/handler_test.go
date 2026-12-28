package aimetrics

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHandler_Metrics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registry := NewRegistry()
	registry.Incr(MetricRankRequests, 1)

	handler := NewHandler(registry, Governance{RerankEnabled: true, RerankTimeoutMS: 250})
	engine := gin.New()
	engine.GET("/metrics", handler.Metrics)

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var payload struct {
		Governance Governance `json:"governance"`
		Metrics    Snapshot   `json:"metrics"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if !payload.Governance.RerankEnabled || payload.Governance.RerankTimeoutMS != 250 {
		t.Fatalf("governance = %+v", payload.Governance)
	}
	if payload.Metrics.Counters[MetricRankRequests] != 1 {
		t.Fatalf("counters = %+v", payload.Metrics.Counters)
	}
}

func TestNewHandler_NilRegistry(t *testing.T) {
	handler := NewHandler(nil, Governance{})
	if handler.registry == nil {
		t.Fatal("nil registry should be replaced with an empty registry")
	}
}
