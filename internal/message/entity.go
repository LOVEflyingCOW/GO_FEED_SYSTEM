package message

import "time"

const (
	MessageTypeText         = "text"
	MessageTypeVideoMention = "video_mention"
)

type Message struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	SenderID   uint      `gorm:"column:from_id;index:idx_message_sender" json:"sender_id"`
	ReceiverID uint      `gorm:"column:to_id;index:idx_message_receiver" json:"receiver_id"`
	Type       string    `gorm:"type:varchar(32);default:text;index:idx_message_type" json:"type"`
	Content    string    `gorm:"type:text" json:"content"`
	VideoID    uint      `gorm:"index:idx_message_video" json:"video_id,omitempty"`
	CommentID  uint      `gorm:"index:idx_message_comment" json:"comment_id,omitempty"`
	Title      string    `gorm:"type:varchar(255)" json:"title,omitempty"`
	CoverURL   string    `gorm:"type:varchar(512)" json:"cover_url,omitempty"`
	IsRead     bool      `gorm:"index:idx_message_is_read" json:"is_read"`
	CreatedAt  time.Time `json:"created_at"`
}

type SendMessageRequest struct {
	ReceiverID uint   `json:"receiver_id" binding:"required"`
	Content    string `json:"content" binding:"required,max=1000"`
}

type SendMessageResponse struct {
	ID         uint      `json:"id"`
	SenderID   uint      `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	ReceiverID uint      `json:"receiver_id"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"created_at"`
}

type Conversation struct {
	UserID      uint      `json:"user_id"`
	Username    string    `json:"username"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	LastMessage string    `json:"last_message"`
	UnreadCount int64     `json:"unread_count"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type MessageResponse struct {
	ID         uint      `json:"id"`
	SenderID   uint      `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	Content    string    `json:"content"`
	IsRead     bool      `json:"is_read"`
	CreatedAt  time.Time `json:"created_at"`
}

type VideoMessageResponse struct {
	ID         uint      `json:"id"`
	SenderID   uint      `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	VideoID    uint      `json:"video_id"`
	CommentID  uint      `json:"comment_id,omitempty"`
	Content    string    `json:"content"`
	Title      string    `json:"title,omitempty"`
	CoverURL   string    `json:"cover_url,omitempty"`
	IsRead     bool      `json:"is_read"`
	CreatedAt  time.Time `json:"created_at"`
}
