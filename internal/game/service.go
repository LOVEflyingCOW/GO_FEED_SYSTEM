package game

import (
	"context"
	"errors"
	"mime/multipart"
	"strconv"
	"strings"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/pkg/logger"

	"gorm.io/gorm"
)

type GameService struct {
	gameRepository GameRepo
	accountRepo    account.AccountRepo
	redisClient    *redis.Client
	uploadService  *UploadService
	baseURL        string
}

func NewGameService(gameRepository GameRepo, accountRepo account.AccountRepo, redisClient *redis.Client, uploadService *UploadService, baseURL string) *GameService {
	return &GameService{
		gameRepository: gameRepository,
		accountRepo:    accountRepo,
		redisClient:    redisClient,
		uploadService:  uploadService,
		baseURL:        baseURL,
	}
}

// EnsureBuiltinSnake 在启动时确保内置贪吃蛇游戏存在（按标题查重，避免重复创建）
func (gs *GameService) EnsureBuiltinSnake(ctx context.Context) error {
	if _, err := gs.gameRepository.FindByTitle(ctx, builtinSnakeTitle); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	game := &Game{
		AccountID:   0,
		Username:    "官方",
		Title:       builtinSnakeTitle,
		Description: "经典贪吃蛇小游戏：吃食物变长，不要撞墙或撞到自己。",
		IconPath:    "",
		IconURL:     "",
		PlayPath:    builtinSnakeMarker,
		PlayURL:     builtinSnakeMarker,
	}
	if err := gs.gameRepository.CreateGame(ctx, game); err != nil {
		return err
	}
	logger.Printf("[GameService] builtin snake game seeded, id=%d", game.ID)
	return nil
}

// buildPlayURL 内置游戏路径直接透传标记，上传游戏拼接静态资源 URL
func (gs *GameService) buildPlayURL(playPath string) string {
	if strings.HasPrefix(playPath, "builtin:") {
		return playPath
	}
	return gs.baseURL + "/" + playPath
}

// buildIconURL 拼接图标 URL，空路径返回空字符串
func (gs *GameService) buildIconURL(iconPath string) string {
	if iconPath == "" {
		return ""
	}
	return gs.baseURL + "/" + iconPath
}

func (gs *GameService) UploadGame(ctx context.Context, accountID uint, title, description string, gameFile *multipart.FileHeader, iconFile *multipart.FileHeader) (*UploadGameResponse, error) {
	if title == "" {
		return nil, apierror.ErrGameTitleRequired
	}

	acc, err := gs.accountRepo.FindByID(ctx, accountID)
	if err != nil {
		return nil, err
	}

	return gs.uploadService.UploadGame(ctx, accountID, acc.Username, title, description, gameFile, iconFile)
}

func (gs *GameService) GetGame(ctx context.Context, gameID uint) (*GetGameResponse, error) {
	game, err := gs.gameRepository.FindByID(ctx, gameID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrGameNotFound
		}
		return nil, err
	}

	username := game.Username
	avatarURL := ""
	if game.AccountID != 0 {
		acc, err := gs.accountRepo.FindByID(ctx, game.AccountID)
		if err != nil {
			return nil, err
		}
		username = acc.Username
		avatarURL = acc.AvatarURL
	}

	return &GetGameResponse{
		ID:          game.ID,
		AccountID:   game.AccountID,
		Username:    username,
		AvatarURL:   avatarURL,
		Title:       game.Title,
		Description: game.Description,
		IconURL:     gs.buildIconURL(game.IconPath),
		PlayURL:     gs.buildPlayURL(game.PlayPath),
		PlayCount:   game.PlayCount,
		CreatedAt:   game.CreatedAt,
	}, nil
}

func (gs *GameService) ListGames(ctx context.Context, page, limit int, keyword string) (*ListGamesResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	games, total, err := gs.gameRepository.ListGames(ctx, page, limit, keyword)
	if err != nil {
		return nil, err
	}

	responses := gs.assembleList(ctx, games)
	return &ListGamesResponse{Games: responses, Total: total}, nil
}

func (gs *GameService) ListMyGames(ctx context.Context, accountID uint, page, limit int) (*ListGamesResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	games, total, err := gs.gameRepository.ListByAccountID(ctx, accountID, page, limit)
	if err != nil {
		return nil, err
	}

	responses := gs.assembleList(ctx, games)
	return &ListGamesResponse{Games: responses, Total: total}, nil
}

