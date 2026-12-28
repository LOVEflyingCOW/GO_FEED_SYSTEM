package aichat

import (
	"strconv"
	"strings"
)

// maxCitationLen 限制等待闭合的引用长度；超过后按普通文本处理，避免无限缓冲。
const maxCitationLen = 16

// citationFilter 在流式文本中过滤越界引用。
// 模型被要求用 [[视频ID]] 标注来源，只有本次召回集合内的 ID 才保留；
// 跨 chunk 的半截标记会暂存，等下一段到达后再判断。
type citationFilter struct {
	allowed map[uint]struct{}
	buf     string
	dropped int
}

func newCitationFilter(cards []Card) *citationFilter {
	allowed := make(map[uint]struct{}, len(cards))
	for _, card := range cards {
		allowed[card.VideoID] = struct{}{}
	}
	return &citationFilter{allowed: allowed}
}

// Write 返回可以立即下发的文本；可能为空（整段都还在等待闭合）。
func (f *citationFilter) Write(delta string) string {
	if delta == "" {
		return ""
	}
	f.buf += delta

	var out strings.Builder
	for {
		index := strings.Index(f.buf, "[[")
		if index < 0 {
			// 末尾单独的「[」可能是下一个引用的开头，先留到下一段
			if strings.HasSuffix(f.buf, "[") {
				out.WriteString(f.buf[:len(f.buf)-1])
				f.buf = "["
			} else {
				out.WriteString(f.buf)
				f.buf = ""
			}
			return out.String()
		}

		out.WriteString(f.buf[:index])
		rest := f.buf[index:]

		end := strings.Index(rest, "]]")
		if end < 0 {
			// 不像引用（太长仍未闭合）就放行「[[」，继续扫描后面的内容
			if len(rest) > maxCitationLen {
				out.WriteString("[[")
				f.buf = rest[2:]
				continue
			}
			f.buf = rest
			return out.String()
		}

		marker := rest[:end+2]
		idText := strings.TrimSpace(rest[2:end])
		id, err := strconv.ParseUint(idText, 10, 64)
		switch {
		case err != nil:
			// 不是数字引用，按普通文本原样保留
			out.WriteString(marker)
		case f.allowedID(uint(id)):
			out.WriteString(marker)
		default:
			// 越界引用直接剔除，只记录次数
			f.dropped++
		}
		f.buf = rest[end+2:]
	}
}

// Flush 返回最后一段暂存文本；答案结束后调用一次。
func (f *citationFilter) Flush() string {
	tail := f.buf
	f.buf = ""
	return tail
}

func (f *citationFilter) Dropped() int {
	return f.dropped
}

func (f *citationFilter) allowedID(id uint) bool {
	_, ok := f.allowed[id]
	return ok
}
