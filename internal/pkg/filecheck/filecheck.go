// Package filecheck 按文件内容判断上传文件的真实类型。
// 扩展名和请求头里的 Content-Type 都由客户端提供，可以伪造；文件头和实际解码结果伪造不了。
package filecheck

import (
	"encoding/json"
	"errors"
	"image"
	_ "image/gif" // 注册解码器，用于校验上传的图片能否被解析
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"feedsystem_video_go/internal/apierror"

	ffmpeg "github.com/u2takey/ffmpeg-go"
)

// SniffLen 是嗅探文件类型需要读取的字节数，与 http.DetectContentType 的上限一致。
const SniffLen = 512

// probeTimeout 是 ffprobe 的执行上限，避免畸形文件把上传请求挂住。
const probeTimeout = 30 * time.Second

// ErrNotVideo 表示文件能通过文件头检查，但用 ffprobe 解不出视频流。
var ErrNotVideo = errors.New("no video stream found")

// ImageMIMEByExt 是允许的图片扩展名及其真实 MIME 类型。
var ImageMIMEByExt = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
}

// videoExts 是允许上传的视频扩展名。
var videoExts = map[string]bool{
	".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".mkv": true, ".avi": true,
}

// IsImageExt 判断扩展名是否在图片白名单内。
func IsImageExt(ext string) bool {
	_, ok := ImageMIMEByExt[strings.ToLower(ext)]
	return ok
}

// CheckMultipartFile 打开 multipart 文件，按内容校验它与自己的扩展名一致。
func CheckMultipartFile(file *multipart.FileHeader) error {
	if file == nil || file.Size == 0 {
		return apierror.ErrInvalidFileType
	}
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	return CheckContent(strings.ToLower(filepath.Ext(file.Filename)), src)
}

// CheckContent 读取文件头做嗅探，类型必须与扩展名一致；图片再解析一次尺寸，
// 挡住只带合法魔数的损坏文件。校验完成后读写位置拨回文件开头。
func CheckContent(ext string, src io.ReadSeeker) error {
	head := make([]byte, SniffLen)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return err
	}
	return CheckContentWithHead(ext, head[:n], src)
}

// CheckContentWithHead 是 CheckContent 的拆分形式：调用方已经读过文件头时直接传入。
func CheckContentWithHead(ext string, head []byte, src io.ReadSeeker) error {
	if len(head) == 0 {
		return apierror.ErrInvalidFileType
	}
	ext = strings.ToLower(ext)
	sniffed := http.DetectContentType(head)

	if want, ok := ImageMIMEByExt[ext]; ok {
		if sniffed != want {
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
	} else if videoExts[ext] {
		// Go 的嗅探规则认不出 QuickTime 等品牌的视频文件（会报 application/octet-stream），
		// 所以这里只挡住明显不是视频的类型；是不是真的视频由调用方用 HasVideoStream 判定。
		if sniffed != "application/octet-stream" && !strings.HasPrefix(sniffed, "video/") {
			return apierror.ErrInvalidFileType
		}
	} else {
		return apierror.ErrInvalidFileType
	}

	_, err := src.Seek(0, io.SeekStart)
	return err
}

// HasVideoStream 用 ffprobe 确认文件里确实有视频流。
// 文件头检查只能挡住明显不是视频的文件，这里挡住“文件头合法但内容不是视频”的情况。
// 返回错误时用 IsProbeUnavailable 区分是工具不可用还是文件有问题。
func HasVideoStream(path string) (bool, error) {
	raw, err := ffmpeg.ProbeWithTimeout(path, probeTimeout, nil)
	if err != nil {
		return false, err
	}
	var probe struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		return false, err
	}
	for _, s := range probe.Streams {
		if s.CodecType == "video" {
			return true, nil
		}
	}
	return false, nil
}

// IsProbeUnavailable 判断探测失败是因为 ffprobe 没有安装或无法执行，而不是上传的文件有问题。
func IsProbeUnavailable(err error) bool {
	return errors.Is(err, exec.ErrNotFound)
}
