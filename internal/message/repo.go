package message

import (
	"context"
	"sort"

	"gorm.io/gorm"
)

type MessageRepository struct {
	db *gorm.DB
}

func NewMessageRepository(db *gorm.DB) *MessageRepository {
	return &MessageRepository{db: db}
}

func (mr *MessageRepository) SendMessage(ctx context.Context, message *Message) error {
	return mr.db.WithContext(ctx).Create(message).Error
}

func (mr *MessageRepository) GetMessages(ctx context.Context, senderID, receiverID uint, page, limit int) ([]*Message, int64, error) {
	var messages []*Message
	var total int64

	offset := (page - 1) * limit

	err := mr.db.WithContext(ctx).Model(&Message{}).
		Where("(from_id = ? AND to_id = ?) OR (from_id = ? AND to_id = ?)",
			senderID, receiverID, receiverID, senderID).
		Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = mr.db.WithContext(ctx).
		Where("(from_id = ? AND to_id = ?) OR (from_id = ? AND to_id = ?)",
			senderID, receiverID, receiverID, senderID).
		Order("created_at ASC").
		Offset(offset).
		Limit(limit).
		Find(&messages).Error
	if err != nil {
		return nil, 0, err
	}

	return messages, total, nil
}

// GetConversations 返回账号的私信会话，按最近一条消息倒序。
// 分两步查询：先按对话对方聚合出最后一条消息的 ID 和未读数，再回表取这条消息的时间和内容。
// 聚合查询里只出现分组表达式和聚合函数，MySQL 8 默认的 only_full_group_by 下也能执行。
// @提及产生的视频消息不进入会话列表，它们有自己的列表和未读数。
func (mr *MessageRepository) GetConversations(ctx context.Context, accountID uint) ([]Conversation, error) {
	var rows []struct {
		PeerID      uint
		LastID      uint
		UnreadCount int64
	}
	err := mr.db.WithContext(ctx).Model(&Message{}).
		Select("CASE WHEN from_id = ? THEN to_id ELSE from_id END AS peer_id, "+
			"MAX(id) AS last_id, "+
			"SUM(CASE WHEN to_id = ? AND is_read = ? THEN 1 ELSE 0 END) AS unread_count",
			accountID, accountID, false).
		Where("(from_id = ? OR to_id = ?) AND type = ?", accountID, accountID, MessageTypeText).
		Group("peer_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []Conversation{}, nil
	}

	lastIDs := make([]uint, 0, len(rows))
	for _, r := range rows {
		lastIDs = append(lastIDs, r.LastID)
	}
	var lasts []Message
	if err := mr.db.WithContext(ctx).
		Where("id IN ?", lastIDs).
		Find(&lasts).Error; err != nil {
		return nil, err
	}
	lastByID := make(map[uint]Message, len(lasts))
	for _, m := range lasts {
		lastByID[m.ID] = m
	}

	conversations := make([]Conversation, 0, len(rows))
	unreadByPeer := make(map[uint]int64, len(rows))
	for _, r := range rows {
		last, ok := lastByID[r.LastID]
		if !ok {
			continue
		}
		unreadByPeer[r.PeerID] = r.UnreadCount
		conversations = append(conversations, Conversation{
			UserID:      r.PeerID,
			LastMessage: last.Content,
			UpdatedAt:   last.CreatedAt,
		})
	}

	// 按最后一条消息的时间倒序；同一条消息被删除时未读数仍然保留
	sort.SliceStable(conversations, func(i, j int) bool {
		return conversations[i].UpdatedAt.After(conversations[j].UpdatedAt)
	})
	for i := range conversations {
		conversations[i].UnreadCount = unreadByPeer[conversations[i].UserID]
	}
	return conversations, nil
}

func (mr *MessageRepository) MarkAsRead(ctx context.Context, receiverID, senderID uint) error {
	return mr.db.WithContext(ctx).Model(&Message{}).
		Where("to_id = ? AND from_id = ? AND is_read = false", receiverID, senderID).
		Update("is_read", true).Error
}

func (mr *MessageRepository) CountUnread(ctx context.Context, receiverID uint) (int64, error) {
	var count int64
	err := mr.db.WithContext(ctx).Model(&Message{}).
		Where("to_id = ? AND is_read = false", receiverID).
		Count(&count).Error
	return count, err
}

func (mr *MessageRepository) GetVideoMessages(ctx context.Context, receiverID uint, page, limit int) ([]*Message, int64, error) {
	var messages []*Message
	var total int64

	query := mr.db.WithContext(ctx).Model(&Message{}).
		Where("to_id = ? AND type = ?", receiverID, MessageTypeVideoMention)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := query.Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&messages).Error; err != nil {
		return nil, 0, err
	}

	return messages, total, nil
}

func (mr *MessageRepository) CountUnreadVideoMessages(ctx context.Context, receiverID uint) (int64, error) {
	var count int64
	err := mr.db.WithContext(ctx).Model(&Message{}).
		Where("to_id = ? AND type = ? AND is_read = false", receiverID, MessageTypeVideoMention).
		Count(&count).Error
	return count, err
}

func (mr *MessageRepository) MarkVideoMessageAsRead(ctx context.Context, receiverID, messageID uint) error {
	return mr.db.WithContext(ctx).Model(&Message{}).
		Where("id = ? AND to_id = ? AND type = ? AND is_read = false", messageID, receiverID, MessageTypeVideoMention).
		Update("is_read", true).Error
}
