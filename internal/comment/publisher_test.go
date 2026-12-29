package comment

import (
	"context"
	"errors"
	"sync"
	"testing"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/message"
	mqcomment "feedsystem_video_go/internal/mq/comment"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// user 按用户名取出夹具里的账号 ID。
func user(t *testing.T, repo *mockAccountRepo, username string) uint {
	t.Helper()
	acc, err := repo.FindByUsername(context.Background(), username)
	require.NoError(t, err)
	return acc.ID
}

// fakePublisher 记录投递到消息队列的评论事件，并按测试需要失败。
type fakePublisher struct {
	mu      sync.Mutex
	creates []mqcomment.CommentMessage
	deletes []mqcomment.CommentMessage
	err     bool
}

func (p *fakePublisher) PublishCreate(m mqcomment.CommentMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err {
		return errors.New("mq down")
	}
	p.creates = append(p.creates, m)
	return nil
}

func (p *fakePublisher) PublishDelete(m mqcomment.CommentMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err {
		return errors.New("mq down")
	}
	p.deletes = append(p.deletes, m)
	return nil
}

// 直接开一个内存 sqlite：testhelper 会反过来导入 comment 包，在这里用会形成循环。
func newMessageRepo(t *testing.T) *message.MessageRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&message.Message{}))
	return message.NewMessageRepository(db)
}

// 注入发布器后，创建评论会投递一条 create 事件，内容、回复目标和 @ 列表都带在消息里。
func TestCreateComment_PublishesEvent(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	pub := &fakePublisher{}
	svc.SetPublisher(pub)
	ctx := context.Background()

	bob := &account.Account{Username: "bob"}
	require.NoError(t, accountRepo.CreateAccount(ctx, bob))

	user1 := user(t, accountRepo, "user1")
	resp, err := svc.CreateComment(ctx, user1, 100, "hello @bob", 0)
	require.NoError(t, err)
	require.Len(t, pub.creates, 1)
	assert.Equal(t, resp.ID, pub.creates[0].ID)
	assert.Equal(t, user1, pub.creates[0].AccountID)
	assert.Equal(t, uint(100), pub.creates[0].VideoID)
	assert.Equal(t, "hello @bob", pub.creates[0].Content)
	assert.Equal(t, "bob", pub.creates[0].Mentioned)

	// 投递失败不影响评论创建本身：评论已经落库，只是实时通知会丢
	pub.err = true
	_, err = svc.CreateComment(ctx, user1, 100, "second", 0)
	assert.NoError(t, err)
	assert.Len(t, pub.creates, 1)
}

// 删除评论投递 delete 事件；不是作者不能删，也不会投递。
func TestDeleteComment_PublishesEvent(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	pub := &fakePublisher{}
	svc.SetPublisher(pub)
	ctx := context.Background()

	created, err := svc.CreateComment(ctx, user(t, accountRepo, "user1"), 100, "to be deleted", 0)
	require.NoError(t, err)
	assert.ErrorIs(t, svc.DeleteComment(ctx, created.ID, user(t, accountRepo, "user2")), apierror.ErrAccessDenied)
	assert.Empty(t, pub.deletes)

	require.NoError(t, svc.DeleteComment(ctx, created.ID, user(t, accountRepo, "user1")))
	require.Len(t, pub.deletes, 1)
	// Action 字段由真正的 MQ 实现在投递前填上，这里只验证把哪条评论交给了发布器
	assert.Equal(t, created.ID, pub.deletes[0].ID)
	assert.Equal(t, "to be deleted", pub.deletes[0].Content)
}

// 被 @ 的用户会收到一条视频消息（落在 messages 表里），@ 自己不生成。
func TestCreateComment_MentionMessages(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	msgRepo := newMessageRepo(t)
	svc.SetMessageRepository(msgRepo)
	ctx := context.Background()

	bob := &account.Account{Username: "bob"}
	require.NoError(t, accountRepo.CreateAccount(ctx, bob))

	// user1 评论并 @bob、@user1
	user1 := user(t, accountRepo, "user1")
	_, err := svc.CreateComment(ctx, user1, 100, "hi @bob and @user1", 0)
	require.NoError(t, err)

	inbox, total, err := msgRepo.GetVideoMessages(ctx, bob.ID, 1, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total, "only bob is mentioned besides the commenter himself")
	assert.Equal(t, message.MessageTypeVideoMention, inbox[0].Type)

	_, total, err = msgRepo.GetVideoMessages(ctx, user1, 1, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(0), total, "mentioning yourself does not create a message")
}

// 回复评论时 ReplyTo 带在消息里；跨视频的回复和不存在的父评论被拒绝。
func TestCreateComment_ReplyEvents(t *testing.T) {
	svc, _, accountRepo, videoRepo := newTestService()
	pub := &fakePublisher{}
	svc.SetPublisher(pub)
	ctx := context.Background()
	require.NoError(t, videoRepo.CreateVideo(ctx, &video.Video{ID: 101, Title: "另一条视频"}))
	user1, user2 := user(t, accountRepo, "user1"), user(t, accountRepo, "user2")

	root, err := svc.CreateComment(ctx, user1, 100, "root", 0)
	require.NoError(t, err)
	reply, err := svc.CreateComment(ctx, user2, 100, "reply", root.ID)
	require.NoError(t, err)
	assert.Equal(t, root.ID, reply.ReplyTo)
	assert.Equal(t, root.ID, pub.creates[1].ReplyTo)

	_, err = svc.CreateComment(ctx, user2, 101, "cross video", root.ID)
	assert.ErrorIs(t, err, apierror.ErrReplyVideoMismatch)
	_, err = svc.CreateComment(ctx, user2, 100, "ghost parent", 9999)
	assert.ErrorIs(t, err, apierror.ErrReplyToNotFound)
}
