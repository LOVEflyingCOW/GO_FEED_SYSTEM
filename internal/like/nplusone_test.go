package like_test

import (
	"context"
	"fmt"
	"testing"

	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// “我的点赞”列表的查询次数不随条数增长：视频信息是按 ID 批量查询的。
func TestListLikes_QueryCountDoesNotScaleWithRows(t *testing.T) {
	count := func(t *testing.T, rows int) int {
		t.Helper()
		db := testhelper.NewTestDB()
		t.Cleanup(db.Cleanup)
		ctx := context.Background()

		author := db.CreateAccount("author", "x")
		fan := db.CreateAccount("fan", "x")
		for i := 0; i < rows; i++ {
			v := db.CreateVideo(author.ID, fmt.Sprintf("v%d", i))
			_, err := db.Like.CreateLikeAndCount(ctx, &like.Like{AccountID: fan.ID, VideoID: v.ID})
			require.NoError(t, err)
		}

		counter := testhelper.NewQueryCounter()
		counted := counter.Session(db.DB)
		svc := like.NewLikeService(like.NewLikeRepository(counted), video.NewVideoRepository(counted), nil)
		counter.Reset()
		resp, err := svc.ListLikes(ctx, fan.ID, 0, 100)
		require.NoError(t, err)
		require.Len(t, resp.Videos, rows)
		return counter.Count()
	}

	one := count(t, 1)
	many := count(t, 50)
	assert.Equal(t, one, many, "query count must not grow with the number of likes")
	assert.LessOrEqual(t, many, 4, "listing should take a couple of queries, got %d", many)
}
