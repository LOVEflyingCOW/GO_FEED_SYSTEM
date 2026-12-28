package like

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

// 没有 Redis 锁时（cache 为 nil），同一用户的并发点赞也只能落一条记录、计数只加一次。
// 以前靠“先查后插”，并发请求会各自插入成功并把点赞数刷高。
func TestLikeVideo_ConcurrentRequestsCountOnce(t *testing.T) {
	svc, likeRepo, videoRepo := newTestLikeService()
	ctx := context.Background()
	target, err := videoRepo.FindByID(ctx, 1)
	assert.NoError(t, err)

	const requests = 50
	var wg sync.WaitGroup
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.LikeVideo(ctx, 42, target.ID)
		}()
	}
	wg.Wait()

	likes, total, err := likeRepo.FindByAccountID(ctx, 42, 0, 100)
	assert.NoError(t, err)
	assert.Len(t, likes, 1)
	assert.Equal(t, int64(1), total)

	stored, err := videoRepo.FindByID(ctx, target.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(1), stored.LikeCount)
}

// 已经点过赞时重复请求不改变计数，并且仍然返回当前点赞数。
func TestLikeVideo_RepeatedRequestKeepsCount(t *testing.T) {
	svc, _, videoRepo := newTestLikeService()
	ctx := context.Background()
	target, _ := videoRepo.FindByID(ctx, 1)

	first, err := svc.LikeVideo(ctx, 7, target.ID)
	assert.NoError(t, err)
	assert.True(t, first.IsLiked)

	again, err := svc.LikeVideo(ctx, 7, target.ID)
	assert.NoError(t, err)
	assert.True(t, again.IsLiked)

	stored, _ := videoRepo.FindByID(ctx, target.ID)
	assert.Equal(t, int64(1), stored.LikeCount)
}
