package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/pkg/logger"
)

// ProcessTask 描述一次待处理的视频媒体任务
type ProcessTask struct {
	VideoID     uint   // 视频ID
	VideoPath   string // 视频文件相对路径（基于上传目录）
	Title       string // 视频标题
	Description string // 视频描述
	Tags        string // 用户标签，逗号分隔
}

// Updater 视频媒体字段回写接口，由视频仓库实现
type Updater interface {
	UpdateVideo(ctx context.Context, id uint, updates map[string]interface{}) error
}

// Processor 媒体处理接口
type Processor interface {
	Process(ctx context.Context, task ProcessTask) error
}

// FFmpegProcessor 基于 ffmpeg/ffprobe 的媒体处理器
type FFmpegProcessor struct {
	cfg       config.MediaConfig
	uploadDir string
	baseURL   string
	updater   Updater
	sem       chan struct{}
}

// NewProcessor 创建媒体处理器
func NewProcessor(cfg config.MediaConfig, uploadDir, baseURL string, updater Updater) *FFmpegProcessor {
	maxConcurrent := cfg.MaxConcurrent
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	return &FFmpegProcessor{
		cfg:       cfg,
		uploadDir: uploadDir,
		baseURL:   baseURL,
		updater:   updater,
		sem:       make(chan struct{}, maxConcurrent),
	}
}

// Process 执行媒体处理：探测 -> 转码 HLS/DASH -> 水印 -> 回写状态与字段
func (p *FFmpegProcessor) Process(ctx context.Context, task ProcessTask) error {
	p.updateState(ctx, task.VideoID, "processing")

	defer func() {
		if r := recover(); r != nil {
			err := fmt.Errorf("media process panic: %v", r)
			logger.Printf("[media] %v", err)
			p.updateState(ctx, task.VideoID, "failed")
		}
	}()

	if err := p.process(ctx, task); err != nil {
		p.updateState(ctx, task.VideoID, "failed")
		return err
	}
	return nil
}

func (p *FFmpegProcessor) process(ctx context.Context, task ProcessTask) error {
	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	absPath := filepath.Join(p.uploadDir, task.VideoPath)

	info, err := p.probe(ctx, absPath)
	if err != nil {
		return fmt.Errorf("probe video: %w", err)
	}

	horizontal := "landscape"
	if info.Height > info.Width {
		horizontal = "portrait"
	}

	renditions := p.renditions(info)
	if len(renditions) == 0 {
		return fmt.Errorf("no renditions available for video %d", task.VideoID)
	}
	outRoot := filepath.Join(p.cfg.OutputDir, strconv.FormatUint(uint64(task.VideoID), 10))

	var hlsURL, dashURL string

	if p.cfg.EnableHLS {
		u, err := p.processHLS(ctx, absPath, outRoot, info, renditions)
		if err != nil {
			return fmt.Errorf("process hls: %w", err)
		}
		hlsURL = u
	}

	if p.cfg.EnableDash {
		u, err := p.processDash(ctx, absPath, outRoot, info, renditions)
		if err != nil {
			return fmt.Errorf("process dash: %w", err)
		}
		dashURL = u
	}

	updates := map[string]interface{}{
		"horizontal":    horizontal,
		"content_tags":  deriveContentTags(task),
		"process_state": "done",
	}
	if hlsURL != "" {
		updates["hls_url"] = hlsURL
	}
	if dashURL != "" {
		updates["dash_url"] = dashURL
	}

	if err := p.update(ctx, task.VideoID, updates); err != nil {
		return fmt.Errorf("update video media fields: %w", err)
	}

	logger.Printf("[media] video %d processed: hls=%s dash=%s horizontal=%s", task.VideoID, hlsURL, dashURL, horizontal)
	return nil
}

// ---------- 探测 ----------

type probeInfo struct {
	Width    int
	Height   int
	Duration float64
	HasAudio bool
}

type probeResult struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Duration  string `json:"duration"`
	} `json:"streams"`
}

func (p *FFmpegProcessor) probe(ctx context.Context, path string) (*probeInfo, error) {
	args := []string{"-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", path}
	out, err := exec.CommandContext(ctx, p.ffprobe(), args...).Output()
	if err != nil {
		return nil, err
	}

	var pr probeResult
	if err := json.Unmarshal(out, &pr); err != nil {
		return nil, err
	}

	info := &probeInfo{}
	for _, s := range pr.Streams {
		if s.CodecType == "video" && info.Width == 0 {
			info.Width = s.Width
			info.Height = s.Height
		}
		if s.CodecType == "audio" {
			info.HasAudio = true
		}
	}
	if info.Width == 0 || info.Height == 0 {
		return nil, fmt.Errorf("no video stream found")
	}

	if d, err := strconv.ParseFloat(pr.Format.Duration, 64); err == nil {
		info.Duration = d
	}
	return info, nil
}

