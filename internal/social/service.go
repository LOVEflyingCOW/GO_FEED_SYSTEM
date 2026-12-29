package social

import (
	"context"
	"errors"
	"fmt"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/pkg/logger"

	"gorm.io/gorm"
)

const (
	followLockTTL     = 2 * time.Second
	followLockRetries = 2
)

type SocialService struct {
	socialRepository  SocialRepo
	accountRepository account.AccountRepo
	cache             *redis.Client
	profileStats      ProfileStats
}

func NewSocialService(socialRepository SocialRepo, accountRepository account.AccountRepo, cache *redis.Client) *SocialService {
	return &SocialService{
		socialRepository:  socialRepository,
		accountRepository: accountRepository,
		cache:             cache,
	}
}

// SetProfileStats 注入作品与获赞统计的来源；未注入时个人主页里这两项为 0。
func (ss *SocialService) SetProfileStats(stats ProfileStats) {
	ss.profileStats = stats
}

// acquireFollowLock 获取关注分布式锁，返回释放函数；cache 未配置时返回 nil
func (ss *SocialService) acquireFollowLock(ctx context.Context, accountID, targetID uint) (func(), error) {
	if ss.cache == nil {
		return nil, nil
	}

	lockKey := ss.cache.Key("follow:lock:%d:%d", accountID, targetID)
	token := fmt.Sprintf("%d-%d-%d", accountID, targetID, time.Now().UnixNano())

	ok, err := ss.cache.Lock(ctx, lockKey, token, followLockTTL, followLockRetries)
	if err != nil {
		logger.Warn("SocialService", "failed to acquire follow lock: %v", err)
		return nil, err
	}
	if !ok {
		return nil, apierror.ErrSystemBusy
	}

	return func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := ss.cache.Unlock(unlockCtx, lockKey, token); err != nil {
			logger.Warn("SocialService", "failed to release follow lock: %v", err)
		}
	}, nil
}

func (ss *SocialService) Follow(ctx context.Context, accountID, targetID uint) (*FollowResponse, error) {
	if accountID == targetID {
		return nil, apierror.ErrCannotFollowSelf
	}

	_, err := ss.accountRepository.FindByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrTargetAccountNotFound
		}
		return nil, err
	}

	unlock, err := ss.acquireFollowLock(ctx, accountID, targetID)
	if err != nil {
		return nil, err
	}
	if unlock != nil {
		defer unlock()
	}

	isFollowing, err := ss.socialRepository.IsFollowing(ctx, accountID, targetID)
	if err != nil {
		return nil, err
	}

	if isFollowing {
		return &FollowResponse{
			AccountID: accountID,
			TargetID:  targetID,
			IsFollow:  true,
		}, nil
	}

	if err := ss.socialRepository.Follow(ctx, accountID, targetID); err != nil {
		return nil, err
	}

	return &FollowResponse{
		AccountID: accountID,
		TargetID:  targetID,
		IsFollow:  true,
	}, nil
}

func (ss *SocialService) Unfollow(ctx context.Context, accountID, targetID uint) (*FollowResponse, error) {
	unlock, err := ss.acquireFollowLock(ctx, accountID, targetID)
	if err != nil {
		return nil, err
	}
	if unlock != nil {
		defer unlock()
	}

	if err := ss.socialRepository.Unfollow(ctx, accountID, targetID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrNotFollowing
		}
		return nil, err
	}

	return &FollowResponse{
		AccountID: accountID,
		TargetID:  targetID,
		IsFollow:  false,
	}, nil
}

func (ss *SocialService) GetFollowers(ctx context.Context, targetID uint, page, limit int) ([]FollowerResponse, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	follows, total, err := ss.socialRepository.GetFollowers(ctx, targetID, page, limit)
	if err != nil {
		return nil, 0, err
	}

	accountIDs := make([]uint, 0, len(follows))
	for _, f := range follows {
		accountIDs = append(accountIDs, f.AccountID)
	}

	accountMap := make(map[uint]*account.Account)
	if len(accountIDs) > 0 {
		accounts, err := ss.accountRepository.FindByIDs(ctx, accountIDs)
		if err != nil {
			return nil, 0, err
		}
		for _, acc := range accounts {
			accountMap[acc.ID] = acc
		}
	}

	response := make([]FollowerResponse, 0, len(follows))
	for _, f := range follows {
		acc, ok := accountMap[f.AccountID]
		if !ok {
			continue
		}
		response = append(response, FollowerResponse{
			ID:        acc.ID,
			Username:  acc.Username,
			AvatarURL: acc.AvatarURL,
		})
	}

	return response, total, nil
}

func (ss *SocialService) GetFollowing(ctx context.Context, accountID uint, page, limit int) ([]FollowingResponse, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	follows, total, err := ss.socialRepository.GetFollowing(ctx, accountID, page, limit)
	if err != nil {
		return nil, 0, err
	}

	targetIDs := make([]uint, 0, len(follows))
	for _, f := range follows {
		targetIDs = append(targetIDs, f.TargetID)
	}

	accountMap := make(map[uint]*account.Account)
	if len(targetIDs) > 0 {
		accounts, err := ss.accountRepository.FindByIDs(ctx, targetIDs)
		if err != nil {
			return nil, 0, err
		}
		for _, acc := range accounts {
			accountMap[acc.ID] = acc
		}
	}

	response := make([]FollowingResponse, 0, len(follows))
	for _, f := range follows {
		acc, ok := accountMap[f.TargetID]
		if !ok {
			continue
		}
		response = append(response, FollowingResponse{
			ID:        acc.ID,
			Username:  acc.Username,
			AvatarURL: acc.AvatarURL,
		})
	}

	return response, total, nil
}

func (ss *SocialService) GetProfile(ctx context.Context, accountID, requestAccountID uint) (*GetProfileResponse, error) {
	acc, err := ss.accountRepository.FindByID(ctx, accountID)
	if err != nil {
		return nil, err
	}

	followerCount, _ := ss.socialRepository.CountFollowers(ctx, accountID)
	followingCount, _ := ss.socialRepository.CountFollowing(ctx, accountID)

	isFollowed := false
	if requestAccountID > 0 && requestAccountID != accountID {
		isFollowed, _ = ss.socialRepository.IsFollowing(ctx, requestAccountID, accountID)
	}

	// 作品数按访问者视角统计：本人看自己的主页时连非公开视频也算上，访客只看到公开的。
	// 获赞数来自视频上的点赞记录，和视频列表页上的数字是同一个口径。
	var videoCount, likeCount int64
	if ss.profileStats != nil {
		videoCount, _ = ss.profileStats.CountByAuthor(ctx, accountID, requestAccountID != accountID)
		likeCount, _ = ss.profileStats.CountLikesReceived(ctx, accountID)
	}

	return &GetProfileResponse{
		AccountID:      accountID,
		Username:       acc.Username,
		AvatarURL:      acc.AvatarURL,
		Bio:            acc.Bio,
		VideoCount:     videoCount,
		LikeCount:      likeCount,
		FollowerCount:  followerCount,
		FollowingCount: followingCount,
		IsFollowed:     isFollowed,
	}, nil
}

func (ss *SocialService) SearchFriends(ctx context.Context, accountID uint, keyword string, limit int) ([]*account.Account, error) {
	followingIDs, err := ss.socialRepository.GetFollowingIDs(ctx, accountID)
	if err != nil {
		return nil, err
	}

	if len(followingIDs) == 0 {
		return []*account.Account{}, nil
	}

	return ss.accountRepository.SearchByIDs(ctx, followingIDs, keyword, limit)
}
