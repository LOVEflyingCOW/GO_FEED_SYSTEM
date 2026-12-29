package search

import (
	"context"
	"testing"
	"time"

	"feedsystem_video_go/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dig(t *testing.T, m map[string]interface{}, path ...string) interface{} {
	t.Helper()
	var cur interface{} = m
	for _, key := range path {
		mm, ok := cur.(map[string]interface{})
		require.True(t, ok, "not a map at %v (have %T)", path, cur)
		cur = mm[key]
	}
	return cur
}

// 没有配置地址时 ES 客户端是“禁用”状态：不报错，Available 为 false，所有操作直接返回空结果。
func TestESClient_DisabledWhenNoAddresses(t *testing.T) {
	client, err := NewESClient(config.ElasticsearchConfig{})
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.False(t, client.Available())

	// 读操作返回 ErrESDisabled，调用方据此退化为 MySQL 搜索
	_, err = client.SearchVideos(context.Background(), "x", 10, 0)
	assert.ErrorIs(t, err, ErrESDisabled)
	_, err = client.Suggest(context.Background(), "go", 5)
	assert.ErrorIs(t, err, ErrESDisabled)
	assert.ErrorIs(t, client.Ping(context.Background()), ErrESDisabled)
	// 写操作是空操作，不报错
	assert.NoError(t, client.IndexVideo(context.Background(), VideoDoc{ID: 1}))
	assert.NoError(t, client.DeleteVideo(context.Background(), 1))
	assert.NoError(t, client.EnsureIndex(context.Background()))
}

// 查询体：关键词走 multi_match（should 子句），带分页；非公开视频被 must_not 排除；没有过滤条件时没有 filter 子句。
func TestBuildSearchQuery(t *testing.T) {
	q := buildSearchQuery("golang", 10, 20, SearchFilter{})
	boolQuery := dig(t, q, "query", "function_score", "query", "bool").(map[string]interface{})
	should := boolQuery["should"].([]interface{})
	assert.Equal(t, "golang", dig(t, should[0].(map[string]interface{}), "multi_match", "query"))
	assert.Equal(t, 20, dig(t, q, "from"))
	assert.Equal(t, 10, dig(t, q, "size"))
	_, hasFilter := boolQuery["filter"]
	assert.False(t, hasFilter, "no filter clause without filters")
	mustNot := boolQuery["must_not"].([]interface{})
	assert.NotNil(t, dig(t, mustNot[0].(map[string]interface{}), "terms", "visibility"))

	// 非法的分页参数被修正
	q = buildSearchQuery("", 0, -5, SearchFilter{})
	assert.Equal(t, 20, dig(t, q, "size"))
	assert.Equal(t, 0, dig(t, q, "from"))

	// 过滤条件按作者、标签、发布时间范围各一个子句，不参与打分
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	before := after.Add(24 * time.Hour)
	q = buildSearchQuery("", 5, 0, SearchFilter{AuthorID: 7, Tags: []string{"go"}, PublishedAfter: &after, PublishedBefore: &before})
	boolQuery = dig(t, q, "query", "function_score", "query", "bool").(map[string]interface{})
	filters := boolQuery["filter"].([]interface{})
	require.Len(t, filters, 3)
	assert.Equal(t, "term", keyOf(t, filters[0].(map[string]interface{})))
	assert.Equal(t, "terms", keyOf(t, filters[1].(map[string]interface{})))
	rangeClause := filters[2].(map[string]interface{})["range"].(map[string]interface{})["created_at"].(map[string]interface{})
	assert.Equal(t, after.Format(time.RFC3339), rangeClause["gte"])
	assert.Equal(t, before.Format(time.RFC3339), rangeClause["lte"])
}

func keyOf(t *testing.T, m map[string]interface{}) string {
	t.Helper()
	require.Len(t, m, 1)
	for k := range m {
		return k
	}
	return ""
}

// 过滤条件的缓存 key：相同条件得到相同的 key，条件不同则不同。
func TestSearchFilterKey(t *testing.T) {
	a := SearchFilter{AuthorID: 1, Tags: []string{"x"}}
	b := SearchFilter{AuthorID: 1, Tags: []string{"x"}}
	c := SearchFilter{AuthorID: 2}
	assert.Equal(t, a.Key(), b.Key())
	assert.NotEqual(t, a.Key(), c.Key())
	assert.False(t, SearchFilter{}.HasAny())
	assert.True(t, c.HasAny())
}

// 联想输入来自标题、标签和拼音，去掉首尾空白和重复项；全空的文档没有输入。
func TestBuildSuggestInputs(t *testing.T) {
	inputs := buildSuggestInputs(VideoDoc{Title: " Go 教程 ", Tags: "go, tutorial, go", TitlePinyin: "Go jiao cheng", TagsPinyin: "go tutorial"})
	assert.Equal(t, []string{"Go 教程", "go", "tutorial", "Go jiao cheng", "Gojiaocheng"}, inputs)
	assert.Empty(t, buildSuggestInputs(VideoDoc{}))
}

func TestToPinyin(t *testing.T) {
	assert.Equal(t, "", ToPinyin(""))
	assert.Contains(t, ToPinyin("教程"), "jiao cheng")
}
