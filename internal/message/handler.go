package message

import (
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

type MessageHandler struct {
	messageService *MessageService
}

func NewMessageHandler(messageService *MessageService) *MessageHandler {
	return &MessageHandler{messageService: messageService}
}

func (h *MessageHandler) SendMessage(c *gin.Context) {
	senderID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req SendMessageRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	resp, err := h.messageService.SendMessage(c.Request.Context(), senderID, req.ReceiverID, req.Content)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *MessageHandler) GetMessages(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	otherID, ok := middleware.IDParam(c, "other_id")
	if !ok {
		return
	}

	page, limit := middleware.PageParams(c, 50, 100)

	messages, total, err := h.messageService.GetMessages(c.Request.Context(), accountID, uint(otherID), page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"messages": messages,
		"total":    total,
	})
}

func (h *MessageHandler) GetConversations(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	conversations, err := h.messageService.GetConversations(c.Request.Context(), accountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, conversations)
}

func (h *MessageHandler) GetVideoMessages(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	page, limit := middleware.PageParams(c, 50, 100)

	messages, total, unread, err := h.messageService.GetVideoMessages(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"messages":     messages,
		"total":        total,
		"unread_count": unread,
	})
}

func (h *MessageHandler) MarkVideoMessageAsRead(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	messageID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}

	if err := h.messageService.MarkVideoMessageAsRead(c.Request.Context(), accountID, uint(messageID)); err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
