// Package health 提供存活与就绪探针：/healthz 只说明进程还在，/readyz 检查依赖是否可用。
package health

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Checker 是一项依赖的自检；失败时返回的错误会出现在 /readyz 的响应里。
type Checker interface {
	Name() string
	Check(ctx context.Context) error
}

// Optional 标记的依赖失败时 /readyz 仍然返回 200，只在响应里报告状态。
type Optional interface {
	IsOptional() bool
}

// CheckerFunc 把一个函数适配成 Checker。
type CheckerFunc struct {
	CheckerName string
	OptionalDep bool
	Fn          func(ctx context.Context) error
}

func (c CheckerFunc) Name() string                      { return c.CheckerName }
func (c CheckerFunc) IsOptional() bool                  { return c.OptionalDep }
func (c CheckerFunc) Check(ctx context.Context) error   { return c.Fn(ctx) }

type Handler struct {
	checks []Checker
}

// NewHandler 组装探针；没有依赖时 /readyz 恒为 200。
func NewHandler(checks ...Checker) *Handler {
	return &Handler{checks: checks}
}

type checkResult struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Live 处理 GET /healthz：进程能响应即为存活，不碰任何依赖。
func (h *Handler) Live(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Ready 处理 GET /readyz：逐项检查依赖，必须的依赖有一项失败就返回 503。
func (h *Handler) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	results := make(map[string]checkResult, len(h.checks))
	ready := true
	for _, check := range h.checks {
		result := checkResult{Status: "ok"}
		if err := check.Check(ctx); err != nil {
			result = checkResult{Status: "fail", Error: err.Error()}
			if opt, ok := check.(Optional); !ok || !opt.IsOptional() {
				ready = false
			}
		}
		results[check.Name()] = result
	}

	status := http.StatusOK
	state := "ok"
	if !ready {
		status = http.StatusServiceUnavailable
		state = "degraded"
	}
	c.JSON(status, gin.H{"status": state, "checks": results})
}

// Register 把两个探针挂到 engine 上；它们不经过鉴权和业务中间件。
func (h *Handler) Register(engine *gin.Engine) {
	engine.GET("/healthz", h.Live)
	engine.HEAD("/healthz", h.Live)
	engine.GET("/readyz", h.Ready)
}
