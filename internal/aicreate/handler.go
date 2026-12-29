package aicreate

import (
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

// Handler 暴露 AI 创作辅助接口；所有接口都只返回草稿，不直接发布内容。
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// SuggestDraft 在视频落库前根据表单内容生成标题 / 简介 / 标签建议。
func (h *Handler) SuggestDraft(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var input DraftInput
	if !middleware.BindJSON(c, &input) {
		return
	}

	result, err := h.service.SuggestDraft(c.Request.Context(), accountID, input)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// VideoDraft 为已上传视频生成草稿，仅视频所有者可用。
func (h *Handler) VideoDraft(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	videoID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}

	result, err := h.service.SuggestVideoDraft(c.Request.Context(), accountID, videoID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// CommentReply 为视频作者生成评论回复草稿，需作者确认后走现有评论接口发布。
func (h *Handler) CommentReply(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	commentID, ok := middleware.IDParam(c, "comment_id")
	if !ok {
		return
	}

	result, err := h.service.SuggestCommentReply(c.Request.Context(), accountID, commentID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