// ---------- 码率档位 ----------

type rendition struct {
	label   string
	width   int
	height  int
	bitrate int
}

func (p *FFmpegProcessor) renditions(info *probeInfo) []rendition {
	shortSide := info.Width
	if info.Height < info.Width {
		shortSide = info.Height
	}

	var out []rendition
	for _, lbl := range p.cfg.Renditions {
		v, err := strconv.Atoi(strings.TrimSpace(lbl))
		if err != nil || v <= 0 {
			continue
		}
		if v > shortSide {
			continue
		}
		out = append(out, makeRendition(lbl, v, info))
	}

	if len(out) == 0 {
		out = append(out, makeRendition(strconv.Itoa(shortSide), shortSide, info))
	}
	return out
}

func makeRendition(label string, v int, info *probeInfo) rendition {
	var width, height int
	if info.Width >= info.Height {
		height = v
		width = int(math.Round(float64(info.Width) * float64(v) / float64(info.Height)))
	} else {
		width = v
		height = int(math.Round(float64(info.Height) * float64(v) / float64(info.Width)))
	}
	width -= width % 2
	height -= height % 2
	if width < 2 {
		width = 2
	}
	if height < 2 {
		height = 2
	}
	return rendition{label: label, width: width, height: height, bitrate: bitrateFor(v)}
}

func bitrateFor(v int) int {
	switch {
	case v <= 360:
		return 800_000
	case v <= 480:
		return 1_000_000
	case v <= 720:
		return 2_500_000
	default:
		return 5_000_000
	}
}

// ---------- HLS ----------

type hlsVariant struct {
	bandwidth int
	width     int
	height    int
	rel       string
}

func (p *FFmpegProcessor) processHLS(ctx context.Context, srcPath, outRoot string, info *probeInfo, renditions []rendition) (string, error) {
	hlsDir := filepath.Join(outRoot, "hls")
	if err := os.MkdirAll(hlsDir, 0755); err != nil {
		return "", err
	}

	var variants []hlsVariant
	for _, r := range renditions {
		dir := filepath.Join(hlsDir, r.label)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", err
		}
		playlist := filepath.Join(dir, "index.m3u8")
		segPattern := filepath.Join(dir, "seg_%03d.ts")

		args := p.hlsArgs(srcPath, playlist, segPattern, r, info)
		if err := runCommand(ctx, p.ffmpeg(), args...); err != nil {
			return "", err
		}
		variants = append(variants, hlsVariant{
			bandwidth: r.bitrate,
			width:     r.width,
			height:    r.height,
			rel:       r.label + "/index.m3u8",
		})
	}

	masterPath := filepath.Join(hlsDir, "master.m3u8")
	if err := writeMasterPlaylist(masterPath, variants); err != nil {
		return "", err
	}
	return p.toURL(masterPath), nil
}

func (p *FFmpegProcessor) hlsArgs(srcPath, playlist, segPattern string, r rendition, info *probeInfo) []string {
	args := []string{"-y", "-i", srcPath, "-vf", p.videoFilter(r)}
	args = append(args, "-c:v", "libx264", "-preset", "veryfast")
	if info.HasAudio {
		args = append(args, "-c:a", "aac", "-b:a", "128k")
	} else {
		args = append(args, "-an")
	}
	args = append(args,
		"-b:v", strconv.Itoa(r.bitrate),
		"-maxrate", strconv.Itoa(r.bitrate*107/100),
		"-bufsize", strconv.Itoa(r.bitrate*150/100),
		"-f", "hls",
		"-hls_time", strconv.Itoa(p.cfg.SegmentTime),
		"-hls_playlist_type", "vod",
		"-hls_segment_filename", segPattern,
		playlist,
	)
	return args
}

func writeMasterPlaylist(path string, variants []hlsVariant) error {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	for _, v := range variants {
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d\n%s\n", v.bandwidth, v.width, v.height, v.rel)
	}
	return os.WriteFile(path, []byte(b.String()), 0644)
}

// ---------- DASH ----------

