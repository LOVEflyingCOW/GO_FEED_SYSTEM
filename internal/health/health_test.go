package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func failing() Checker {
	return CheckerFunc{CheckerName: "failing", Fn: func(context.Context) error { return errors.New("connection refused") }}
}

func ok(name string) Checker {
	return CheckerFunc{CheckerName: name, Fn: func(context.Context) error { return nil }}
}

func get(t *testing.T, h *Handler, path string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h.Register(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w, body
}

func TestLive(t *testing.T) {
	w, body := get(t, NewHandler(failing()), "/healthz")
	if w.Code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("healthz = %d %s, want 200 ok even when dependencies are down", w.Code, w.Body.String())
	}
}

func TestReady(t *testing.T) {
	var body map[string]interface{}
	w, _ := get(t, NewHandler(ok("mysql"), ok("redis")), "/readyz")
	if w.Code != http.StatusOK {
		t.Fatalf("all checks pass: %d", w.Code)
	}

	w, body = get(t, NewHandler(ok("mysql"), failing()), "/readyz")
	if w.Code != http.StatusServiceUnavailable || body["status"] != "degraded" {
		t.Fatalf("required check fails: %d %s", w.Code, w.Body.String())
	}
	checks := body["checks"].(map[string]interface{})
	if res := checks["failing"].(map[string]interface{}); res["status"] != "fail" || res["error"] != "connection refused" {
		t.Fatalf("failing check = %v", res)
	}

	// 可选依赖失败不影响就绪
	optional := CheckerFunc{CheckerName: "rabbitmq", OptionalDep: true, Fn: func(context.Context) error { return errors.New("down") }}
	w, body = get(t, NewHandler(ok("mysql"), optional), "/readyz")
	if w.Code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("optional check failing: %d %s", w.Code, w.Body.String())
	}
}
