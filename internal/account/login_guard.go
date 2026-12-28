package account

import (
	"context"
	"strconv"
	"strings"
	"time"

	"feedsystem_video_go/internal/pkg/logger"
)

const (
	LoginFailLimit     = 5                // 连续失败达到该次数后暂时拒绝登录
	LoginLockoutWindow = 15 * time.Minute // 失败计数的有效期，也是锁定时长
	maxUsernameLength  = 64               // 超过这个长度的用户名不查库也不计数，直接按登录失败处理
)

// loginFailKey 失败次数按用户名计数，换 IP 也绕不过去。
// 用户名统一小写，避免用大小写变体把同一个账号的次数刷到多个键上。
func (as *AccountService) loginFailKey(username string) string {
	return as.cache.Key("login:fail:%s", strings.ToLower(strings.TrimSpace(username)))
}

// loginBlocked 判断该用户名是否因连续失败被暂时锁定。
// 缓存不可用时返回错误，由调用方放行：限流存储故障不应该导致所有人都登不上。
func (as *AccountService) loginBlocked(ctx context.Context, username string) (bool, error) {
	if as.cache == nil {
		return false, nil
	}
	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	val, err := as.cache.Get(cacheCtx, as.loginFailKey(username))
	if err != nil {
		return false, err
	}
	count, err := strconv.Atoi(val)
	if err != nil {
		return false, err
	}
	return count >= LoginFailLimit, nil
}

// recordLoginFailure 失败次数加一并刷新过期时间
func (as *AccountService) recordLoginFailure(ctx context.Context, username string) {
	if as.cache == nil {
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	key := as.loginFailKey(username)
	if err := as.cache.Incr(cacheCtx, key); err != nil {
		logger.Warn("AccountService", "failed to record login failure: %v", err)
		return
	}
	if err := as.cache.Expire(cacheCtx, key, LoginLockoutWindow); err != nil {
		// 没有过期时间的计数会把账号永久锁住，宁可清掉计数
		_ = as.cache.Del(cacheCtx, key)
	}
}

// clearLoginFailures 登录成功后清零失败计数
func (as *AccountService) clearLoginFailures(ctx context.Context, username string) {
	if as.cache == nil {
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_ = as.cache.Del(cacheCtx, as.loginFailKey(username))
}