func (p *FFmpegProcessor) processDash(ctx context.Context, srcPath, outRoot string, info *probeInfo, renditions []rendition) (string, error) {
	dashDir := filepath.Join(outRoot, "dash")
	if err := os.MkdirAll(dashDir, 0755); err != nil {
		return "", err
	}
	mpdPath := filepath.Join(dashDir, "stream.mpd")

	args := []string{"-y", "-i", srcPath}
	for range renditions {
		args = append(args, "-map", "0:v:0")
	}
	if info.HasAudio {
		args = append(args, "-map", "0:a:0")
	} else {
		args = append(args, "-an")
	}

	args = append(args, "-c:v", "libx264", "-preset", "veryfast")
	if info.HasAudio {
		args = append(args, "-c:a", "aac", "-b:a", "128k")
	}

	for i, r := range renditions {
		args = append(args,
			fmt.Sprintf("-b:v:%d", i), strconv.Itoa(r.bitrate),
			fmt.Sprintf("-s:v:%d", i), fmt.Sprintf("%dx%d", r.width, r.height),
		)
	}

	args = append(args,
		"-use_template", "1",
		"-use_timeline", "1",
		"-seg_duration", strconv.Itoa(p.cfg.SegmentTime),
		"-init_seg_name", "init_$RepresentationID$.m4s",
		"-media_seg_name", "chunk_$RepresentationID$_$Number%05d$.m4s",
		"-f", "dash",
		mpdPath,
	)

	if err := runCommand(ctx, p.ffmpeg(), args...); err != nil {
		return "", err
	}
	return p.toURL(mpdPath), nil
}

// ---------- 水印与滤镜 ----------

func (p *FFmpegProcessor) videoFilter(r rendition) string {
	filter := fmt.Sprintf("scale=%d:%d", r.width, r.height)
	if wm := p.watermarkFilter(); wm != "" {
		filter += "," + wm
	}
	return filter
}

// watermarkFilter 生成水印过滤链；仅当已配置水印文本与字体时生效
func (p *FFmpegProcessor) watermarkFilter() string {
	text := p.cfg.WatermarkText
	font := p.cfg.WatermarkFont
	if text == "" || font == "" {
		return ""
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(text, `\`, `\\`), `'`, `\'`)
	return fmt.Sprintf("drawtext=text='%s':fontfile='%s':x=w-tw-20:y=h-th-20:fontcolor=white:fontsize=24:box=1:boxcolor=black@0.4:boxborderw=8", escaped, font)
}

// ---------- 内容理解 ----------

func deriveContentTags(task ProcessTask) string {
	text := strings.ToLower(task.Title + " " + task.Description + " " + task.Tags)
	categories := []struct {
		key   string
		words []string
	}{
		{"美食", []string{"美食", "吃", "做菜", "食谱", "美食教程", "cooking", "food"}},
		{"游戏", []string{"游戏", "电竞", "攻略", "game", "gaming", "snake", "贪吃蛇"}},
		{"音乐", []string{"音乐", "唱歌", "演奏", "music", "song"}},
		{"科技", []string{"科技", "数码", "编程", "代码", "tech", "code", "程序员"}},
		{"旅行", []string{"旅行", "旅游", "风景", "travel", "vlog"}},
		{"教育", []string{"教育", "学习", "教程", "课程", "education", "tutorial"}},
		{"运动", []string{"运动", "健身", "跑步", "篮球", "足球", "sport", "fitness"}},
		{"宠物", []string{"宠物", "猫", "狗", "萌宠", "pet"}},
		{"影视", []string{"影视", "电影", "电视剧", "剪辑", "movie", "film"}},
		{"时尚", []string{"时尚", "穿搭", "美妆", "fashion", "makeup"}},
		{"日常", []string{"日常", "生活", "分享", "daily", "life"}},
	}

	var tags []string
	for _, c := range categories {
		for _, w := range c.words {
			if strings.Contains(text, w) {
				tags = append(tags, c.key)
				break
			}
		}
	}
	return strings.Join(tags, ",")
}

// ---------- 工具 ----------

func (p *FFmpegProcessor) ffmpeg() string {
	if p.cfg.FFmpegPath != "" {
		return p.cfg.FFmpegPath
	}
	return "ffmpeg"
}

func (p *FFmpegProcessor) ffprobe() string {
	if p.cfg.FFmpegPath != "" {
		dir := filepath.Dir(p.cfg.FFmpegPath)
		return filepath.Join(dir, "ffprobe")
	}
	return "ffprobe"
}

func (p *FFmpegProcessor) updateState(ctx context.Context, id uint, state string) {
	_ = p.update(ctx, id, map[string]interface{}{"process_state": state})
}

func (p *FFmpegProcessor) update(ctx context.Context, id uint, updates map[string]interface{}) error {
	if p.updater == nil {
		return nil
	}
	return p.updater.UpdateVideo(ctx, id, updates)
}

func (p *FFmpegProcessor) toURL(filePath string) string {
	rel, err := filepath.Rel(p.uploadDir, filePath)
	if err != nil {
		return ""
	}
	rel = filepath.ToSlash(rel)
	return strings.TrimRight(p.baseURL, "/") + "/" + rel
}

func runCommand(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w: %s", bin, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
