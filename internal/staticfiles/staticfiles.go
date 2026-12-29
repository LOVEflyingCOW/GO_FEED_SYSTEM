// Package staticfiles 提供只服务上传目录的静态文件 handler。
//
// 上传目录里的文件来自用户，不能像普通静态目录那样原样提供：
// 其他路径只允许媒体类型，.html / .js 一律 404；小游戏目录保留网页类型，
// 但页面带 CSP 沙箱，脚本拿不到本站的同源权限。
package staticfiles

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// gamesPrefix 是小游戏页面所在的子目录，只有这里允许提供网页类型。
const gamesPrefix = "/games/"

// mediaTypes 是允许对外提供的媒体文件及 Content-Type，显式设置，不靠浏览器嗅探。
var mediaTypes = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".m3u8": "application/vnd.apple.mpegurl",
	".mpd":  "application/dash+xml",
	".m4s":  "video/iso.segment",
	".ts":   "video/mp2t",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".ico":  "image/x-icon",
}

// gameAssetTypes 是小游戏目录里额外允许的网页资源类型。
var gameAssetTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".map":   "application/json",
	".wasm":  "application/wasm",
	".svg":   "image/svg+xml",
	".txt":   "text/plain; charset=utf-8",
	".ttf":   "font/ttf",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".mp3":   "audio/mpeg",
	".ogg":   "audio/ogg",
	".wav":   "audio/wav",
}

// playlistTypes 的内容会被转码流程改写，不能长缓存。
var playlistTypes = map[string]bool{".m3u8": true, ".mpd": true}

// Options 配置静态文件 handler。
type Options struct {
	// Dir 是上传目录
	Dir string
	// FrameAncestors 是允许把小游戏页面嵌进 iframe 的来源（前端地址）
	FrameAncestors []string
}

// Handler 返回上传目录的静态文件 handler，支持 Range 请求。
func Handler(opts Options) http.Handler {
	root, err := filepath.Abs(opts.Dir)
	if err != nil {
		root = opts.Dir
	}

	frameAncestors := "'self'"
	for _, origin := range opts.FrameAncestors {
		if origin = strings.TrimSpace(origin); origin != "" {
			frameAncestors += " " + origin
		}
	}
	gameAssetsCSP := "sandbox allow-scripts allow-forms allow-pointer-lock; frame-ancestors " + frameAncestors

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		// 先规范成以 / 开头的干净路径：.. 被消解，无法逃出上传目录
		name := path.Clean("/" + r.URL.Path)
		full := filepath.Join(root, filepath.FromSlash(name))
		if !strings.HasPrefix(strings.ToLower(full), strings.ToLower(root)+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}

		ext := strings.ToLower(filepath.Ext(name))
		isGame := strings.HasPrefix(name, gamesPrefix)
		contentType, isPage, ok := resolveType(ext, isGame)
		if !ok {
			http.NotFound(w, r)
			return
		}

		file, err := os.Open(full)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = file.Close() }()
		info, err := file.Stat()
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}

		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Disposition", "inline")
		if isPage {
			// 小游戏页面要能被前端 iframe 嵌入；沙箱不给同源权限，脚本读不到本站的存储
			h.Del("X-Frame-Options")
			h.Set("Content-Security-Policy", gameAssetsCSP)
		} else if isGame {
			// 沙箱页面的来源是 null，fetch 本地资源需要服务端允许跨域读取；这些是不带凭据的公开静态资源
			h.Set("Access-Control-Allow-Origin", "*")
		}

		if playlistTypes[ext] {
			h.Set("Cache-Control", "no-cache")
		} else {
			// 上传文件名里带纳秒时间戳，同名文件不会被改写，可以长缓存
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}

		http.ServeContent(w, r, name, modTime(info), file)
	})
}

// resolveType 返回扩展名对应的 Content-Type，以及它是否是可执行的页面（HTML）。
func resolveType(ext string, isGame bool) (contentType string, isPage bool, ok bool) {
	if contentType, ok = mediaTypes[ext]; ok {
		return contentType, false, true
	}
	if isGame {
		if contentType, ok = gameAssetTypes[ext]; ok {
			return contentType, ext == ".html" || ext == ".htm", true
		}
	}
	return "", false, false
}

// modTime 把修改时间截断到秒，与 Last-Modified 的精度一致，避免条件请求总是判为已修改
func modTime(info os.FileInfo) time.Time {
	return info.ModTime().Truncate(time.Second)
}
