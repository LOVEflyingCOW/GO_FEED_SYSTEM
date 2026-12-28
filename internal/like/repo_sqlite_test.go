package like_test

import (
	"context"
	"testing"

	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/pkg/testhelper"
	"github.com/stretchr/testify/assert"
)

// 仓库层依靠唯一索引判断是否真的插入：第一次 true，重复 false。
func TestLikeRepository_CreateLikeReportsInsert(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	ctx := context.Background()
	acc := db.CreateAccount("alice", "hash")
	v := db.CreateVideo(acc.ID, "v")

	first, err := db.Like.CreateLike(ctx, &like.Like{AccountID: acc.ID, VideoID: v.ID})
	assert.NoError(t, err)
	assert.True(t, first, "first like must be inserted")

	second, err := db.Like.CreateLike(ctx, &like.Like{AccountID: acc.ID, VideoID: v.ID})
	assert.NoError(t, err)
	assert.False(t, second, "duplicate like must not be inserted")

	count, err := db.Like.CountByVideoID(ctx, v.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), count)
}
