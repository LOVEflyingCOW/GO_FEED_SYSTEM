package feed

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/video"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// 键集翻页用的仓库：按 (created_at, id) 严格早于游标的位置取下一页，顺序与线上 SQL 一致。
// FindByAccountIDs 也按 (created_at, id) 倒序并尊重 limit / offset，关注流的偏移量翻页用。
func (p *pagedVideoRepo) FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*video.Video, error) {
	all, err := p.findBefore(accountIDs, 1<<30, time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), 1<<40)
	if err != nil {
		return nil, err
	}
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], nil
}

func (p *pagedVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return p.findBefore(nil, limit, beforeCreatedAt, beforeID)
}

func (p *pagedVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return p.findBefore(accountIDs, limit, beforeCreatedAt, beforeID)
}

func (p *pagedVideoRepo) findBefore(accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	authors := make(map[uint]bool)
	for _, id := range accountIDs {
		authors[id] = true
	}

	var list []*video.Video
	for _, v := range p.videos {
		if len(accountIDs) > 0 && !authors[v.AccountID] {
			continue
		}
		older := v.CreatedAt.Before(beforeCreatedAt) || (v.CreatedAt.Equal(beforeCreatedAt) && v.ID < beforeID)
		if older {
			cp := *v
			list = append(list, &cp)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

// 键集翻页：next_cursor 指向下一页，末页 next_cursor 为空且 has_more 为 false；旧的 next 不再给值。
func TestGetFeed_LatestKeysetPaginates(t *testing.T) {
	svc, _ := newPagedFeedService()
	ctx := context.Background()

	page1, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4}, latestItemIDs(page1))
	assert.True(t, page1.HasMore)
	assert.NotEmpty(t, page1.NextCursor, "the first page hands out the keyset cursor")
	assert.Equal(t, int64(2), page1.Next, "and still the offset for old clients")

	point, ok := decodeCursor(page1.NextCursor)
	assert.True(t, ok, "next_cursor must decode")
	assert.Equal(t, uint(4), point.ID)

	page2, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Keyset: true, Before: point})
	assert.NoError(t, err)
	assert.Equal(t, []uint{3, 2}, latestItemIDs(page2))
	assert.True(t, page2.HasMore)

	point, ok = decodeCursor(page2.NextCursor)
	assert.True(t, ok)
	page3, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Keyset: true, Before: point})
	assert.NoError(t, err)
	assert.Equal(t, []uint{1}, latestItemIDs(page3))
	assert.False(t, page3.HasMore)
	assert.Empty(t, page3.NextCursor)
}

// 翻页期间有新视频发布：键集游标继续从上一页末尾往后取，不会把上一页的内容再推一遍；偏移量翻页则会。
func TestGetFeed_KeysetStableUnderInserts(t *testing.T) {
	svc, repo := newPagedFeedService()
	ctx := context.Background()

	page1, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4}, latestItemIDs(page1))

	_ = repo.CreateVideo(ctx, &video.Video{ID: 6, AccountID: 1, Title: "video6", VideoPath: "v.mp4", CoverPath: "c.jpg", CreatedAt: time.Now()})
	svc.InvalidateLatest(ctx)

	point, _ := decodeCursor(page1.NextCursor)
	page2, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Keyset: true, Before: point})
	assert.NoError(t, err)
	assert.Equal(t, []uint{3, 2}, latestItemIDs(page2), "the new video must not shift the next page")

	// 对照：同样的插入之后，偏移量翻页会重复一条
	offsetPage2, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Cursor: 2})
	assert.NoError(t, err)
	assert.Equal(t, []uint{4, 3}, latestItemIDs(offsetPage2))
}

// 没带游标的键集请求就是首页；两种翻页方式的第二页位置不会互相撞缓存。
func TestGetFeed_KeysetAndOffsetPagesDoNotShareCache(t *testing.T) {
	svc, _ := newPagedFeedService()
	ctx := context.Background()

	first, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 3})
	assert.NoError(t, err)
	point, ok := decodeCursor(first.NextCursor)
	assert.True(t, ok)
	keyset, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 3, Keyset: true, Before: point})
	assert.NoError(t, err)
	offset, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 3, Cursor: 0})
	assert.NoError(t, err)

	assert.Equal(t, []uint{2, 1}, latestItemIDs(keyset))
	assert.Equal(t, []uint{5, 4, 3}, latestItemIDs(offset))
	assert.Equal(t, int64(0), keyset.Next)
	assert.Equal(t, int64(3), offset.Next)
}

// 关注流同样支持键集翻页，游标取的是上一页最后一条。
func TestGetFeed_FollowingKeysetPaginates(t *testing.T) {
	svc, _ := newPagedFeedService()
	socialRepo := newMockSocialRepoForFeed()
	svc.socialRepo = socialRepo
	_ = socialRepo.Follow(context.Background(), 7, 1)
	ctx := context.Background()

	page1, err := svc.GetFeed(ctx, FeedRequest{AccountID: 7, Type: "following", Limit: 3})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4, 3}, latestItemIDs(page1))
	assert.True(t, page1.HasMore)

	point, ok := decodeCursor(page1.NextCursor)
	assert.True(t, ok)
	page2, err := svc.GetFeed(ctx, FeedRequest{AccountID: 7, Type: "following", Limit: 3, Keyset: true, Before: point})
	assert.NoError(t, err)
	assert.Equal(t, []uint{2, 1}, latestItemIDs(page2))
	assert.False(t, page2.HasMore)
}

