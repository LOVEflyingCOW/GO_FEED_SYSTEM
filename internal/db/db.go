package db

import (
	"fmt"
	"time"

	"feedsystem_video_go/internal/config"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func NewDB(cfg config.DatabaseConfig) (*gorm.DB, error) {
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.DBName)

	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger:         newGormLogger(),
		TranslateError: true, // 唯一索引等错误翻译成 gorm 哨兵错误，业务代码不用认各数据库的错误码
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	// 连接池上限按单个实例的承载能力设置；空闲连接和最大存活时间避免长时间运行后连接陈旧
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(time.Hour)
	sqlDB.SetConnMaxIdleTime(10 * time.Minute)

	return db, nil
}

// AutoMigrate 按 GORM 模型建表。线上表结构由 migrations/ 里的 goose 迁移管理（见 migrate.go），
// 这个函数只用于从空库生成基线迁移（go run ./cmd/migrate baseline）和测试库。
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(Models()...)
}

func CloseDB(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
