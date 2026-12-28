package videoai

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultKeyframeCount 是未配置时抽取的关键帧数量。
	defaultKeyframeCount = 3
	// keyframeMaxWidth 控制关键帧宽度：够 VL 理解即可，避免请求体过大。
	keyframeMaxWidth = 640
	// keyframeTimeout 是单帧抽取超时，避免坏文件拖住整次分析。
	keyframeTimeout = 10 * time.Second
)

// Frame 是一张已落盘的关键帧。
type Frame struct {
	Path     string // 绝对路径
	RelPath  string // 相对上传目录的路径，用于落库与对外访问
	MIMEType string
}

// FrameExtractor 抽取视频关键帧。实现失败时调用方降级为“只带封面”，不影响分析主链路。
type FrameExtractor interface {
	Extract(ctx context.Context, videoID uint, videoPath string, duration int) ([]Frame, error)
}

// FFmpegFrameExtractor 基于 ffmpeg 在均匀时间点抽帧，落盘到 <uploadDir>/frames/<videoID>/。
// 抽帧是纯派生动作：任何一帧失败都只跳过该帧。
type FFmpegFrameExtractor struct {
	uploadDir  string
	ffmpegPath string
	maxFrames  int
}

func NewFFmpegFrameExtractor(uploadDir, ffmpegPath string, maxFrames int) *FFmpegFrameExtractor {
	if maxFrames <= 0 {
		maxFrames = defaultKeyframeCount
	}
	return &FFmpegFrameExtractor{
		uploadDir:  uploadDir,
		ffmpegPath: ffmpegPath,
		maxFrames:  maxFrames,
	}
}

func (e *FFmpegFrameExtractor) Extract(ctx context.Context, videoID uint, videoPath string, duration int) ([]Frame, error) {
	if videoID == 0 || strings.TrimSpace(videoPath) == "" {
		return nil, nil
	}

	src := videoPath
	if !filepath.IsAbs(src) {
		src = filepath.Join(e.uploadDir, src)
	}

	outDir := filepath.Join(e.uploadDir, "frames", strconv.FormatUint(uint64(videoID), 10))
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("create frame dir: %w", err)
	}

	timestamps := frameTimestamps(duration, e.maxFrames)
	frames := make([]Frame, 0, len(timestamps))
	var lastErr error
	for i, ts := range timestamps {
		outPath := filepath.Join(outDir, fmt.Sprintf("frame_%02d.jpg", i))
		if err := e.grab(ctx, src, ts, outPath); err != nil {
			lastErr = err
			continue
		}
		info, err := os.Stat(outPath)
		if err != nil || info.Size() == 0 {
			lastErr = fmt.Errorf("frame %d empty", i)
			continue
		}
		rel, err := filepath.Rel(e.uploadDir, outPath)
		if err != nil {
			rel = outPath
		}
		frames = append(frames, Frame{
			Path:     outPath,
			RelPath:  filepath.ToSlash(rel),
			MIMEType: "image/jpeg",
		})
	}

	// 全部失败才报错；部分成功仍然可用
	if len(frames) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return frames, nil
}

func (e *FFmpegFrameExtractor) grab(ctx context.Context, src string, ts float64, outPath string) error {
	sub, cancel := context.WithTimeout(ctx, keyframeTimeout)
	defer cancel()

	args := []string{
		"-y",
		"-ss", strconv.FormatFloat(ts, 'f', 3, 64),
		"-i", src,
		"-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:-2", keyframeMaxWidth),
		"-q:v", "3",
		outPath,
	}
	cmd := exec.CommandContext(sub, e.binary(), args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg frame at %.3fs: %w: %s", ts, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (e *FFmpegFrameExtractor) binary() string {
	if strings.TrimSpace(e.ffmpegPath) != "" {
		return e.ffmpegPath
	}
	return "ffmpeg"
}

// frameTimestamps 在 (0, duration) 内均匀取 count 个时间点。
// 时长为 0（探测失败）时退化为取首帧，避免直接放弃视觉理解。
func frameTimestamps(duration, count int) []float64 {
	if count <= 0 {
		return nil
	}
	if duration <= 0 {
		return []float64{0}
	}
	step := float64(duration) / float64(count+1)
	out := make([]float64, 0, count)
	for i := 1; i <= count; i++ {
		ts := step * float64(i)
		if ts > float64(duration) {
			ts = float64(duration)
		}
		out = append(out, ts)
	}
	return out
}
