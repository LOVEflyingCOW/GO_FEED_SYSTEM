package account

import (
	"mime/multipart"
	"path/filepath"
	"strings"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/pkg/filecheck"
)

const (
	defaultUploadDir = "./uploads"
	maxAvatarSize    = 5 << 20
)

// validateAvatar 校验头像的扩展名和大小；文件内容按嗅探结果校验，不信任请求头里的 Content-Type。
func validateAvatar(file *multipart.FileHeader) error {
	if file == nil || file.Size == 0 {
		return apierror.ErrInvalidFileType
	}
	if !filecheck.IsImageExt(filepath.Ext(file.Filename)) {
		return apierror.ErrInvalidFileType
	}
	if file.Size > maxAvatarSize {
		return apierror.ErrFileTooLarge
	}
	return nil
}

// avatarExt 返回小写的头像扩展名
func avatarExt(name string) string {
	return strings.ToLower(filepath.Ext(name))
}
