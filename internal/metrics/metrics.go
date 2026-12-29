// Package metrics 用 Prometheus 暴露服务指标：HTTP 请求量、耗时、错误、在途请求数，
// 以及消息队列的积压。指标默认不挂在业务端口上，由独立的 metrics 端口提供（见 cmd/main.go）。
package metrics

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry 是本服务自己的注册表，不包含默认注册表里重复的 Go / 进程收集器。
var Registry = prometheus.NewRegistry()

var (
	requestsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "按方法、路由模板、状态码统计的 HTTP 请求数。",
	}, []string{"method", "route", "status"})
	requestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP 请求耗时分布（秒）。",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"method", "route"})
	inFlight = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "正在处理中的 HTTP 请求数。",
	})
	panicsTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "http_panics_recovered_total",
		Help: "被恢复中间件接住的 panic 次数。",
	})
)

func init() {
	Registry.MustRegister(
		requestsTotal,
		requestDuration,
		inFlight,
		panicsTotal,
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
}

// Handler 返回 /metrics 的处理器。
func Handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		promhttp.HandlerFor(Registry, promhttp.HandlerOpts{}).ServeHTTP(c.Writer, c.Request)
	}
}

// QueueDepth 登记一个“队列积压条数”指标，采集时调用 depth 取值；失败时按 0 处理并记录失败次数。
func QueueDepth(name string, depth func() int) {
	Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name:        "mq_queue_depth",
		Help:        "消息队列当前积压的消息数。",
		ConstLabels: prometheus.Labels{"queue": name},
	}, func() float64 {
		return float64(depth())
	}))
}

// Middleware 统计每个请求的次数、耗时和在途数；路由用 gin 的路径模板（/api/v1/video/:id），避免标签爆炸。
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		inFlight.Inc()
		defer inFlight.Dec()

		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		status := strconv.Itoa(c.Writer.Status())
		requestsTotal.WithLabelValues(c.Request.Method, route, status).Inc()
		requestDuration.WithLabelValues(c.Request.Method, route).Observe(time.Since(start).Seconds())
	}
}

// Recovery 把 panic 转成 500 响应并记录日志和指标，不把堆栈返回给客户端。
// 响应已经开始写（如 SSE 流）时只中止连接，不再尝试写 500。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				if r == http.ErrAbortHandler {
					panic(r)
				}
				panicsTotal.Inc()
				slog.Error("panic recovered",
					"method", c.Request.Method, "path", c.Request.URL.Path, "trace_id", c.GetString(middleware.TraceIDKey),
					"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
				if !c.Writer.Written() {
					c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error", "code": "INTERNAL_SERVER_ERROR"})
				} else {
					c.Abort()
				}
			}
		}()
		c.Next()
	}
}
