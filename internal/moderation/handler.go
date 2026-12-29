package moderation

import (
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

// Handler 审核模块控制器
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// SubmitReport 用户提交举报
// POST /api/v1/moderation/reports
func (h *Handler) SubmitReport(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req CreateReportRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	report, err := h.service.SubmitReport(c.Request.Context(), accountID, req.TargetType, req.TargetID, req.Reason)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, report)
}

// ListReports 管理员分页查询举报列表
// GET /api/v1/moderation/admin/reports?status=&page=1&limit=20
func (h *Handler) ListReports(c *gin.Context) {
	status := c.Query("status")
	page, limit := middleware.PageParams(c, 20, 100)

	resp, err := h.service.ListReports(c.Request.Context(), status, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ReviewReport 管理员处理举报
// PUT /api/v1/moderation/admin/reports/:id/review
func (h *Handler) ReviewReport(c *gin.Context) {
	handlerID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	reportID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}

	var req ReviewReportRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	report, err := h.service.ReviewReport(c.Request.Context(), handlerID, uint(reportID), req.Action, req.Result)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, report)
}

// ListRecords 管理员分页查询机器审核记录
// GET /api/v1/moderation/admin/records?page=1&limit=20
func (h *Handler) ListRecords(c *gin.Context) {
	page, limit := middleware.PageParams(c, 20, 100)

	resp, err := h.service.ListModerationRecords(c.Request.Context(), page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// Stats 审核概览统计
// GET /api/v1/moderation/admin/stats
func (h *Handler) Stats(c *gin.Context) {
	resp, err := h.service.Stats(c.Request.Context())
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}
