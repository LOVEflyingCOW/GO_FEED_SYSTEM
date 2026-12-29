// 数据库迁移工具。表结构由 internal/db/migrations 下的 goose SQL 迁移管理。
//
//	go run ./cmd/migrate up        升级到最新版本（服务启动时默认也会执行，见 database.auto_migrate）
//	go run ./cmd/migrate status    列出未执行的迁移
//	go run ./cmd/migrate down      回滚最近一次迁移（仅本地调试）
//	go run ./cmd/migrate baseline  从空库按 GORM 模型生成基线 SQL，用于模型变更后重新生成基线
package main

import (
	"fmt"
	"os"
	"strings"

	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/db"

	"gorm.io/gorm"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/config.yaml"
	}
	cfg, _, err := config.LoadLocalDev(configPath)
	if err != nil {
		fail("load config: %v", err)
	}

	gormDB, err := db.NewDB(cfg.Database)
	if err != nil {
		fail("connect database: %v", err)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		fail("get sql.DB: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	switch command {
	case "up":
		n, err := db.Migrate(sqlDB)
		if err != nil {
			fail("%v", err)
		}
		fmt.Printf("applied %d migration(s)\n", n)
	case "status":
		pending, err := db.PendingMigrations(sqlDB)
		if err != nil {
			fail("%v", err)
		}
		if len(pending) == 0 {
			fmt.Println("database is up to date")
			return
		}
		fmt.Println("pending migrations:")
		for _, v := range pending {
			fmt.Printf("  %d\n", v)
		}
		os.Exit(1)
	case "down":
		if err := db.MigrateDown(sqlDB); err != nil {
			fail("%v", err)
		}
		fmt.Println("rolled back one migration")
	case "baseline":
		if err := printBaseline(gormDB); err != nil {
			fail("%v", err)
		}
	default:
		usage()
		os.Exit(2)
	}
}

// printBaseline 在当前（空）库上按 GORM 模型建表，再输出每个表的建表语句，
// 全部改写成 CREATE TABLE IF NOT EXISTS，直接可以放进基线迁移文件。
func printBaseline(gormDB *gorm.DB) error {
	if err := db.AutoMigrate(gormDB); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	var tables []string
	if err := gormDB.Raw("SHOW TABLES").Scan(&tables).Error; err != nil {
		return fmt.Errorf("list tables: %w", err)
	}
	var out strings.Builder
	for _, table := range tables {
		if strings.HasPrefix(table, "goose_db_version") {
			continue
		}
		var name, createTable string
		row := gormDB.Raw("SHOW CREATE TABLE `" + table + "`").Row()
		if err := row.Scan(&name, &createTable); err != nil {
			return fmt.Errorf("show create table %s: %w", table, err)
		}
		stmt := strings.Replace(createTable, "CREATE TABLE", "CREATE TABLE IF NOT EXISTS", 1)
		out.WriteString(stmt)
		out.WriteString(";\n\n")
	}
	fmt.Print(out.String())
	return nil
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: migrate <up|status|down|baseline>`)
}

func fail(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "migrate: "+format+"\n", args...)
	os.Exit(1)
}
