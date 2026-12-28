package aichat

import (
	"time"

	"gorm.io/gorm"
)

// ChatConversation 是一次 AI 对话的会话容器，按账号隔离。
// 会话内的消息通过 ChatMessage 关联；last_message_at 用于排序最近会话。
type ChatConversation struct {
	ID            uint           `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	AccountID     uint           `gorm:"column:account_id;not null;index:idx_conv_account" json:"account_id"`
	Title         string         `gorm:"column:title;type:varchar(200);not null;default:''" json:"title"`
	Status        string         `gorm:"column:status;type:varchar(16);not null;default:'active';index:idx_conv_status" json:"status"` // active / archived / deleted
	LastMessageAt *time.Time     `gorm:"column:last_message_at;index" json:"last_message_at,omitempty"`
	CreatedAt     time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (ChatConversation) TableName() string { return "chat_conversations" }

// ChatMessage 是会话内的单条消息，role 区分用户输入与模型回复。
// Intent 记录本次对话的意图分类结果，便于后续路由与统计。
type ChatMessage struct {
	ID             uint           `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	ConversationID uint           `gorm:"column:conversation_id;not null;index:idx_msg_conv" json:"conversation_id"`
	Role           string         `gorm:"column:role;type:varchar(16);not null;index:idx_msg_role" json:"role"` // user / assistant
	Content        string         `gorm:"column:content;type:text;not null" json:"content"`
	Intent         string         `gorm:"column:intent;type:varchar(32);not null;default:''" json:"intent,omitempty"`
	Metadata       string         `gorm:"column:metadata;type:text" json:"-"` // JSON blob: citations, card IDs, etc.
	CreatedAt      time.Time      `gorm:"column:created_at;index" json:"created_at"`
	DeletedAt      gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (ChatMessage) TableName() string { return "chat_messages" }

const (
	ConversationStatusActive   = "active"
	ConversationStatusArchived = "archived"
	ConversationStatusDeleted  = "deleted"

	MessageRoleUser      = "user"
	MessageRoleAssistant = "assistant"
	MessageRoleSystem    = "system"
)

const (
	IntentUnknown     = "unknown"      // 未分类
	IntentRetrieval   = "retrieval"    // 视频检索（最常见）
	IntentFollowUp    = "follow_up"    // 追问上一个话题
	IntentCreator     = "creator"      // 问某个创作者/UP 主
	IntentGeneralChat = "general_chat" // 闲聊/非检索问题
)
