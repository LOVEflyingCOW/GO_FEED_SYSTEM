package testhelper

import (
	"context"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/mall"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type TestDB struct {
	DB      *gorm.DB
	Account *account.AccountRepository
	Video   *video.VideoRepository
	Like    *like.LikeRepository
	Comment *comment.CommentRepository
	Social  *social.SocialRepository
	Mall    *mall.Repository
}

func NewTestDB(dsn ...string) *TestDB {
	path := ":memory:"
	if len(dsn) > 0 && dsn[0] != "" {
		path = dsn[0]
	}

	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger:         logger.Default.LogMode(logger.Silent),
		TranslateError: true, // 与线上一致：唯一索引冲突翻译成 gorm.ErrDuplicatedKey
	})
	if err != nil {
		panic("failed to open sqlite test db: " + err.Error())
	}

	err = db.AutoMigrate(
		&account.Account{},
		&video.Video{},
		&like.Like{},
		&comment.Comment{},
		&social.Follow{},
		&mall.Product{},
		&mall.Order{},
		&mall.OrderItem{},
	)
	if err != nil {
		panic("failed to auto migrate: " + err.Error())
	}

	return &TestDB{
		DB:      db,
		Account: account.NewAccountRepository(db),
		Video:   video.NewVideoRepository(db),
		Like:    like.NewLikeRepository(db),
		Comment: comment.NewCommentRepository(db),
		Social:  social.NewSocialRepository(db),
		Mall:    mall.NewRepository(db),
	}
}

func (t *TestDB) Cleanup() {
	sqlDB, err := t.DB.DB()
	if err == nil {
		_ = sqlDB.Close()
	}
}

func (t *TestDB) CreateAccount(username, password string) *account.Account {
	acc := &account.Account{
		Username: username,
		Password: password,
	}
	if err := t.Account.CreateAccount(context.Background(), acc); err != nil {
		panic("failed to create test account: " + err.Error())
	}
	return acc
}

func (t *TestDB) CreateVideo(accountID uint, title string) *video.Video {
	v := &video.Video{
		AccountID: accountID,
		Username:  "testuser",
		Title:     title,
		VideoPath: "test.mp4",
		CoverPath: "test.jpg",
		Tags:      "test,golang",
	}
	if err := t.Video.CreateVideo(context.Background(), v); err != nil {
		panic("failed to create test video: " + err.Error())
	}
	return v
}