func (gs *GameService) assembleList(ctx context.Context, games []*Game) []GetGameResponse {
	responses := make([]GetGameResponse, 0, len(games))
	if len(games) == 0 {
		return responses
	}

	accountIDs := make([]uint, 0, len(games))
	seen := make(map[uint]bool)
	for _, g := range games {
		if g.AccountID != 0 && !seen[g.AccountID] {
			seen[g.AccountID] = true
			accountIDs = append(accountIDs, g.AccountID)
		}
	}

	accountMap := make(map[uint]*account.Account)
	if len(accountIDs) > 0 {
		if accounts, err := gs.accountRepo.FindByIDs(ctx, accountIDs); err == nil {
			for _, acc := range accounts {
				accountMap[acc.ID] = acc
			}
		}
	}

	for _, g := range games {
		username := g.Username
		avatarURL := ""
		if g.AccountID != 0 {
			if acc, ok := accountMap[g.AccountID]; ok && acc != nil {
				username = acc.Username
				avatarURL = acc.AvatarURL
			}
		}
		responses = append(responses, GetGameResponse{
			ID:          g.ID,
			AccountID:   g.AccountID,
			Username:    username,
			AvatarURL:   avatarURL,
			Title:       g.Title,
			Description: g.Description,
			IconURL:     gs.buildIconURL(g.IconPath),
			PlayURL:     gs.buildPlayURL(g.PlayPath),
			PlayCount:   g.PlayCount,
			CreatedAt:   g.CreatedAt,
		})
	}
	return responses
}

func (gs *GameService) ReportPlay(ctx context.Context, gameID uint) error {
	if _, err := gs.gameRepository.FindByID(ctx, gameID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apierror.ErrGameNotFound
		}
		return err
	}
	return gs.gameRepository.IncreasePlayCount(ctx, gameID)
}

func (gs *GameService) DeleteGame(ctx context.Context, gameID, accountID uint) error {
	game, err := gs.gameRepository.FindByID(ctx, gameID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apierror.ErrGameNotFound
		}
		return err
	}
	if game.AccountID != accountID {
		// 已登录但不是作者：是权限问题而不是未认证
		return apierror.ErrAccessDenied
	}
	if err := gs.gameRepository.DeleteGame(ctx, gameID); err != nil {
		return err
	}
	return gs.uploadService.DeleteGameFiles(game.PlayPath, game.IconPath)
}

func (gs *GameService) SubmitScore(ctx context.Context, gameID, accountID uint, score int64) (*SubmitScoreResponse, error) {
	if _, err := gs.gameRepository.FindByID(ctx, gameID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrGameNotFound
		}
		return nil, err
	}

	// 排行榜存在 Redis 有序集合里；没有 Redis 时明确告诉客户端不可用，而不是空指针崩溃
	if gs.redisClient == nil {
		return nil, apierror.ErrServiceUnavailable
	}

	member := strconv.FormatUint(uint64(accountID), 10)
	key := gs.redisClient.Key("games:leaderboard:%d", gameID)

	if err := gs.redisClient.ZAddMax(ctx, key, member, float64(score)); err != nil {
		return nil, err
	}

	rank, err := gs.redisClient.ZRevRank(ctx, key, member)
	if err != nil {
		logger.Printf("[WARN] [GameService] failed to get rank: %v", err)
		rank = -1
	}
	if rank >= 0 {
		rank++
	}

	return &SubmitScoreResponse{Score: score, Rank: rank}, nil
}

func (gs *GameService) GetLeaderboard(ctx context.Context, gameID uint, limit int) ([]LeaderboardEntry, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	if _, err := gs.gameRepository.FindByID(ctx, gameID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrGameNotFound
		}
		return nil, err
	}

	if gs.redisClient == nil {
		return []LeaderboardEntry{}, nil
	}

	key := gs.redisClient.Key("games:leaderboard:%d", gameID)
	zs, err := gs.redisClient.ZRevRangeWithScores(ctx, key, 0, int64(limit-1))
	if err != nil {
		return nil, err
	}

	entries := make([]LeaderboardEntry, 0, len(zs))
	if len(zs) == 0 {
		return entries, nil
	}

	accountIDs := make([]uint, 0, len(zs))
	for _, z := range zs {
		id, perr := strconv.ParseUint(z.Member.(string), 10, 64)
		if perr != nil {
			continue
		}
		accountIDs = append(accountIDs, uint(id))
	}

	accountMap := make(map[uint]*account.Account)
	if accounts, aerr := gs.accountRepo.FindByIDs(ctx, accountIDs); aerr == nil {
		for _, acc := range accounts {
			accountMap[acc.ID] = acc
		}
	}

	rank := int64(1)
	for _, z := range zs {
		member, ok := z.Member.(string)
		if !ok {
			continue
		}
		id, perr := strconv.ParseUint(member, 10, 64)
		if perr != nil {
			continue
		}
		username := ""
		avatarURL := ""
		if acc, ok := accountMap[uint(id)]; ok && acc != nil {
			username = acc.Username
			avatarURL = acc.AvatarURL
		}
		entries = append(entries, LeaderboardEntry{
			Rank:      rank,
			AccountID: uint(id),
			Username:  username,
			AvatarURL: avatarURL,
			Score:     z.Score,
		})
		rank++
	}

	return entries, nil
}
