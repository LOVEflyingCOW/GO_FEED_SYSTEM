package like_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/pkg/testhelper"
)

// 仓库层依靠唯一索引判断是否真的插入：第一次 true，重复 false。
func TestLikeRepository_CreateLikeReportsInsert(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	ctx := context.Background()
	acc := db.CreateAccount("alice", "hash")
	v := db.CreateVideo(acc.ID, "v")

	first, err := db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: acc.ID, VideoID: v.ID})
	assert.NoError(t, err)
	assert.True(t, first, "first like must be inserted")

	second, err := db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: acc.ID, VideoID: v.ID})
	assert.NoError(t, err)
	assert.False(t, second, "duplicate like must not be inserted")

	count, err := db.Like.CountByVideoID(ctx, v.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), count)
}

// 点赞记录和视频计数在同一个事务里：插入成功计数加一，重复点赞不加；删除后减一且不会减成负数。
func TestLikeRepository_CountersFollowRows(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	ctx := context.Background()
	acc := db.CreateAccount("alice", "hash")
	v := db.CreateVideo(acc.ID, "v")

	readCount := func() int64 {
		stored, err := db.Video.FindByID(ctx, v.ID)
		assert.NoError(t, err)
		return stored.LikeCount
	}

	_, err := db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: acc.ID, VideoID: v.ID})
	assert.NoError(t, err)
	assert.Equal(t, int64(1), readCount())

	_, err = db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: acc.ID, VideoID: v.ID})
	assert.NoError(t, err)
	assert.Equal(t, int64(1), readCount(), "duplicate like must not bump the counter")

	deleted, err := db.Like.DeleteLikeAndCount(ctx, acc.ID, v.ID)
	assert.NoError(t, err)
	assert.True(t, deleted)
	assert.Equal(t, int64(0), readCount())

	deleted, err = db.Like.DeleteLikeAndCount(ctx, acc.ID, v.ID)
	assert.NoError(t, err)
	assert.False(t, deleted, "nothing left to delete")
	assert.Equal(t, int64(0), readCount(), "counter must not go negative")
}

// 没有 Redis 锁时（cache 为 nil），同一用户的并发点赞也只能落一条记录、计数只加一次。
// 依靠 (account_id, video_id) 唯一索引和事务里的计数，而不是“先查后插”。
func TestLikeVideo_ConcurrentRequestsCountOnce(t *testing.T) {
	// 并发需要多个连接共享同一份数据：内存库每个连接各一份，这里用临时文件库并设置忙等待
	db := testhelper.NewTestDB(filepath.Join(t.TempDir(), "like.db") + "?_busy_timeout=5000&_journal_mode=WAL")
	defer db.Cleanup()
	ctx := context.Background()
	author := db.CreateAccount("author", "hash")
	v := db.CreateVideo(author.ID, "v")
	svc := like.NewLikeService(db.Like, db.Video, nil)

	const requests = 50
	var wg sync.WaitGroup
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.LikeVideo(ctx, 42, v.ID)
		}()
	}
	wg.Wait()

	likes, total, err := db.Like.FindByAccountID(ctx, 42, 0, 100)
	assert.NoError(t, err)
	assert.Len(t, likes, 1)
	assert.Equal(t, int64(1), total)

	stored, err := db.Video.FindByID(ctx, v.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), stored.LikeCount)
}

// 已经点过赞时重复请求不改变计数，并且仍然返回当前点赞数；取消不存在的点赞返回 ErrLikeNotFound，
// 而消息队列路径（PersistUnlike）把这种情况当成成功。
func TestLikeVideo_RepeatedRequestKeepsCount(t *testing.T) {
	db := testhelper.NewTestDB()
	defer db.Cleanup()
	ctx := context.Background()
	author := db.CreateAccount("author", "hash")
	v := db.CreateVideo(author.ID, "v")
	svc := like.NewLikeService(db.Like, db.Video, nil)

	for i := 0; i < 3; i++ {
		resp, err := svc.LikeVideo(ctx, 7, v.ID)
		assert.NoError(t, err)
		assert.True(t, resp.IsLiked)
	}
	stored, _ := db.Video.FindByID(ctx, v.ID)
	assert.Equal(t, int64(1), stored.LikeCount)

	assert.NoError(t, svc.PersistUnlike(ctx, 7, v.ID))
	assert.NoError(t, svc.PersistUnlike(ctx, 7, v.ID), "repeated unlike via the queue path is a no-op")
	_, err := svc.UnlikeVideo(ctx, 7, v.ID)
	assert.ErrorIs(t, err, apierror.ErrLikeNotFound)
	stored, _ = db.Video.FindByID(ctx, v.ID)
	assert.Equal(t, int64(0), stored.LikeCount)
}
