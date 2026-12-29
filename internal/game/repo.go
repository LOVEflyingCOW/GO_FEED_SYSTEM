package game

import (
	"context"

	"feedsystem_video_go/internal/pkg/dbutil"

	"gorm.io/gorm"
)

// GameRepo 定义小游戏仓库接口，用于解耦具体实现
type GameRepo interface {
	CreateGame(ctx context.Context, game *Game) error
	FindByID(ctx context.Context, id uint) (*Game, error)
	FindByTitle(ctx context.Context, title string) (*Game, error)
	DeleteGame(ctx context.Context, id uint) error
	ListGames(ctx context.Context, page, limit int, keyword string) ([]*Game, int64, error)
	ListByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Game, int64, error)
	IncreasePlayCount(ctx context.Context, gameID uint) error
}

type GameRepository struct {
	db *gorm.DB
}

var _ GameRepo = (*GameRepository)(nil)

func NewGameRepository(db *gorm.DB) *GameRepository {
	return &GameRepository{db: db}
}

func (gr *GameRepository) CreateGame(ctx context.Context, game *Game) error {
	return gr.db.WithContext(ctx).Create(game).Error
}

func (gr *GameRepository) FindByID(ctx context.Context, id uint) (*Game, error) {
	var game Game
	if err := gr.db.WithContext(ctx).First(&game, id).Error; err != nil {
		return nil, err
	}
	return &game, nil
}

func (gr *GameRepository) FindByTitle(ctx context.Context, title string) (*Game, error) {
	var game Game
	if err := gr.db.WithContext(ctx).Where("title = ?", title).First(&game).Error; err != nil {
		return nil, err
	}
	return &game, nil
}

func (gr *GameRepository) DeleteGame(ctx context.Context, id uint) error {
	result := gr.db.WithContext(ctx).Delete(&Game{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (gr *GameRepository) ListGames(ctx context.Context, page, limit int, keyword string) ([]*Game, int64, error) {
	var games []*Game
	var total int64

	q := gr.db.WithContext(ctx).Model(&Game{})
	if keyword != "" {
		q = q.Where("("+dbutil.LikeExpr("title")+" OR "+dbutil.LikeExpr("description")+")", dbutil.ContainsPattern(keyword), dbutil.ContainsPattern(keyword))
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&games).Error; err != nil {
		return nil, 0, err
	}

	return games, total, nil
}

func (gr *GameRepository) ListByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Game, int64, error) {
	var games []*Game
	var total int64

	q := gr.db.WithContext(ctx).Model(&Game{}).Where("author_id = ?", accountID)

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&games).Error; err != nil {
		return nil, 0, err
	}

	return games, total, nil
}

func (gr *GameRepository) IncreasePlayCount(ctx context.Context, gameID uint) error {
	return gr.db.WithContext(ctx).Model(&Game{}).Where("id = ?", gameID).UpdateColumn("play_count", gorm.Expr("play_count + ?", 1)).Error
}