// decodeCursor 只接受本服务签发的游标：格式不对、ID 为 0 都判为非法。
func TestDecodeCursor(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 123, time.UTC)
	point, ok := decodeCursor(encodeCursor(cursorPoint{CreatedAt: now, ID: 42}))
	assert.True(t, ok)
	assert.Equal(t, uint(42), point.ID)
	assert.True(t, point.CreatedAt.Equal(now))

	invalid := []string{
		"",
		"0",
		"12",
		cursorPrefix,                       // 没有内容
		cursorPrefix + "!!!",               // 不是 base64
		cursorPrefix + b64("123:0"),        // ID 为 0
		cursorPrefix + b64("abc:1"),        // 时间不是数字
		cursorPrefix + b64("not-a-cursor"), // 缺少分隔符
	}
	for _, raw := range invalid {
		_, ok := decodeCursor(raw)
		assert.False(t, ok, raw)
	}
}

func b64(raw string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// handler 层：数字 cursor 走偏移量，v1_ 游标走键集，坏游标和不支持键集的流返回 400。
func TestFeedHandler_ApplyCursor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service, _ := newPagedFeedService()
	handler := NewFeedHandler(service)
	router := gin.New()
	router.GET("/api/v1/feed", handler.GetFeed)
	router.GET("/api/v1/feed/tag/:tag", handler.GetTagFeed)

	first := getFeed(t, router, "/api/v1/feed?limit=2")
	assert.Equal(t, http.StatusOK, first.Code)
	page := decodeFeedPage(t, first)
	assert.Equal(t, []uint{5, 4}, latestItemIDs(page))
	assert.NotEmpty(t, page.NextCursor)

	second := getFeed(t, router, "/api/v1/feed?limit=2&cursor="+page.NextCursor)
	assert.Equal(t, http.StatusOK, second.Code)
	assert.Equal(t, []uint{3, 2}, latestItemIDs(decodeFeedPage(t, second)))

	// 旧客户端：数字 cursor 仍然可用
	legacy := getFeed(t, router, "/api/v1/feed?limit=2&cursor=2")
	assert.Equal(t, http.StatusOK, legacy.Code)
	legacyPage := decodeFeedPage(t, legacy)
	assert.Equal(t, []uint{3, 2}, latestItemIDs(legacyPage))
	assert.Equal(t, int64(4), legacyPage.Next)

	// 坏游标 → 400
	bad := getFeed(t, router, "/api/v1/feed?cursor="+cursorPrefix+b64("not-a-cursor"))
	assert.Equal(t, http.StatusBadRequest, bad.Code)
	assert.Contains(t, bad.Body.String(), "cursor is invalid")

	// 标签流不支持键集 → 400
	tag := getFeed(t, router, "/api/v1/feed/tag/funny?cursor="+page.NextCursor)
	assert.Equal(t, http.StatusBadRequest, tag.Code)
	assert.Contains(t, tag.Body.String(), "numeric offset")
}

func getFeed(t *testing.T, router *gin.Engine, url string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decodeFeedPage(t *testing.T, rec *httptest.ResponseRecorder) *FeedResponse {
	t.Helper()
	var page FeedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &page); !assert.NoError(t, err) {
		t.FailNow()
	}
	return &page
}

// 一页里的 is_following 来自一次批量查询：登录用户拿到 true/false，匿名用户没有这个字段。
func TestBuildFeedItems_IsFollowing(t *testing.T) {
	svc, _, _ := newTestFeedService()
	socialRepo := newMockSocialRepoForFeed()
	svc.socialRepo = socialRepo
	_ = svc.accountRepo.CreateAccount(context.Background(), &account.Account{ID: 2, Username: "other"})
	_ = svc.videoRepo.CreateVideo(context.Background(), &video.Video{ID: 50, AccountID: 2, Title: "other", VideoPath: "v.mp4", CoverPath: "c.jpg"})
	_ = socialRepo.Follow(context.Background(), 7, 1)
	ctx := context.Background()

	resp, err := svc.GetFeed(ctx, FeedRequest{AccountID: 7, Type: "latest", Limit: 10})
	assert.NoError(t, err)
	assert.Len(t, resp.Items, 6)
	for _, item := range resp.Items {
		if assert.NotNil(t, item.IsFollowing) {
			assert.Equal(t, item.AccountID == 1, *item.IsFollowing)
		}
	}
	socialRepo.mu.RLock()
	calls := socialRepo.filterCalls
	socialRepo.mu.RUnlock()
	assert.Equal(t, 1, calls, "one batched query for the whole page")

	anon, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)
	for _, item := range anon.Items {
		assert.Nil(t, item.IsFollowing)
	}
	raw, err := json.Marshal(anon.Items)
	assert.NoError(t, err)
	assert.NotContains(t, string(raw), "is_following")
}
