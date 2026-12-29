package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/like"
	mqcomment "feedsystem_video_go/internal/mq/comment"
	mqlike "feedsystem_video_go/internal/mq/like"
	mqpopularity "feedsystem_video_go/internal/mq/popularity"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/sse"

	"gorm.io/gorm"
)

// fakeNotifier 记录每个账号收到的通知。
type fakeNotifier struct {
	received map[uint][]sse.Notification
}

func newFakeNotifier() *fakeNotifier {
	return &fakeNotifier{received: make(map[uint][]sse.Notification)}
}

func (f *fakeNotifier) SendTo(accountID uint, msg interface{}) bool {
	if n, ok := msg.(sse.Notification); ok {
		f.received[accountID] = append(f.received[accountID], n)
	}
	return true
}

// fakeTargets 用固定映射回答作者查询。
type fakeTargets struct {
	videoAuthors   map[uint]uint
	commentAuthors map[uint]uint
}

func (f *fakeTargets) VideoAuthor(_ context.Context, videoID uint) (uint, error) {
	if id, ok := f.videoAuthors[videoID]; ok {
		return id, nil
	}
	return 0, gorm.ErrRecordNotFound
}

func (f *fakeTargets) CommentAuthor(_ context.Context, commentID uint) (uint, error) {
	if id, ok := f.commentAuthors[commentID]; ok {
		return id, nil
	}
	return 0, gorm.ErrRecordNotFound
}

// 评论通知只发给视频作者，不再向所有人广播。
func TestCommentWorker_NotifiesOnlyVideoAuthor(t *testing.T) {
	notifier := newFakeNotifier()
	targets := &fakeTargets{videoAuthors: map[uint]uint{10: 100}}
	cw := NewCommentWorker(notifier, nil, targets)

	err := cw.handle(context.Background(), commentMessage(1, 7, 10, 0, "nice video"))
	if err != nil {
		t.Fatalf("handle() err = %v", err)
	}
	if len(notifier.received[100]) != 1 {
		t.Fatalf("video author should get exactly one notification, got %d", len(notifier.received[100]))
	}
	if n := notifier.received[100][0]; n.Type != "comment" || n.FromID != 7 {
		t.Fatalf("unexpected notification %+v", n)
	}
	if len(notifier.received) != 1 {
		t.Fatalf("nobody else should be notified, got accounts %v", keys(notifier.received))
	}
}

// 回复评论时，被回复的作者也会收到通知；自己回复自己不发。
func TestCommentWorker_ReplyNotifiesParentAuthor(t *testing.T) {
	notifier := newFakeNotifier()
	targets := &fakeTargets{videoAuthors: map[uint]uint{10: 100}, commentAuthors: map[uint]uint{55: 200}}
	cw := NewCommentWorker(notifier, nil, targets)

	if err := cw.handle(context.Background(), commentMessage(2, 7, 10, 55, "agree")); err != nil {
		t.Fatalf("handle() err = %v", err)
	}
	if len(notifier.received[100]) != 1 || len(notifier.received[200]) != 1 {
		t.Fatalf("both the video author and the parent author should be notified: %v", notifier.received)
	}

	// 作者回复自己视频下的评论：只通知被回复的人（如果有），不通知自己
	notifier = newFakeNotifier()
	cw = NewCommentWorker(notifier, nil, targets)
	if err := cw.handle(context.Background(), commentMessage(3, 100, 10, 55, "thanks")); err != nil {
		t.Fatalf("handle() err = %v", err)
	}
	if _, self := notifier.received[100]; self {
		t.Fatal("commenting on your own video must not notify yourself")
	}
	if len(notifier.received[200]) != 1 {
		t.Fatal("the parent comment author should still be notified")
	}
}

