package dbutil_test

import (
	"context"
	"testing"

	"feedsystem_video_go/internal/pkg/dbutil"
	"feedsystem_video_go/internal/pkg/testhelper"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEscapeLike(t *testing.T) {
	cases := map[string]string{
		"":        "",
		"golang":  "golang",
		"100%":    "100=%",
		"a_b":     "a=_b",
		"c++":     "c++",
		"a=b":     "a==b",
		"%%_=__":    "=%=%=_===_=_",
		`\*?`:     `\*?`,
		"中文 100%": "中文 100=%",
	}
	for in, want := range cases {
		assert.Equal(t, want, dbutil.EscapeLike(in), in)
	}
	assert.Equal(t, "%100=%%", dbutil.ContainsPattern("100%"))
}

// 用户输入里的 % 和 _ 按字面匹配：搜 "%" 不会返回所有用户，"_" 不会匹配任意单字符。
func TestLikeEscape_InQueries(t *testing.T) {
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	ctx := context.Background()
	db.CreateAccount("alice", "x")
	db.CreateAccount("bob_1", "x")
	db.CreateAccount("100%cool", "x")

	accounts, err := db.Account.SearchByUsername(ctx, "%", 10)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	assert.Equal(t, "100%cool", accounts[0].Username)

	accounts, err = db.Account.SearchByUsername(ctx, "bob_1", 10)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	assert.Equal(t, "bob_1", accounts[0].Username)

	accounts, err = db.Account.SearchByUsername(ctx, "bobX1", 10)
	require.NoError(t, err)
	assert.Empty(t, accounts, "_ is literal, not a single-character wildcard")

	accounts, err = db.Account.SearchByUsername(ctx, "li", 10)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	assert.Equal(t, "alice", accounts[0].Username)

	ids := []uint{accounts[0].ID}
	byIDs, err := db.Account.SearchByIDs(ctx, ids, "%", 10)
	require.NoError(t, err)
	assert.Empty(t, byIDs)
}

func TestLikeEscape_VideoSearchAndTags(t *testing.T) {
	db := testhelper.NewTestDB()
	t.Cleanup(db.Cleanup)
	ctx := context.Background()
	author := db.CreateAccount("author", "x")
	mine := db.CreateVideo(author.ID, "golang tips")
	mine.Tags = "go,100%,a_b"
	require.NoError(t, db.DB.Save(mine).Error)
	other := db.CreateVideo(author.ID, " cooking at home ")
	other.Tags = "go,food"
	require.NoError(t, db.DB.Save(other).Error)

	videos, err := db.Video.Search(ctx, "%", 10, 0)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, mine.ID, videos[0].ID)

	videos, err = db.Video.Search(ctx, "a_b", 10, 0)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, mine.ID, videos[0].ID)

	videos, err = db.Video.Search(ctx, "at h", 10, 0)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, other.ID, videos[0].ID)

	// 标签精确匹配：带通配符的标签也只命中自己，且不会匹配到别的标签
	videos, err = db.Video.FindByTag(ctx, "100%", 10, 0)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, mine.ID, videos[0].ID)

	videos, err = db.Video.FindByTag(ctx, "a_b", 10, 0)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, mine.ID, videos[0].ID)

	videos, err = db.Video.FindByTag(ctx, "go", 10, 0)
	require.NoError(t, err)
	assert.Len(t, videos, 2)

	videos, err = db.Video.FindByTag(ctx, "food", 10, 0)
	require.NoError(t, err)
	require.Len(t, videos, 1)
	assert.Equal(t, other.ID, videos[0].ID)
}
