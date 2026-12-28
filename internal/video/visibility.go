package video

import (
	"fmt"
	"strings"

	"feedsystem_video_go/internal/apierror"
)

const (
	VisibilityPublic   = "public"
	VisibilityPrivate  = "private"
	VisibilityUnlisted = "unlisted"
)

// NormalizeVisibility 把空值归一为 public，并拒绝未知取值。
func NormalizeVisibility(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", VisibilityPublic:
		return VisibilityPublic, nil
	case VisibilityPrivate:
		return VisibilityPrivate, nil
	case VisibilityUnlisted:
		return VisibilityUnlisted, nil
	default:
		return "", fmt.Errorf("%w: visibility 必须是 public/private/unlisted", apierror.ErrValidation)
	}
}

// IsPublic 兼容历史空值：空字符串按 public 处理。
func IsPublic(value string) bool {
	return value == "" || value == VisibilityPublic
}
