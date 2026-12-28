package aichat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Handler 暴露对话式检索的流式接口 + 会话管理。
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

type streamRequest struct {
	ConversationID string `json:"conversation_id"`
	Question       string `json:"question"`
	Limit          int    `json:"limit"`
}

// Stream 通过 SSE 依次推送 meta / intent / cards / delta / done。
// 鉴权、参数校验与限流类检查必须在写响应头之前完成。
func (h *Handler) Stream(c *gin.Context) {
	var req streamRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}
	if strings.TrimSpace(req.Question) == "" {
		apierror.AbortWithError(c, fmt.Errorf("%w: question is required", apierror.ErrValidation))
		return
	}

	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrUnauthorized)
		return
	}

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	send := func(event string, payload any) error {
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, body); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	}

	ctx := c.Request.Context()
	err = h.service.Stream(ctx, Request{
		AccountID:      accountID,
		ConversationID: req.ConversationID,
		Question:       req.Question,
		Limit:          req.Limit,
	}, send)
	if err != nil {
		// 客户端主动断开时不写 error 事件，写也送不到
		if ctx.Err() != nil {
			return
		}
		_ = send("error", map[string]string{"message": "AI 暂时不可用，请稍后重试"})
	}
}

// ListConversations 返回当前用户的会话列表。
func (h *Handler) ListConversations(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrUnauthorized)
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	repo := h.service.convs
	if repo == nil {
		c.JSON(http.StatusOK, gin.H{"items": []any{}, "total": 0})
		return
	}

	convs, total, err := repo.ListConversations(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInternalServer)
		return
	}

	items := make([]gin.H, 0, len(convs))
	for _, conv := range convs {
		items = append(items, gin.H{
			"id":              conv.ID,
			"title":           conv.Title,
			"status":          conv.Status,
			"last_message_at": conv.LastMessageAt,
			"created_at":      conv.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// ListMessages 返回某个会话的消息历史。
func (h *Handler) ListMessages(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrUnauthorized)
		return
	}

	convID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}

	repo := h.service.convs
	if repo == nil {
		c.JSON(http.StatusOK, gin.H{"items": []any{}})
		return
	}

	// 确认会话归属
	if _, err := repo.GetConversation(c.Request.Context(), accountID, uint(convID)); err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	msgs, err := repo.ListMessages(c.Request.Context(), uint(convID), 0, limit)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInternalServer)
		return
	}

	items := make([]gin.H, 0, len(msgs))
	for _, msg := range msgs {
		items = append(items, gin.H{
			"id":         msg.ID,
			"role":       msg.Role,
			"content":    msg.Content,
			"intent":     msg.Intent,
			"created_at": msg.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// DeleteConversation 软删除会话。
func (h *Handler) DeleteConversation(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrUnauthorized)
		return
	}

	convID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}

	repo := h.service.convs
	if repo == nil {
		apierror.AbortWithError(c, gorm.ErrRecordNotFound)
		return
	}

	if err := repo.DeleteConversation(c.Request.Context(), accountID, uint(convID)); err != nil {
		apierror.AbortWithError(c, gorm.ErrRecordNotFound)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
