package aimetrics

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Governance 汇总当前 AI 能力的开关与硬性约束，供运维一眼确认线上策略。
type Governance struct {
	Provider                string `json:"provider"`
	ChatModel               string `json:"chat_model"`
	MaxRetries              int    `json:"max_retries"`
	MaxConcurrent           int    `json:"max_concurrent"`
	ChatTimeoutMS           int    `json:"chat_timeout_ms"`
	StreamTimeoutMS         int    `json:"stream_timeout_ms"`
	AnalysisTimeoutMS       int    `json:"analysis_timeout_ms"`
	CircuitFailureThreshold int    `json:"circuit_failure_threshold"`
	CircuitCooldown         string `json:"circuit_cooldown"`
	MaxAnalyzeAttempts      int    `json:"max_analyze_attempts"`
	DeadLetterQueue         string `json:"dead_letter_queue"`
	RerankEnabled           bool   `json:"rerank_enabled"`
	RerankTimeoutMS         int    `json:"rerank_timeout_ms"`
	MinCandidates           int    `json:"min_candidates"`
	MaxCandidates           int    `json:"max_candidates"`
	ProfileRefreshThreshold int    `json:"profile_refresh_threshold"`
	ProfileRefreshInterval  string `json:"profile_refresh_interval"`
	ProfileLongTermWindow   string `json:"profile_long_term_window"`
	PromptVersion           string `json:"prompt_version"`
	ProfilePromptVersion    string `json:"profile_prompt_version"`
	// 多模态与成本核算配置：运维可直接核对实际生效值。
	KeyframeCount     int     `json:"keyframe_count"`
	CostCurrency      string  `json:"cost_currency"`
	DailyBudget       float64 `json:"daily_budget"`
	BudgetWarnPercent float64 `json:"budget_warn_percent"`
}

type Handler struct {
	registry   *Registry
	governance Governance
}

func NewHandler(registry *Registry, governance Governance) *Handler {
	if registry == nil {
		registry = NewRegistry()
	}
	return &Handler{registry: registry, governance: governance}
}

// Metrics 返回进程内指标与治理配置；仅管理端可访问。
func (h *Handler) Metrics(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"governance": h.governance,
		"metrics":    h.registry.Snapshot(),
	})
}

// Prometheus 输出标准文本格式，便于外部采集器直接抓取。
func (h *Handler) Prometheus(c *gin.Context) {
	c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	c.String(http.StatusOK, h.registry.Prometheus())
}
