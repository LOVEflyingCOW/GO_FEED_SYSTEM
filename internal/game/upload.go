package game

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"feedsystem_video_go/internal/apierror"
)

const (
	maxGameSize = 20 << 20 // 游戏包最大 20MB
	maxIconSize = 5 << 20  // 图标最大 5MB
	gamesSubDir = "games"
	entryHTML   = "index.html"
)

// UploadService 小游戏上传服务
type UploadService struct {
	gameRepository *GameRepository
	uploadDir      string
	baseURL        string
}

func NewUploadService(gameRepository *GameRepository, uploadDir, baseURL string) *UploadService {
	return &UploadService{
		gameRepository: gameRepository,
		uploadDir:      uploadDir,
		baseURL:        baseURL,
	}
}

// UploadGame 上传并解压游戏包，创建游戏记录
func (us *UploadService) UploadGame(ctx context.Context, accountID uint, username, title, description string, gameFile *multipart.FileHeader, iconFile *multipart.FileHeader) (*UploadGameResponse, error) {
	if err := os.MkdirAll(filepath.Join(us.uploadDir, gamesSubDir), 0755); err != nil {
		return nil, fmt.Errorf("failed to create game directory: %w", err)
	}

	// 目录名带纳秒时间戳：同一账号在同一秒内连续上传时，秒级时间戳会让后一次落进前一次的目录
	dirName := fmt.Sprintf("%d_%d_%d", accountID, time.Now().UnixNano(), os.Getpid())
	targetDir := filepath.Join(us.uploadDir, gamesSubDir, dirName)

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create target directory: %w", err)
	}

	iconPath := ""

	cleanup := func() {
		_ = os.RemoveAll(targetDir)
		if iconPath != "" {
			_ = os.Remove(filepath.Join(us.uploadDir, iconPath))
		}
	}

	entryFile, err := us.saveAndExtract(gameFile, targetDir)
	if err != nil {
		cleanup()
		return nil, err
	}

	playRel := filepath.ToSlash(filepath.Join(gamesSubDir, dirName, entryFile))

	if iconFile != nil {
		iconPath, err = us.saveIcon(iconFile, accountID, dirName)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("failed to save icon: %w", err)
		}
	}

	game := &Game{
		AccountID:   accountID,
		Username:    username,
		Title:       title,
		Description: description,
		IconPath:    iconPath,
		IconURL:     iconURL(us.baseURL, iconPath),
		PlayPath:    playRel,
		PlayURL:     us.baseURL + "/" + playRel,
	}

	if err := us.gameRepository.CreateGame(ctx, game); err != nil {
		cleanup()
		return nil, fmt.Errorf("failed to create game record: %w", err)
	}

	return &UploadGameResponse{
		GameID:  game.ID,
		Title:   game.Title,
		PlayURL: game.PlayURL,
		IconURL: game.IconURL,
	}, nil
}

// DeleteGameFiles 删除游戏目录与图标文件
func (us *UploadService) DeleteGameFiles(playPath, iconPath string) error {
	if playPath != "" {
		rel := filepath.ToSlash(playPath)
		parts := strings.Split(rel, "/")
		// games/{dirName}/entry.html -> 删除 games/{dirName}
		idx := -1
		for i, p := range parts {
			if p == gamesSubDir {
				idx = i
				break
			}
		}
		if idx >= 0 && idx+1 < len(parts) {
			dir := filepath.Join(us.uploadDir, gamesSubDir, parts[idx+1])
			if err := os.RemoveAll(dir); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	if iconPath != "" {
		if err := os.Remove(filepath.Join(us.uploadDir, iconPath)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func iconURL(baseURL, iconPath string) string {
	if iconPath == "" {
		return ""
	}
	return baseURL + "/" + filepath.ToSlash(iconPath)
}

// saveAndExtract 将游戏包保存并解压到目标目录，返回入口文件相对路径
func (us *UploadService) saveAndExtract(file *multipart.FileHeader, targetDir string) (string, error) {
	if file == nil {
		return "", apierror.ErrGameFileRequired
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".zip" && ext != ".html" && ext != ".htm" {
		return "", apierror.ErrInvalidFileType
	}
	if file.Size > maxGameSize {
		return "", apierror.ErrFileTooLarge
	}

	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()
	switch ext {
	case ".zip":
		tmpPath := filepath.Join(targetDir, "game.zip")
		dst, err := os.Create(tmpPath)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(dst, src); err != nil {
			_ = dst.Close()
			_ = os.Remove(tmpPath)
			return "", err
		}
		if err := dst.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return "", err
		}

		if err := extractZip(tmpPath, targetDir); err != nil {
			_ = os.Remove(tmpPath)
			return "", err
		}
		_ = os.Remove(tmpPath)
	default:
		dst, err := os.Create(filepath.Join(targetDir, entryHTML))
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(dst, src); err != nil {
			_ = dst.Close()
			return "", err
		}
		if err := dst.Close(); err != nil {
			return "", err
		}
	}

	return findEntryFile(targetDir)
}

func (us *UploadService) saveIcon(file *multipart.FileHeader, accountID uint, dirName string) (string, error) {
	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowed := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true}
	if !allowed[ext] {
		return "", apierror.ErrInvalidFileType
	}
	if file.Size > maxIconSize {
		return "", apierror.ErrFileTooLarge
	}

	filename := fmt.Sprintf("%d_%d_%s_icon%s", accountID, time.Now().UnixNano(), dirName, ext)
	filePath := filepath.Join(us.uploadDir, gamesSubDir, filename)

	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()
	dst, err := os.Create(filePath)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(filePath)
		return "", err
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(filePath)
		return "", err
	}

	return filepath.ToSlash(filepath.Join(gamesSubDir, filename)), nil
}

// extractZip 安全解压 zip（防止目录穿越），写入 destDir
func extractZip(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	for _, f := range r.File {
		name := filepath.Clean(f.Name)
		if name == "." {
			continue
		}
		if filepath.IsAbs(name) || strings.HasPrefix(name, "..") {
			return errors.New("invalid path in archive")
		}
		target := filepath.Join(destDir, name)
		if !strings.HasPrefix(target, filepath.Clean(destDir)+string(os.PathSeparator)) {
			return errors.New("invalid path in archive")
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}

		reader, err := f.Open()
		if err != nil {
			return err
		}
		writer, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			_ = reader.Close()
			return err
		}
		_, err = io.Copy(writer, reader)
		_ = reader.Close()
		_ = writer.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// findEntryFile 在解压目录中定位入口 HTML，优先 index.html
func findEntryFile(targetDir string) (string, error) {
	cleanDir := filepath.Clean(targetDir)
	indexFile := ""
	anyHTML := ""

	_ = filepath.WalkDir(cleanDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		lower := strings.ToLower(d.Name())
		if indexFile == "" && lower == entryHTML {
			indexFile = path
		}
		if anyHTML == "" && strings.HasSuffix(lower, ".html") {
			anyHTML = path
		}
		return nil
	})

	entry := indexFile
	if entry == "" {
		entry = anyHTML
	}
	if entry == "" {
		return "", apierror.ErrGamePackageInvalid
	}

	rel, err := filepath.Rel(cleanDir, entry)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}
