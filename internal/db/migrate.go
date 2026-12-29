package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"time"

	"github.com/pressly/goose/v3"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/aichat"
	"feedsystem_video_go/internal/aiprofile"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/game"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/mall"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/moderation"
	"feedsystem_video_go/internal/search"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai"
)

// 全部数据模型。表结构由 migrations/ 里的 SQL 迁移管理，这份列表只用来生成基线
// （go run ./cmd/migrate baseline）和给测试库建表。
func Models() []interface{} {
	return []interface{}{
		&account.Account{},
		&video.Video{},
		&like.Like{},
		&comment.Comment{},
		&social.Follow{},
		&message.Message{},
		&search.SearchHistory{},
		&search.HotSearch{},
		&mall.Product{},
		&mall.Order{},
		&mall.OrderItem{},
		&game.Game{},
		&moderation.Report{},
		&moderation.ModerationRecord{},
		&videoai.VideoAIMeta{},
		&aiprofile.BehaviorEvent{},
		&aiprofile.InterestProfile{},
		&aichat.ChatConversation{},
		&aichat.ChatMessage{},
	}
}

//go:embed migrations/*.sql
var migrationFS embed.FS

// migrateTimeout 是单次迁移（含等待锁）的上限。
const migrateTimeout = 2 * time.Minute

func migrationProvider(sqlDB *sql.DB) (*goose.Provider, error) {
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectMySQL, sqlDB, fsys)
}

// Migrate 把数据库升级到最新版本。版本记录在 goose_db_version 表里。
// 对已经有表、但从没记录过版本的旧库同样可用：基线迁移全部是 CREATE TABLE IF NOT EXISTS，
// 后续迁移在加约束前先清理旧数据。
// 注意不要调用 provider.Close()：它会关掉传进去的 *sql.DB，而连接池还要给服务用。
func Migrate(sqlDB *sql.DB) (int, error) {
	provider, err := migrationProvider(sqlDB)
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), migrateTimeout)
	defer cancel()

	results, err := provider.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("migrate up: %w", err)
	}
	return len(results), nil
}

// MigrationStatus 是一条迁移的版本与执行情况。
type MigrationStatus struct {
	Version int64
	Applied bool
}

// PendingMigrations 返回尚未执行的迁移版本。
func PendingMigrations(sqlDB *sql.DB) ([]int64, error) {
	provider, err := migrationProvider(sqlDB)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), migrateTimeout)
	defer cancel()
	status, err := provider.Status(ctx)
	if err != nil {
		return nil, err
	}
	pending := make([]int64, 0)
	for _, s := range status {
		if s.State == goose.StatePending {
			pending = append(pending, s.Source.Version)
		}
	}
	return pending, nil
}

// MigrateDown 回滚最近的一次迁移，供本地调试使用。
func MigrateDown(sqlDB *sql.DB) error {
	provider, err := migrationProvider(sqlDB)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), migrateTimeout)
	defer cancel()
	_, err = provider.Down(ctx)
	return err
}
