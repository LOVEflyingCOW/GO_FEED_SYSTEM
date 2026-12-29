package feed

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

// cursorPrefix 用来区分两种 cursor：带前缀的是键集游标（推荐），纯数字是旧的偏移量（兼容老客户端）。
const cursorPrefix = "v1_"

// cursorPoint 是键集游标指向的位置：上一页最后一条视频的发布时间和 ID。
// 用 (created_at, id) 而不是行号定位，翻页期间有新视频插入或旧视频删除时都不会重复或漏掉。
type cursorPoint struct {
	CreatedAt time.Time
	ID        uint
}

// encodeCursor 把游标位置编码成对客户端不透明的字符串。
func encodeCursor(p cursorPoint) string {
	raw := strconv.FormatInt(p.CreatedAt.UnixNano(), 10) + ":" + strconv.FormatUint(uint64(p.ID), 10)
	return cursorPrefix + base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeCursor 解析客户端传回的 cursor。第二个返回值表示是否是合法的键集游标。
func decodeCursor(raw string) (cursorPoint, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, cursorPrefix) {
		return cursorPoint{}, false
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, cursorPrefix))
	if err != nil {
		return cursorPoint{}, false
	}
	nanos, idText, ok := strings.Cut(string(data), ":")
	if !ok {
		return cursorPoint{}, false
	}
	nanosValue, err := strconv.ParseInt(nanos, 10, 64)
	if err != nil {
		return cursorPoint{}, false
	}
	id, err := strconv.ParseUint(idText, 10, 64)
	if err != nil || id == 0 {
		return cursorPoint{}, false
	}
	return cursorPoint{CreatedAt: time.Unix(0, nanosValue), ID: uint(id)}, true
}

// nextCursor 根据本页结果生成下一页游标；没有更多内容时返回空串。
func nextCursor(items []FeedItem, hasMore bool) string {
	if !hasMore || len(items) == 0 {
		return ""
	}
	last := items[len(items)-1]
	return encodeCursor(cursorPoint{CreatedAt: last.CreatedAt, ID: last.VideoID})
}
