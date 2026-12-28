package video

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractTags_NoTags(t *testing.T) {
	assert.Equal(t, "", ExtractTags("just plain text here"))
	assert.Equal(t, "", ExtractTags(""))
	assert.Equal(t, "", ExtractTags("   "))
}

func TestExtractTags_SingleTag(t *testing.T) {
	assert.Equal(t, "golang", ExtractTags("#golang"))
	assert.Equal(t, "test", ExtractTags("this is a #test"))
}

func TestExtractTags_MultipleTags(t *testing.T) {
	result := ExtractTags("hello #golang #docker #test")
	assert.Contains(t, result, "golang")
	assert.Contains(t, result, "docker")
	assert.Contains(t, result, "test")
}

func TestExtractTags_InvalidTags(t *testing.T) {
	// # alone (no following char) should not be a tag
	assert.Equal(t, "", ExtractTags("just # nothing"))
	// Trailing # alone
	assert.Equal(t, "", ExtractTags("#"))
}

func TestExtractTags_EmojiAndUnicode(t *testing.T) {
	assert.Equal(t, "test", ExtractTags("#test 中文描述"))
}

func TestExtractTags_WithPunctuation(t *testing.T) {
	// Field-based split so tags with trailing comma would include comma
	assert.Equal(t, "golang,", ExtractTags("#golang,"))
}