// 删除评论、视频已删除、没有注入通知能力时都不发通知，也不报错。
func TestCommentWorker_SkipsQuietly(t *testing.T) {
	notifier := newFakeNotifier()
	targets := &fakeTargets{}
	cw := NewCommentWorker(notifier, nil, targets)

	del := commentMessage(4, 7, 10, 0, "gone")
	del.Action = "delete"
	if err := cw.handle(context.Background(), del); err != nil {
		t.Fatalf("delete: err = %v", err)
	}
	if err := cw.handle(context.Background(), commentMessage(5, 7, 999, 0, "on a deleted video")); err != nil {
		t.Fatalf("missing video: err = %v", err)
	}
	if len(notifier.received) != 0 {
		t.Fatalf("no notifications expected, got %v", notifier.received)
	}

	bare := NewCommentWorker(nil, nil, nil)
	if err := bare.handle(context.Background(), commentMessage(6, 7, 10, 0, "x")); err != nil {
		t.Fatalf("bare worker: err = %v", err)
	}
}

// 仓库故障要返回错误，让消息重试，而不是把通知悄悄丢掉。
func TestCommentWorker_PropagatesStoreErrors(t *testing.T) {
	targets := &failingTargets{}
	cw := NewCommentWorker(newFakeNotifier(), nil, targets)
	if err := cw.handle(context.Background(), commentMessage(1, 7, 10, 0, "x")); err == nil {
		t.Fatal("a database error must be reported so the message is retried")
	}
}

type failingTargets struct{}

func (failingTargets) VideoAuthor(context.Context, uint) (uint, error) {
	return 0, errors.New("db down")
}
func (failingTargets) CommentAuthor(context.Context, uint) (uint, error) {
	return 0, errors.New("db down")
}

// 真实仓库适配器：视频作者来自 videos.account_id，评论作者来自 comments.account_id。
func TestRepoCommentTargets(t *testing.T) {
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	ctx := context.Background()
	author := db.CreateAccount("author", "x")
	commenter := db.CreateAccount("commenter", "x")
	v := db.CreateVideo(author.ID, "v")
	c := &comment.Comment{AccountID: commenter.ID, VideoID: v.ID, Content: "hi"}
	if err := db.DB.Create(c).Error; err != nil {
		t.Fatalf("create comment: %v", err)
	}

	targets := NewRepoCommentTargets(db.Video, db.Comment)
	if id, err := targets.VideoAuthor(ctx, v.ID); err != nil || id != author.ID {
		t.Fatalf("VideoAuthor = %d, %v", id, err)
	}
	if id, err := targets.CommentAuthor(ctx, c.ID); err != nil || id != commenter.ID {
		t.Fatalf("CommentAuthor = %d, %v", id, err)
	}
	if _, err := targets.VideoAuthor(ctx, 9999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing video err = %v", err)
	}
	if _, err := targets.CommentAuthor(ctx, 9999); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing comment err = %v", err)
	}
}

func commentMessage(id, accountID, videoID, replyTo uint, content string) mqcomment.CommentMessage {
	return mqcomment.CommentMessage{ID: id, AccountID: accountID, VideoID: videoID, ReplyTo: replyTo, Content: content, Action: "create"}
}

