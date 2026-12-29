package aiprofile

import (
	"encoding/json"
	"fmt"
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

// Handler 暴露行为上报与画像清空接口；画像本身不直接对外展示。
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

type recordRequest struct {
	Events []EventInput `json:"events" binding:"required,min=1,max=50"`
}

// RecordEvents 批量上报曝光 / 播放 / 完播 / 点赞 / 评论 / 不喜欢。
func (h *Handler) RecordEvents(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req recordRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	result, err := h.service.Record(c.Request.Context(), accountID, req.Events)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// Get 返回当前账号的画像快照，供用户查看个性化依据。
func (h *Handler) Get(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	profile, err := h.service.GetProfile(c.Request.Context(), accountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"long_term":  profile.LongTerm,
		"avoid":      profile.Avoid,
		"summary":    profile.Summary,
		"version":    profile.Version,
		"has_vector": len(profile.Vector) > 0,
		"vector_dim": len(profile.Vector),
	})
}

// Clear 删除当前账号的行为事件与画像，立即生效。
func (h *Handler) Clear(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	if err := h.service.Clear(c.Request.Context(), accountID); err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"cleared": true})
}

// Export 以 NDJSON 导出最近 days 天的原始行为事件，供离线训练与反馈分析。
func (h *Handler) Export(c *gin.Context) {
	days := daysQuery(c)
	limit := exportLimitQuery(c)

	events, err := h.service.ExportEvents(c.Request.Context(), days, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.Header("Content-Type", "application/x-ndjson")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"profile_events_%dd.ndjson\"", days))
	c.Status(http.StatusOK)
	encoder := json.NewEncoder(c.Writer)
	for i := range events {
		if err := encoder.Encode(events[i]); err != nil {
			return
		}
	}
}

// Stats 返回最近 days 天的行为与画像汇总，仅管理端访问。
func (h *Handler) Stats(c *gin.Context) {
	days := daysQuery(c)

	report, err := h.service.Stats(c.Request.Context(), days)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, report)
}

// VariantStats 返回最近 days 天按实验分组拆分的指标报表，仅管理端访问。
func (h *Handler) VariantStats(c *gin.Context) {
	days := daysQuery(c)

	reports, err := h.service.VariantStats(c.Request.Context(), days)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"window_days": days, "variants": reports})
}

// AdminProfile 查看任意账号的画像快照与元信息，仅管理端访问。
func (h *Handler) AdminProfile(c *gin.Context) {
	accountID, ok := h.paramAccountID(c)
	if !ok {
		return
	}
	detail, err := h.service.AdminProfile(c.Request.Context(), accountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// RebuildProfile 立即重建指定账号的画像，用于排查“画像未刷新”问题。
func (h *Handler) RebuildProfile(c *gin.Context) {
	accountID, ok := h.paramAccountID(c)
	if !ok {
		return
	}
	profile, err := h.service.BuildProfile(c.Request.Context(), accountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, profile)
}

func (h *Handler) paramAccountID(c *gin.Context) (uint, bool) {
	return middleware.IDParam(c, "account_id")
}

// daysQuery 读取统计窗口天数，默认 7 天，最长 90 天。
func daysQuery(c *gin.Context) int {
	days := middleware.IntQuery(c, "days", 7)
	if days <= 0 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	return days
}

// exportLimitQuery 读取导出条数上限，默认 10000。
func exportLimitQuery(c *gin.Context) int {
	limit := middleware.IntQuery(c, "limit", 10000)
	if limit <= 0 {
		limit = 10000
	}
	return limit
}
