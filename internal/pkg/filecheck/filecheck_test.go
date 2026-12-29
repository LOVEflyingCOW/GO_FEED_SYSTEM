package filecheck

import (
	"bytes"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"feedsystem_video_go/internal/apierror"
)

// encodeImage 生成一张真实的小图，格式由扩展名决定。
func encodeImage(t *testing.T, ext string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	var err error
	switch ext {
	case ".png":
		err = png.Encode(&buf, img)
	case ".jpg":
		err = jpeg.Encode(&buf, img, nil)
	case ".gif":
		err = gif.Encode(&buf, img, nil)
	case ".webp":
		// 最小的 RIFF/WEBP 文件头，嗅探器只看这几个字节；webp 没有标准库解码器，不做结构校验
		buf.Write([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "))
	default:
		t.Fatalf("unsupported extension %q", ext)
	}
	if err != nil {
		t.Fatalf("encode %s: %v", ext, err)
	}
	return buf.Bytes()
}

func TestCheckContent_Images(t *testing.T) {
	seeker := func(b []byte) *bytes.Reader { return bytes.NewReader(b) }

	for _, ext := range []string{".png", ".jpg", ".gif", ".webp"} {
		data := encodeImage(t, ext)
		if err := CheckContent(ext, seeker(data)); err != nil {
			t.Fatalf("real %s rejected: %v", ext, err)
		}
	}

	notType := func(name string, ext string, data []byte) {
		t.Helper()
		if err := CheckContent(ext, seeker(data)); !errors.Is(err, apierror.ErrInvalidFileType) {
			t.Fatalf("%s err = %v, want ErrInvalidFileType", name, err)
		}
	}
	notType("html as .png", ".png", []byte("<html><body><script>alert(1)</script></body></html>"))
	notType("png as .jpg", ".jpg", encodeImage(t, ".png"))
	notType("unknown extension", ".svg", encodeImage(t, ".png"))
	notType("empty file", ".png", nil)

	// 只有魔数、没有合法结构的文件
	broken := append([]byte(nil), encodeImage(t, ".png")[:8]...)
	broken = append(broken, make([]byte, 40)...)
	notType("broken png", ".png", broken)
}

// 校验之后读写位置必须回到开头，否则调用方复制出来的文件会缺一段。
func TestCheckContent_Rewinds(t *testing.T) {
	data := encodeImage(t, ".png")
	reader := bytes.NewReader(data)
	if err := CheckContent(".png", reader); err != nil {
		t.Fatalf("CheckContent() err = %v", err)
	}
	if pos, _ := reader.Seek(0, 1); pos != 0 {
		t.Fatalf("reader position after check = %d, want 0", pos)
	}
}

// 视频文件头：http.DetectContentType 的判定结果比较窄（认不出 QuickTime），
// 所以视频只挡明显不是视频的类型，认不出的交给 ffprobe。
func TestCheckContent_Videos(t *testing.T) {
	mp4, _ := hex.DecodeString("000000206674797069736f6d0000020069736f6d69736f32617663316d70343100") // ffmpeg 生成的 MP4 文件头
	mov, _ := hex.DecodeString("00000014667479707174202000000200717420200000000877769646500")        // QuickTime
	webm, _ := hex.DecodeString("1a45dfa39f4286810142f7810142f281")                                  // EBRL（webm / mkv）
	avi := append([]byte("RIFF\x10\x00\x00\x00AVI LIST"), make([]byte, 16)...)

	for _, tc := range []struct {
		name string
		ext  string
		data []byte
	}{
		{"mp4", ".mp4", mp4}, {"mov", ".mov", mov}, {"webm", ".webm", webm}, {"mkv", ".mkv", webm}, {"avi", ".avi", avi},
	} {
		if err := CheckContent(tc.ext, bytes.NewReader(tc.data)); err != nil {
			t.Fatalf("%s rejected: %v", tc.name, err)
		}
	}

	notVideo := func(name string, data []byte) {
		t.Helper()
		if err := CheckContent(".mp4", bytes.NewReader(data)); !errors.Is(err, apierror.ErrInvalidFileType) {
			t.Fatalf("%s err = %v, want ErrInvalidFileType", name, err)
		}
	}
	notVideo("text file renamed to .mp4", []byte("this is not a video at all"))
	notVideo("image pretending to be a video", encodeImage(t, ".png"))
	notVideo("html", []byte("<!DOCTYPE html><html><script>alert(1)</script></html>"))
	notVideo("zip", []byte("PK\x03\x04\x14\x00\x00\x00\x08\x00"))

	// 视频扩展名不在白名单内
	if err := CheckContent(".exe", bytes.NewReader(mp4)); !errors.Is(err, apierror.ErrInvalidFileType) {
		t.Fatalf(".exe err = %v, want ErrInvalidFileType", err)
	}
}

func TestIsImageExt(t *testing.T) {
	for _, ext := range []string{".png", ".JPG", ".jpeg", ".gif", ".webp"} {
		if !IsImageExt(ext) {
			t.Fatalf("IsImageExt(%q) = false, want true", ext)
		}
	}
	for _, ext := range []string{".html", ".svg", ".exe", "", ".mp4"} {
		if IsImageExt(ext) {
			t.Fatalf("IsImageExt(%q) = true, want false", ext)
		}
	}
}

// 真实视频能解出视频流；只有文件头的垃圾数据解不出。需要本机装有 ffmpeg，没有则跳过。
func TestHasVideoStream(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "real.mp4")
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=duration=1:size=64x64:rate=8",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", real)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot generate a sample video: %v: %s", err, out)
	}
	ok, err := HasVideoStream(real)
	if err != nil || !ok {
		t.Fatalf("HasVideoStream(real) = %v, %v; want true, nil", ok, err)
	}

	fake := filepath.Join(dir, "fake.mp4")
	if err := os.WriteFile(fake, append([]byte{0, 0, 0, 0x18}, []byte("ftypisom00000000isomiso2")...), 0o644); err != nil {
		t.Fatalf("write fake: %v", err)
	}
	ok, err = HasVideoStream(fake)
	if ok {
		t.Fatal("HasVideoStream(fake) = true, want false")
	}
	if err == nil {
		t.Fatal("HasVideoStream(fake) err = nil, want a probe error")
	}
}
