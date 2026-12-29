package search_test

import (
	"context"
	"testing"
	"time"

	"feedsystem_video_go/internal/search"

	"feedsystem_video_go/internal/pkg/testhelper"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSearchRepo(t *testing.T) (*search.SearchRepository, *testhelper.TestDB) {
	t.Helper()
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	require.NoError(t, db.DB.AutoMigrate(&search.SearchHistory{}, &search.HotSearch{}))
	return search.NewSearchRepository(db.DB), db
}

// 同一个用户搜索同一个词只有一条历史，再次搜索时刷新时间排到最前；匿名搜索不进历史。
func TestRecordSearch_UpsertsHistory(t *testing.T) {
	repo, db := newSearchRepo(t)
	ctx := context.Background()

	require.NoError(t, repo.RecordSearch(ctx, 1, "golang"))
	time.Sleep(2 * time.Millisecond)
	require.NoError(t, repo.RecordSearch(ctx, 1, "vue"))
	time.Sleep(2 * time.Millisecond)
	require.NoError(t, repo.RecordSearch(ctx, 1, "golang"))
	require.NoError(t, repo.RecordSearch(ctx, 0, "anonymous query"))

	history, err := repo.GetSearchHistory(ctx, 1, 10)
	assert.NoError(t, err)
	assert.Equal(t, []string{"golang", "vue"}, history)

	var count int64
	assert.NoError(t, db.DB.Model(&search.SearchHistory{}).Where("account_id = ?", 1).Count(&count).Error)
	assert.Equal(t, int64(2), count, "one row per (account, keyword)")
	assert.NoError(t, db.DB.Model(&search.SearchHistory{}).Where("account_id = ?", 0).Count(&count).Error)
	assert.Equal(t, int64(0), count, "anonymous searches are not stored as history")
}

// 每次搜索都计入热门搜索，同一个词累加。
func TestRecordSearch_CountsHot(t *testing.T) {
	repo, _ := newSearchRepo(t)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		require.NoError(t, repo.RecordSearch(ctx, 7, "golang"))
	}
	require.NoError(t, repo.RecordSearch(ctx, 0, "golang"))
	require.NoError(t, repo.RecordSearch(ctx, 8, "vue"))

	hot, err := repo.GetHotSearches(ctx, 10)
	assert.NoError(t, err)
	require.Len(t, hot, 2)
	assert.Equal(t, "golang", hot[0].Keyword)
	assert.Equal(t, int64(4), hot[0].Count)
	assert.Equal(t, "vue", hot[1].Keyword)
	assert.Equal(t, int64(1), hot[1].Count)
}

func TestClearSearchHistory_OnlyOwnRows(t *testing.T) {
	repo, _ := newSearchRepo(t)
	ctx := context.Background()
	require.NoError(t, repo.RecordSearch(ctx, 1, "mine"))
	require.NoError(t, repo.RecordSearch(ctx, 2, "theirs"))

	require.NoError(t, repo.ClearSearchHistory(ctx, 1))

	mine, err := repo.GetSearchHistory(ctx, 1, 10)
	assert.NoError(t, err)
	assert.Empty(t, mine)
	theirs, err := repo.GetSearchHistory(ctx, 2, 10)
	assert.NoError(t, err)
	assert.Equal(t, []string{"theirs"}, theirs)
}
