package video

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// AI 生成的标签与已有标签合并：保留原有顺序，去重，去掉空白项。
func TestMergeContentTags(t *testing.T) {
	assert.Equal(t, "funny,cats", mergeContentTags("funny", []string{"cats", "funny"}))
	assert.Equal(t, "a,b", mergeContentTags("", []string{" a ", "b", ""}))
	assert.Equal(t, "", mergeContentTags("", nil))
	assert.Equal(t, "x", mergeContentTags(" x ,,", []string{""}))
}

// 合并结果太长时按标签粒度截断，不会把一个标签切成两半，总长度不超过上限。
func TestMergeContentTags_TruncatesWholeTags(t *testing.T) {
	long := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		long = append(long, "tagislong")
	}
	merged := mergeContentTags("", long)
	assert.LessOrEqual(t, len([]rune(merged)), maxContentTagsRunes)
	for _, tag := range strings.Split(merged, ",") {
		assert.Equal(t, "tagislong", tag)
	}
}
