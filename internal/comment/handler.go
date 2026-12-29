package comment

import (
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

// CommentHandler 评论控制器，处理HTTP请求
type CommentHandler struct {
	commentService *CommentService
}

// NewCommentHandler 创建评论Handler实例
func NewCommentHandler(commentService *CommentService) *CommentHandler {
	return &CommentHandler{commentService: commentService}
}

// CreateComment 创建评论
// POST /api/comment/:video_id
func (h *CommentHandler) CreateComment(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	videoID, ok := middleware.IDParam(c, "video_id")
	if !ok {
		return
	}

	var req CreateCommentRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	resp, err := h.commentService.CreateComment(c.Request.Context(), accountID, videoID, req.Content, req.ReplyTo)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// DeleteComment 删除评论
// DELETE /api/comments/:comment_id
func (h *CommentHandler) DeleteComment(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	commentID, ok := middleware.IDParam(c, "comment_id")
	if !ok {
		return
	}

	err = h.commentService.DeleteComment(c.Request.Context(), commentID, accountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "comment deleted"})
}

// ListComments 获取评论列表
// GET /api/videos/:video_id/comments?page=1&limit=20
func (h *CommentHandler) ListComments(c *gin.Context) {
	videoID, ok := middleware.IDParam(c, "video_id")
	if !ok {
		return
	}

	page, limit := middleware.PageParams(c, 20, 100)

	resp, err := h.commentService.ListComments(c.Request.Context(), videoID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}
