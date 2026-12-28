package aichat

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// ConversationRepository 会话与消息的持久化层。
// 对上层暴露最小 API，避免 gorm 细节泄漏到 service。
type ConversationRepository interface {
	// UpsertConversation 按 ID 查找或创建；空 ID 时新建；已存在则更新 last_message_at。
	UpsertConversation(ctx context.Context, accountID uint, conversationID string, title string) (*ChatConversation, error)
	ListConversations(ctx context.Context, accountID uint, page, limit int) ([]*ChatConversation, int64, error)
	GetConversation(ctx context.Context, accountID, conversationID uint) (*ChatConversation, error)
	DeleteConversation(ctx context.Context, accountID, conversationID uint) error

	SaveMessage(ctx context.Context, msg *ChatMessage) error
	ListMessages(ctx context.Context, conversationID uint, beforeID uint, limit int) ([]*ChatMessage, error)
}

type conversationRepository struct {
	db *gorm.DB
}

func NewConversationRepository(db *gorm.DB) ConversationRepository {
	return &conversationRepository{db: db}
}

func (r *conversationRepository) UpsertConversation(ctx context.Context, accountID uint, conversationID string, title string) (*ChatConversation, error) {
	now := time.Now()
	conv := &ChatConversation{}

	if conversationID != "" {
		// 尝试用 ID 解析：约定 conversation_id 可以是数字字符串，也可以是业务生成的短 ID
		var id uint
		if _, err := time.Parse("2006-01-02", conversationID); err == nil {
			// 不是日期，可能是业务 ID
		}
		_ = id // 简化处理：如果 conversationID 是数字直接按 ID 找，否则总是新建
		// 兼容：如果传入的 conversationID 本身是数据库 ID，直接按主键
		if err := r.db.WithContext(ctx).First(conv, conversationID).Error; err == nil {
			if conv.AccountID != accountID {
				return nil, errors.New("conversation not found")
			}
			conv.LastMessageAt = &now
			conv.UpdatedAt = now
			if err := r.db.WithContext(ctx).Save(conv).Error; err != nil {
				return nil, err
			}
			return conv, nil
		}
		// 找不到就新建
	}

	conv = &ChatConversation{
		AccountID:     accountID,
		Title:         truncateTitle(title),
		Status:        ConversationStatusActive,
		LastMessageAt: &now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := r.db.WithContext(ctx).Create(conv).Error; err != nil {
		return nil, err
	}
	return conv, nil
}

func (r *conversationRepository) ListConversations(ctx context.Context, accountID uint, page, limit int) ([]*ChatConversation, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var total int64
	if err := r.db.WithContext(ctx).Model(&ChatConversation{}).
		Where("account_id = ? AND status != ?", accountID, ConversationStatusDeleted).
		Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var convs []*ChatConversation
	offset := (page - 1) * limit
	if err := r.db.WithContext(ctx).
		Where("account_id = ? AND status != ?", accountID, ConversationStatusDeleted).
		Order("COALESCE(last_message_at, created_at) DESC").
		Offset(offset).Limit(limit).
		Find(&convs).Error; err != nil {
		return nil, 0, err
	}
	return convs, total, nil
}

func (r *conversationRepository) GetConversation(ctx context.Context, accountID, conversationID uint) (*ChatConversation, error) {
	conv := &ChatConversation{}
	err := r.db.WithContext(ctx).
		Where("id = ? AND account_id = ? AND status != ?", conversationID, accountID, ConversationStatusDeleted).
		First(conv).Error
	if err != nil {
		return nil, err
	}
	return conv, nil
}

func (r *conversationRepository) DeleteConversation(ctx context.Context, accountID, conversationID uint) error {
	result := r.db.WithContext(ctx).Model(&ChatConversation{}).
		Where("id = ? AND account_id = ?", conversationID, accountID).
		Update("status", ConversationStatusDeleted)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("conversation not found")
	}
	return nil
}

func (r *conversationRepository) SaveMessage(ctx context.Context, msg *ChatMessage) error {
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now()
	}
	return r.db.WithContext(ctx).Create(msg).Error
}

// ListMessages 按 created_at ASC 返回消息；beforeID 非零时返回该 ID 之前的 limit 条
func (r *conversationRepository) ListMessages(ctx context.Context, conversationID uint, beforeID uint, limit int) ([]*ChatMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var msgs []*ChatMessage
	q := r.db.WithContext(ctx).Where("conversation_id = ?", conversationID)
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	if err := q.Order("id ASC").Limit(limit).Find(&msgs).Error; err != nil {
		return nil, err
	}
	return msgs, nil
}

func truncateTitle(s string) string {
	runes := []rune(s)
	if len(runes) > 100 {
		return string(runes[:100])
	}
	return s
}
