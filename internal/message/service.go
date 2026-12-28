package message

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/sse"

	"gorm.io/gorm"
)

type MessageService struct {
	messageRepository *MessageRepository
	accountRepository *account.AccountRepository
	sseHub            *sse.Hub
}

func NewMessageService(messageRepository *MessageRepository, accountRepository *account.AccountRepository, sseHub *sse.Hub) *MessageService {
	return &MessageService{
		messageRepository: messageRepository,
		accountRepository: accountRepository,
		sseHub:            sseHub,
	}
}

// MaxContentLength 是单条私信的字符上限
const MaxContentLength = 1000

// validateContent 校验私信内容：不能为空白，且不超过长度上限
func validateContent(content string) error {
	if strings.TrimSpace(content) == "" {
		return apierror.ErrContentRequired
	}
	if utf8.RuneCountInString(content) > MaxContentLength {
		return apierror.ErrContentTooLong
	}
	return nil
}

func (ms *MessageService) SendMessage(ctx context.Context, senderID, receiverID uint, content string) (*SendMessageResponse, error) {
	if err := validateContent(content); err != nil {
		return nil, err
	}

	if senderID == receiverID {
		return nil, apierror.ErrCannotMessageSelf
	}

	_, err := ms.accountRepository.FindByID(ctx, receiverID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrReceiverNotFound
		}
		return nil, err
	}

	message := &Message{
		SenderID:   senderID,
		ReceiverID: receiverID,
		Content:    content,
		IsRead:     false,
	}

	if err := ms.messageRepository.SendMessage(ctx, message); err != nil {
		return nil, err
	}

	sender, err := ms.accountRepository.FindByID(ctx, senderID)
	if err != nil {
		return nil, err
	}

	// 通过 SSE Hub 向接收方发送实时通知
	if ms.sseHub != nil {
		ms.sseHub.SendTo(receiverID, map[string]interface{}{
			"type":    "message",
			"from_id": senderID,
			"from":    sender.Username,
			"content": content,
		})
	}

	return &SendMessageResponse{
		ID:         message.ID,
		SenderID:   message.SenderID,
		SenderName: sender.Username,
		ReceiverID: message.ReceiverID,
		Content:    message.Content,
		CreatedAt:  message.CreatedAt,
	}, nil
}

func (ms *MessageService) GetMessages(ctx context.Context, accountID, otherID uint, page, limit int) ([]MessageResponse, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}

	messages, total, err := ms.messageRepository.GetMessages(ctx, accountID, otherID, page, limit)
	if err != nil {
		return nil, 0, err
	}

	err = ms.messageRepository.MarkAsRead(ctx, accountID, otherID)
	if err != nil {
	}

	if len(messages) == 0 {
		return []MessageResponse{}, total, nil
	}

	senderIDs := make([]uint, 0, len(messages))
	senderIDMap := make(map[uint]bool)
	for _, m := range messages {
		if !senderIDMap[m.SenderID] {
			senderIDMap[m.SenderID] = true
			senderIDs = append(senderIDs, m.SenderID)
		}
	}

	senders, err := ms.accountRepository.FindByIDs(ctx, senderIDs)
	if err != nil {
		return nil, 0, err
	}

	senderMap := make(map[uint]*account.Account)
	for _, s := range senders {
		senderMap[s.ID] = s
	}

	response := make([]MessageResponse, 0, len(messages))
	for _, m := range messages {
		sender, exists := senderMap[m.SenderID]
		if !exists {
			continue
		}
		response = append(response, MessageResponse{
			ID:         m.ID,
			SenderID:   m.SenderID,
			SenderName: sender.Username,
			Content:    m.Content,
			IsRead:     m.IsRead,
			CreatedAt:  m.CreatedAt,
		})
	}

	return response, total, nil
}

func (ms *MessageService) GetConversations(ctx context.Context, accountID uint) ([]Conversation, error) {
	conversations, err := ms.messageRepository.GetConversations(ctx, accountID)
	if err != nil {
		return nil, err
	}

	if len(conversations) == 0 {
		return conversations, nil
	}

	// 收集所有用户ID
	userIDs := make([]uint, 0, len(conversations))
	userIDMap := make(map[uint]bool)
	for _, c := range conversations {
		if !userIDMap[c.UserID] {
			userIDMap[c.UserID] = true
			userIDs = append(userIDs, c.UserID)
		}
	}

	// 批量查询用户信息
	users, err := ms.accountRepository.FindByIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}

	// 构建用户映射
	userMap := make(map[uint]*account.Account)
	for _, u := range users {
		userMap[u.ID] = u
	}

	// 填充用户名和头像
	for i := range conversations {
		user, exists := userMap[conversations[i].UserID]
		if exists {
			conversations[i].Username = user.Username
			conversations[i].AvatarURL = user.AvatarURL
		} else {
			conversations[i].Username = "未知用户"
			conversations[i].AvatarURL = ""
		}
	}

	return conversations, nil
}

func (ms *MessageService) CountUnread(ctx context.Context, accountID uint) (int64, error) {
	return ms.messageRepository.CountUnread(ctx, accountID)
}

func (ms *MessageService) GetVideoMessages(ctx context.Context, accountID uint, page, limit int) ([]VideoMessageResponse, int64, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}

	messages, total, err := ms.messageRepository.GetVideoMessages(ctx, accountID, page, limit)
	if err != nil {
		return nil, 0, 0, err
	}

	unread, err := ms.messageRepository.CountUnreadVideoMessages(ctx, accountID)
	if err != nil {
		return nil, 0, 0, err
	}

	if len(messages) == 0 {
		return []VideoMessageResponse{}, total, unread, nil
	}

	senderIDs := make([]uint, 0, len(messages))
	senderIDMap := make(map[uint]bool)
	for _, m := range messages {
		if !senderIDMap[m.SenderID] {
			senderIDMap[m.SenderID] = true
			senderIDs = append(senderIDs, m.SenderID)
		}
	}

	senders, err := ms.accountRepository.FindByIDs(ctx, senderIDs)
	if err != nil {
		return nil, 0, 0, err
	}

	senderMap := make(map[uint]*account.Account)
	for _, s := range senders {
		senderMap[s.ID] = s
	}

	response := make([]VideoMessageResponse, 0, len(messages))
	for _, m := range messages {
		sender, exists := senderMap[m.SenderID]
		if !exists {
			continue
		}
		response = append(response, VideoMessageResponse{
			ID:         m.ID,
			SenderID:   m.SenderID,
			SenderName: sender.Username,
			VideoID:    m.VideoID,
			CommentID:  m.CommentID,
			Content:    m.Content,
			Title:      m.Title,
			CoverURL:   m.CoverURL,
			IsRead:     m.IsRead,
			CreatedAt:  m.CreatedAt,
		})
	}

	return response, total, unread, nil
}

func (ms *MessageService) MarkVideoMessageAsRead(ctx context.Context, accountID, messageID uint) error {
	return ms.messageRepository.MarkVideoMessageAsRead(ctx, accountID, messageID)
}