func keys(m map[uint][]sse.Notification) []uint {
	out := make([]uint, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// fakeDeduper 记录第一次见到的事件。
type fakeDeduper struct {
	seen map[string]bool
	err  error
}

func (f *fakeDeduper) FirstSeen(_ context.Context, key string, _ time.Duration) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.seen[key] {
		return false, nil
	}
	f.seen[key] = true
	return true, nil
}

// countingCache 只记录 ZIncrBy 的调用，用来验证同一个事件只加分一次。
type countingCache struct {
	incr map[uint]float64
}

func (c *countingCache) Key(format string, args ...interface{}) string { return format }
func (c *countingCache) ZIncrBy(_ context.Context, _ string, member string, increment float64) error {
	var id uint
	for _, ch := range member {
		id = id*10 + uint(ch-'0')
	}
	c.incr[id] += increment
	return nil
}

// 同一个热度事件重复投递只算一次；没有 EventID 的老消息照常加分；去重存储故障时不丢事件。
func TestPopularityWorker_DeduplicatesByEventID(t *testing.T) {
	cache := &countingCache{incr: make(map[uint]float64)}
	pw := &PopularityWorker{cache: cache, deduper: &fakeDeduper{seen: make(map[string]bool)}}
	msg := mqpopularity.PopularityMessage{EventID: "evt-1", VideoID: 42, Action: "view", Score: 3}

	for i := 0; i < 3; i++ {
		if err := pw.handle(context.Background(), msg); err != nil {
			t.Fatalf("handle() #%d err = %v", i, err)
		}
	}
	if cache.incr[42] != 3 {
		t.Fatalf("score should be applied once, got %v", cache.incr[42])
	}

	// 不同事件各算一次
	msg.EventID = "evt-2"
	if err := pw.handle(context.Background(), msg); err != nil {
		t.Fatalf("handle() err = %v", err)
	}
	if cache.incr[42] != 6 {
		t.Fatalf("a different event should add its own score, got %v", cache.incr[42])
	}

	// 没有事件 ID 的消息（老版本发出的）无法去重，照常处理
	legacy := msg
	legacy.EventID = ""
	if err := pw.handle(context.Background(), legacy); err != nil {
		t.Fatalf("legacy handle() err = %v", err)
	}
	if cache.incr[42] != 9 {
		t.Fatalf("legacy message should be applied, got %v", cache.incr[42])
	}

	// 去重存储故障：宁可多算也不丢
	pw.deduper = &fakeDeduper{seen: make(map[string]bool), err: errors.New("redis down")}
	if err := pw.handle(context.Background(), msg); err != nil {
		t.Fatalf("dedupe failure handle() err = %v", err)
	}
	if cache.incr[42] != 12 {
		t.Fatalf("score should still be applied when dedupe is unavailable, got %v", cache.incr[42])
	}

	// 分数为 0 的事件不碰缓存
	zero := msg
	zero.Score = 0
	if err := pw.handle(context.Background(), zero); err != nil {
		t.Fatalf("zero handle() err = %v", err)
	}
	if cache.incr[42] != 12 {
		t.Fatalf("zero score must not change the counter, got %v", cache.incr[42])
	}
}

// 点赞消息重复投递：点赞只加一次，取消不存在的点赞也按成功处理，不会进死信。
func TestLikeWorker_HandleIsIdempotent(t *testing.T) {
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	ctx := context.Background()
	author := db.CreateAccount("author", "x")
	v := db.CreateVideo(author.ID, "v")

	lw := &LikeWorker{likeService: like.NewLikeService(db.Like, db.Video, nil)}

	for i := 0; i < 3; i++ {
		if err := lw.handle(ctx, likeMessage(7, v.ID, "like")); err != nil {
			t.Fatalf("like #%d err = %v", i, err)
		}
	}
	liked, _ := db.Like.CountByVideoID(ctx, v.ID)
	if liked != 1 {
		t.Fatalf("like should be counted once, got %d", liked)
	}

	if err := lw.handle(ctx, likeMessage(7, v.ID, "unlike")); err != nil {
		t.Fatalf("unlike err = %v", err)
	}
	if err := lw.handle(ctx, likeMessage(7, v.ID, "unlike")); err != nil {
		t.Fatalf("repeated unlike must succeed, got %v", err)
	}
	if liked, _ := db.Like.CountByVideoID(ctx, v.ID); liked != 0 {
		t.Fatalf("like should be removed, got %d", liked)
	}

	// 视频已删除时的点赞消息直接跳过，不重试
	if err := lw.handle(ctx, likeMessage(7, 9999, "like")); err != nil {
		t.Fatalf("like on a missing video err = %v", err)
	}
	if err := lw.handle(ctx, likeMessage(7, v.ID, "unknown-action")); err != nil {
		t.Fatalf("unknown action err = %v", err)
	}
}

func likeMessage(accountID, videoID uint, action string) mqlike.LikeMessage {
	return mqlike.LikeMessage{AccountID: accountID, VideoID: videoID, Action: action}
}
