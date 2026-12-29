package comment_test

import (
	"context"
	"testing"

	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

// 评论记录和视频评论数在同一个事务里：新增加一，删除连同回复一起按条数递减，且不会减成负数。
func TestCommentRepository_CountersFollowRows(t *testing.T) {
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	ctx := context.Background()
	author := db.CreateAccount("author", "hash")
	commenter := db.CreateAccount("commenter", "hash")
	v := db.CreateVideo(author.ID, "v")

	readCount := func() int64 {
		stored, err := db.Video.FindByID(ctx, v.ID)
		assert.NoError(t, err)
		return stored.CommentCount
	}

	root := &comment.Comment{AccountID: commenter.ID, VideoID: v.ID, Content: "root"}
	assert.NoError(t, db.Comment.CreateCommentAndCount(ctx, root))
	assert.Equal(t, int64(1), readCount())

	for i := 0; i < 3; i++ {
		reply := &comment.Comment{AccountID: commenter.ID, VideoID: v.ID, Content: "reply", ReplyTo: root.ID}
		assert.NoError(t, db.Comment.CreateCommentAndCount(ctx, reply))
	}
	assert.Equal(t, int64(4), readCount())

	// 删除根评论：连带三条回复，计数减 4
	deleted, err := db.Comment.DeleteComment(ctx, root.ID)
	assert.NoError(t, err)
	assert.Equal(t, 4, deleted)
	assert.Equal(t, int64(0), readCount())

	count, err := db.Comment.CountByVideoID(ctx, v.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(0), count)

	// 不存在的评论
	_, err = db.Comment.DeleteComment(ctx, 9999)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

// 计数被外部改坏成 0 时再删评论，计数不会变成负数。
func TestCommentRepository_DeleteNeverGoesNegative(t *testing.T) {
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	ctx := context.Background()
	author := db.CreateAccount("author", "hash")
	v := db.CreateVideo(author.ID, "v")
	c := &comment.Comment{AccountID: author.ID, VideoID: v.ID, Content: "x"}
	assert.NoError(t, db.Comment.CreateCommentAndCount(ctx, c))
	assert.NoError(t, db.DB.Model(&video.Video{}).Where("id = ?", v.ID).Update("comment_count", 0).Error)

	_, err := db.Comment.DeleteComment(ctx, c.ID)
	assert.NoError(t, err)
	stored, _ := db.Video.FindByID(ctx, v.ID)
	assert.Equal(t, int64(0), stored.CommentCount)
}
