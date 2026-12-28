package message_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/sse"
)

func newTestMessageRepo(t *testing.T) (*message.MessageRepository, *testhelper.TestDB) {
	t.Helper()
	db := testhelper.NewTestDB()
	if err := db.DB.AutoMigrate(&message.Message{}); err != nil {
		t.Fatalf("migrate messages: %v", err)
	}
	t.Cleanup(db.Cleanup)
	return message.NewMessageRepository(db.DB), db
}

// seedMessage 写入一条私信，时间由参数指定，便于断言会话排序。
func seedMessage(t *testing.T, repo *message.MessageRepository, from, to uint, content string, read bool, at time.Time) {
	t.Helper()
	msg := &message.Message{
		SenderID:   from,
		ReceiverID: to,
		Type:       message.MessageTypeText,
		Content:    content,
		IsRead:     read,
		CreatedAt:  at,
	}
	if err := repo.SendMessage(context.Background(), msg); err != nil {
		t.Fatalf("seed message: %v", err)
	}
}

// 会话列表：按最近一条消息倒序，取到的是真正最后一条的内容，未读数只算发给我的。
func TestGetConversations(t *testing.T) {
	repo, db := newTestMessageRepo(t)
	alice := db.CreateAccount("alice", "hash")
	bob := db.CreateAccount("bob", "hash")
	carol := db.CreateAccount("carol", "hash")

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	seedMessage(t, repo, alice.ID, bob.ID, "hi bob", true, base)
	seedMessage(t, repo, bob.ID, alice.ID, "hi alice", false, base.Add(time.Hour))
	seedMessage(t, repo, alice.ID, carol.ID, "hey carol", true, base.Add(2*time.Hour))
	seedMessage(t, repo, carol.ID, alice.ID, "yo alice", false, base.Add(3*time.Hour))
	seedMessage(t, repo, alice.ID, carol.ID, "see you", true, base.Add(4*time.Hour))
	// @提及产生的视频消息不进入会话列表
	mention := &message.Message{
		SenderID: bob.ID, ReceiverID: alice.ID, Type: message.MessageTypeVideoMention,
		Content: "@alice look", CreatedAt: base.Add(5 * time.Hour),
	}
	if err := repo.SendMessage(context.Background(), mention); err != nil {
		t.Fatalf("seed mention: %v", err)
	}

	convs, err := repo.GetConversations(context.Background(), alice.ID)
	if err != nil {
		t.Fatalf("GetConversations() err = %v", err)
	}
	if len(convs) != 2 {
		t.Fatalf("got %d conversations, want 2: %+v", len(convs), convs)
	}
	// 最近有消息的会话排前面
	if convs[0].UserID != carol.ID || convs[1].UserID != bob.ID {
		t.Fatalf("order = [%d %d], want [carol bob]", convs[0].UserID, convs[1].UserID)
	}
	if convs[0].LastMessage != "see you" || convs[0].UnreadCount != 1 {
		t.Fatalf("carol conversation = %+v, want last=\"see you\" unread=1", convs[0])
	}
	if convs[1].LastMessage != "hi alice" || convs[1].UnreadCount != 1 {
		t.Fatalf("bob conversation = %+v, want last=\"hi alice\" unread=1", convs[1])
	}
	if !convs[0].UpdatedAt.Equal(base.Add(4 * time.Hour)) {
		t.Fatalf("carol conversation updated_at = %v", convs[0].UpdatedAt)
	}

	// bob 只和 alice 有会话，最后一条是他自己发的，alice 发来的那条已读
	convs, err = repo.GetConversations(context.Background(), bob.ID)
	if err != nil {
		t.Fatalf("GetConversations(bob) err = %v", err)
	}
	if len(convs) != 1 || convs[0].UserID != alice.ID || convs[0].LastMessage != "hi alice" || convs[0].UnreadCount != 0 {
		t.Fatalf("bob conversations = %+v", convs)
	}

	// 没有任何会话时返回空切片，而不是 nil
	convs, err = repo.GetConversations(context.Background(), 999)
	if err != nil || convs == nil || len(convs) != 0 {
		t.Fatalf("empty account conversations = %#v, err = %v, want empty non-nil slice", convs, err)
	}
}

// service 层补全对方用户名和头像。
func TestGetConversations_FillsUserInfo(t *testing.T) {
	repo, db := newTestMessageRepo(t)
	alice := db.CreateAccount("alice", "hash")
	bob := db.CreateAccount("bob", "hash")
	seedMessage(t, repo, alice.ID, bob.ID, "hello", false, time.Now())

	svc := message.NewMessageService(repo, db.Account, sse.NewHub())
	convs, err := svc.GetConversations(context.Background(), alice.ID)
	if err != nil {
		t.Fatalf("GetConversations() err = %v", err)
	}
	if len(convs) != 1 || convs[0].Username != "bob" {
		t.Fatalf("conversations = %+v, want one conversation with bob", convs)
	}
}

func TestSendMessage_Validation(t *testing.T) {
	repo, db := newTestMessageRepo(t)
	alice := db.CreateAccount("alice", "hash")
	bob := db.CreateAccount("bob", "hash")

	svc := message.NewMessageService(repo, db.Account, sse.NewHub())

	cases := []struct {
		name     string
		receiver uint
		content  string
		wantErr  error
		wantCode int
	}{
		{"blank content", bob.ID, "   ", apierror.ErrContentRequired, 400},
		{"too long", bob.ID, strings.Repeat("字", message.MaxContentLength+1), apierror.ErrContentTooLong, 400},
		{"to yourself", alice.ID, "hi me", apierror.ErrCannotMessageSelf, 400},
		{"unknown receiver", 999, "hi", apierror.ErrReceiverNotFound, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.SendMessage(context.Background(), alice.ID, tc.receiver, tc.content)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("SendMessage() err = %v, want %v", err, tc.wantErr)
			}
			if got := apierror.ClassifyHTTPStatus(err); got != tc.wantCode {
				t.Fatalf("status = %d, want %d", got, tc.wantCode)
			}
		})
	}

	// 上限内的内容可以发送
	if _, err := svc.SendMessage(context.Background(), alice.ID, bob.ID, strings.Repeat("字", message.MaxContentLength)); err != nil {
		t.Fatalf("SendMessage() at the limit err = %v", err)
	}
}
