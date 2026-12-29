package comment_test

import (
	"context"
	"fmt"
	"testing"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 评论列表的查询次数不随评论条数增长：作者和父评论都是批量查询，没有逐条回表。
func TestListComments_QueryCountDoesNotScaleWithRows(t *testing.T) {
	count := func(t *testing.T, rows int) int {
		t.Helper()
		db := testhelper.NewTestDB()
		t.Cleanup(db.Cleanup)
		ctx := context.Background()

		author := db.CreateAccount("author", "x")
		v := db.CreateVideo(author.ID, "v")
		root := &comment.Comment{AccountID: author.ID, VideoID: v.ID, Content: "root"}
		require.NoError(t, db.Comment.CreateCommentAndCount(ctx, root))
		for i := 1; i < rows; i++ {
			c := &comment.Comment{AccountID: author.ID, VideoID: v.ID, Content: fmt.Sprintf("reply %d", i), ReplyTo: root.ID}
			require.NoError(t, db.Comment.CreateCommentAndCount(ctx, c))
		}

		counter := testhelper.NewQueryCounter()
		counted := counter.Session(db.DB)
		svc := comment.NewCommentService(
			comment.NewCommentRepository(counted),
			account.NewAccountRepository(counted),
			video.NewVideoRepository(counted),
		)
		counter.Reset()
		resp, err := svc.ListComments(ctx, v.ID, 1, 100)
		require.NoError(t, err)
		require.Len(t, resp.Comments, rows)
		return counter.Count()
	}

	// 两种规模都带回复，父评论与作者的批量查询路径一致，次数应该相同
	few := count(t, 10)
	many := count(t, 50)
	assert.Equal(t, few, many, "query count must not grow with the number of comments")
	assert.LessOrEqual(t, many, 6, "listing should take a handful of queries, got %d", many)
}
