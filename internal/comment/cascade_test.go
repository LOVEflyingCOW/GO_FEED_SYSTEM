package comment_test

import (
	"context"
	"testing"

	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/pkg/testhelper"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

// 删除评论要连同它下面的整条回复链一起删，并且不影响同一视频下的其他评论。
func TestCommentRepository_DeleteCommentCascades(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	ctx := context.Background()
	acc := db.CreateAccount("alice", "hash")
	v := db.CreateVideo(acc.ID, "v")

	mk := func(content string, replyTo uint) *comment.Comment {
		c := &comment.Comment{AccountID: acc.ID, VideoID: v.ID, Content: content, ReplyTo: replyTo}
		if err := db.Comment.CreateCommentAndCount(ctx, c); err != nil {
			t.Fatalf("CreateComment() err = %v", err)
		}
		return c
	}
	root := mk("root", 0)
	child := mk("child", root.ID)
	mk("grandchild", child.ID)
	sibling := mk("sibling", 0)

	deleted, err := db.Comment.DeleteComment(ctx, root.ID)
	assert.NoError(t, err)
	assert.Equal(t, 3, deleted, "root + child + grandchild")

	_, total, err := db.Comment.FindByVideoID(ctx, v.ID, 1, 50)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), total, "only the sibling survives")
	for _, gone := range []uint{root.ID, child.ID} {
		_, err := db.Comment.FindByID(ctx, gone)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	}
	_, err = db.Comment.FindByID(ctx, sibling.ID)
	assert.NoError(t, err)

	// 不存在的评论
	_, err = db.Comment.DeleteComment(ctx, 99999)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
