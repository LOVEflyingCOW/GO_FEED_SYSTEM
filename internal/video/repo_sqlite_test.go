package video_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestVideoRepository_FindLatestPaginates(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	ctx := context.Background()
	acc := db.CreateAccount("alice", "hash")

	base := time.Now().Add(-time.Hour)
	for i := 1; i <= 5; i++ {
		v := &video.Video{
			AccountID: acc.ID, Username: "alice", Title: fmt.Sprintf("v%d", i),
			VideoPath: "v.mp4", CoverPath: "c.jpg", Visibility: video.VisibilityPublic,
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		}
		assert.NoError(t, db.Video.CreateVideo(ctx, v))
	}
	// 非公开视频不进入最新流
	hidden := &video.Video{
		AccountID: acc.ID, Username: "alice", Title: "hidden",
		VideoPath: "v.mp4", CoverPath: "c.jpg", Visibility: video.VisibilityPrivate,
		CreatedAt: base.Add(time.Minute),
	}
	assert.NoError(t, db.Video.CreateVideo(ctx, hidden))

	ids := func(list []*video.Video) []uint {
		out := make([]uint, 0, len(list))
		for _, v := range list {
			out = append(out, v.ID)
		}
		return out
	}

	page1, err := db.Video.FindLatest(ctx, 2, 0)
	assert.NoError(t, err)
	page2, err := db.Video.FindLatest(ctx, 2, 2)
	assert.NoError(t, err)
	page3, err := db.Video.FindLatest(ctx, 2, 4)
	assert.NoError(t, err)

	assert.Equal(t, []uint{5, 4}, ids(page1))
	assert.Equal(t, []uint{3, 2}, ids(page2))
	assert.Equal(t, []uint{1}, ids(page3))

	beyond, err := db.Video.FindLatest(ctx, 2, 100)
	assert.NoError(t, err)
	assert.Empty(t, beyond)

	// 负数 offset 当作 0
	neg, err := db.Video.FindLatest(ctx, 2, -3)
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4}, ids(neg))
}

// 删除视频时，它的点赞、评论和相关的视频消息要在同一事务里一起消失；其他视频的数据不受影响。
func TestVideoRepository_DeleteVideoRemovesRelatedRows(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	if err := db.DB.AutoMigrate(&message.Message{}); err != nil {
		t.Fatalf("migrate messages: %v", err)
	}
	ctx := context.Background()
	author := db.CreateAccount("author", "hash")
	fan := db.CreateAccount("fan", "hash")
	victim := db.CreateVideo(author.ID, "victim")
	keeper := db.CreateVideo(author.ID, "keeper")

	for _, v := range []*video.Video{victim, keeper} {
		_, err := db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: fan.ID, VideoID: v.ID})
		assert.NoError(t, err)
		assert.NoError(t, db.Comment.CreateCommentAndCount(ctx, &comment.Comment{AccountID: fan.ID, VideoID: v.ID, Content: "nice"}))
	}
	assert.NoError(t, db.DB.Create(&message.Message{
		SenderID: author.ID, ReceiverID: fan.ID, Type: message.MessageTypeVideoMention, Content: "@fan look", VideoID: victim.ID,
	}).Error)
	assert.NoError(t, db.DB.Create(&message.Message{
		SenderID: author.ID, ReceiverID: fan.ID, Type: message.MessageTypeText, Content: "plain chat",
	}).Error)

	assert.NoError(t, db.Video.DeleteVideo(ctx, victim.ID))

	_, err := db.Video.FindByID(ctx, victim.ID)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	likesOnVictim, err := db.Like.CountByVideoID(ctx, victim.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(0), likesOnVictim)
	likesOnKeeper, err := db.Like.CountByVideoID(ctx, keeper.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), likesOnKeeper)

	_, commentsOnVictim, err := db.Comment.FindByVideoID(ctx, victim.ID, 1, 10)
	assert.NoError(t, err)
	assert.Equal(t, int64(0), commentsOnVictim)
	_, commentsOnKeeper, err := db.Comment.FindByVideoID(ctx, keeper.ID, 1, 10)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), commentsOnKeeper)

	var mentions int64
	assert.NoError(t, db.DB.Model(&message.Message{}).
		Where("type = ? AND video_id = ?", message.MessageTypeVideoMention, victim.ID).Count(&mentions).Error)
	assert.Equal(t, int64(0), mentions)

	var chats int64
	assert.NoError(t, db.DB.Model(&message.Message{}).Where("type = ?", message.MessageTypeText).Count(&chats).Error)
	assert.Equal(t, int64(1), chats, "ordinary chat messages must not be touched")

	err = db.Video.DeleteVideo(ctx, 99999)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
