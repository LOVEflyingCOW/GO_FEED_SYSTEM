package video

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"feedsystem_video_go/internal/apierror"
)

// buildUploadFile 把内容包成指定字段名、文件名的 multipart 文件。
func buildUploadFile(t *testing.T, field, name string, body []byte, contentType string) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+name+`"`)
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	part, err := w.CreatePart(header)
	if err != nil {
		t.Fatalf("CreatePart: %v", err)
	}
	if _, err := part.Write(body); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	form, err := multipart.NewReader(&buf, w.Boundary()).ReadForm(32 << 20)
	if err != nil {
		t.Fatalf("ReadForm: %v", err)
	}
	return form.File[field][0]
}

func newTestUploadService(t *testing.T) (*UploadService, string) {
	t.Helper()
	dir := t.TempDir()
	return NewUploadService(nil, dir, "http://test/uploads"), dir
}

// 伪装成视频、图片的文件按内容被拒绝，请求头里声称的类型不算数，且不留残留文件。
func TestSaveFile_RejectsDisguisedFiles(t *testing.T) {
	svc, dir := newTestUploadService(t)

	cases := []struct {
		name      string
		fieldType string
		fileName  string
		mime      string
		body      []byte
	}{
		{"text as mp4", "video", "clip.mp4", "video/mp4", []byte("this is not a video at all")},
		{"html as mp4", "video", "clip.mp4", "video/mp4", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")},
		{"html as cover", "cover", "cover.png", "image/png", []byte("<html><body>zc</body></html>")},
		{"script as cover", "cover", "cover.jpg", "image/jpeg", []byte("<script>alert(1)</script>")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := buildUploadFile(t, "f", tc.fileName, tc.body, tc.mime)
			_, err := svc.saveFile(file, 1, tc.fieldType)
			if !errors.Is(err, apierror.ErrInvalidFileType) {
				t.Fatalf("saveFile() err = %v, want ErrInvalidFileType", err)
			}
		})
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("rejected uploads left %d file(s) on disk", len(entries))
	}
}

// 扩展名不在白名单、超过大小上限的文件在读取内容之前就被拒绝。
func TestValidateUploadFile(t *testing.T) {
	cases := []struct {
		name      string
		fileType  string
		fileName  string
		size      int64
		wantErr   error
	}{
		{"mp4 ok", "video", "a.mp4", 1 << 10, nil},
		{"mov ok", "video", "a.MOV", 1 << 10, nil},
		{"exe as video", "video", "a.exe", 1 << 10, apierror.ErrInvalidFileType},
		{"video too large", "video", "a.mp4", (200 << 20) + 1, apierror.ErrFileTooLarge},
		{"png cover ok", "cover", "a.png", 1 << 10, nil},
		{"svg cover", "cover", "a.svg", 1 << 10, apierror.ErrInvalidFileType},
		{"cover too large", "cover", "a.png", (10 << 20) + 1, apierror.ErrFileTooLarge},
		{"unknown kind", "avatar", "a.png", 1 << 10, apierror.ErrInvalidFileType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUploadFile(&multipart.FileHeader{Filename: tc.fileName, Size: tc.size}, tc.fileType)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("validateUploadFile() err = %v, want %v", err, tc.wantErr)
			}
		})
	}
	if err := validateUploadFile(nil, "video"); !errors.Is(err, apierror.ErrValidation) {
		t.Fatalf("validateUploadFile(nil) err = %v, want ErrValidation", err)
	}
}

// 真实的图片和视频可以通过校验并落盘。视频用例需要本机装有 ffmpeg，没有则跳过。
func TestSaveFile_AcceptsRealFiles(t *testing.T) {
	svc, dir := newTestUploadService(t)

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	coverName, err := svc.saveFile(buildUploadFile(t, "cover", "cover.png", pngBuf.Bytes(), ""), 1, "cover")
	if err != nil {
		t.Fatalf("saveFile(cover) err = %v", err)
	}
	if filepath.Ext(coverName) != ".png" {
		t.Fatalf("cover name = %q", coverName)
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed; video part skipped")
	}
	sample := filepath.Join(t.TempDir(), "sample.mp4")
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=duration=1:size=64x64:rate=8", "-c:v", "libx264", "-pix_fmt", "yuv420p", sample)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot generate a sample video: %v: %s", err, out)
	}
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}

	videoName, err := svc.saveFile(buildUploadFile(t, "video", "clip.mp4", data, ""), 1, "video")
	if err != nil {
		t.Fatalf("saveFile(video) err = %v", err)
	}

	// 只有文件头、没有视频流的文件会在 ffprobe 这一步被拒绝
	headOnly := data[:32]
	if _, err := svc.saveFile(buildUploadFile(t, "video", "fake.mp4", headOnly, ""), 1, "video"); !errors.Is(err, apierror.ErrInvalidFileType) {
		t.Fatalf("saveFile(header only) err = %v, want ErrInvalidFileType", err)
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("files on disk = %v, want exactly the cover and the video", names)
	}
	if _, err := os.Stat(filepath.Join(dir, videoName)); err != nil {
		t.Fatalf("saved video missing: %v", err)
	}
}
