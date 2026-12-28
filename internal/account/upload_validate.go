package account

import (
	"image"
	_ "image/gif" // 注册解码器，用于校验上传的头像能否被解析
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"feedsystem_video_go/internal/apierror"
)

const (
	defaultUploadDir = "./uploads"
	sniffLen         = 512
	maxAvatarSize    = 5 << 20
)

// avatarMIMEByExt 是允许的头像扩展名及其对应的真实 MIME 类型
var avatarMIMEByExt = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
}

// validateAvatar 校验头像的扩展名和大小；文件内容在打开后由 validateImageContent 校验
func validateAvatar(file *multipart.FileHeader) error {
	if file == nil || file.Size == 0 {
		return apierror.ErrInvalidFileType
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	if _, ok := avatarMIMEByExt[ext]; !ok {
		return apierror.ErrInvalidFileType
	}
	if file.Size > maxAvatarSize {
		return apierror.ErrFileTooLarge
	}
	return nil
}

// validateImageContent 用文件头嗅探真实类型，必须与扩展名一致。
// 扩展名和请求头里的 Content-Type 都由客户端提供，可以伪造；文件内容伪造不了。
// 标准库带解码器的格式再解析一次尺寸，拦截只带合法魔数的损坏文件。
// 校验完成后读写位置拨回文件开头。
func validateImageContent(ext string, head []byte, src io.ReadSeeker) error {
	if len(head) == 0 {
		return apierror.ErrInvalidFileType
	}
	if got := http.DetectContentType(head); got != avatarMIMEByExt[ext] {
		return apierror.ErrInvalidFileType
	}

	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif":
		// JPEG 的尺寸信息可能排在很长的 EXIF 之后，所以从文件开头读整个文件，而不是只读文件头
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, _, err := image.DecodeConfig(src); err != nil {
			return apierror.ErrInvalidFileType
		}
	}

	_, err := src.Seek(0, io.SeekStart)
	return err
}
