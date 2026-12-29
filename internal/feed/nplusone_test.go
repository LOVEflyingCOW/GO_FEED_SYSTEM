package feed_test

import (
	"context"
	"fmt"
	"testing"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/feed"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 一页“最新”流的查询次数不随条数增长：作者、点赞状态、关注状态都是整页批量查询。
func TestGetFeed_LatestQueryCountDoesNotScaleWithRows(t *testing.T) {
	count := func(t *testing.T, rows int) int {
		t.Helper()
		db := testhelper.NewTestDB()
		t.Cleanup(db.Cleanup)
		ctx := context.Background()
		require.NoError(t, db.DB.AutoMigrate(&social.Follow{}))

		authors := make([]uint, 0, rows)
		for i := 0; i < rows; i++ {
			a := db.CreateAccount(fmt.Sprintf("author%d", i), "x")
			authors = append(authors, a.ID)
			v := db.CreateVideo(a.ID, fmt.Sprintf("v%d", i))
			// 每个视频一个点赞者，让点赞状态也要批量查
			fan := db.CreateAccount(fmt.Sprintf("fan%d", i), "x")
			_, err := db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: fan.ID, VideoID: v.ID})
			require.NoError(t, err)
		}
		viewer := db.CreateAccount("viewer", "x")
		require.NoError(t, db.Social.Follow(ctx, viewer.ID, authors[0]))

		counter := testhelper.NewQueryCounter()
		counted := counter.Session(db.DB)
		svc := feed.NewFeedService(
			video.NewVideoRepository(counted),
			account.NewAccountRepository(counted),
			like.NewLikeRepository(counted),
			social.NewSocialRepository(counted),
			nil,
			"http://localhost",
		)
		counter.Reset()
		resp, err := svc.GetFeed(ctx, feed.FeedRequest{AccountID: viewer.ID, Type: "latest", Limit: 50})
		require.NoError(t, err)
		require.Len(t, resp.Items, rows)
		return counter.Count()
	}

	one := count(t, 1)
	many := count(t, 50)
	assert.Equal(t, one, many, "query count must not grow with the number of feed items")
	assert.LessOrEqual(t, many, 5, "building a page should take a handful of queries, got %d", many)
}
