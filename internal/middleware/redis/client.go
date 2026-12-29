package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"feedsystem_video_go/internal/config"

	goredis "github.com/redis/go-redis/v9"
)

type Client struct {
	client *goredis.Client
	prefix string
}

// unlockScript 通过 compare-and-del 保证只有持有锁的请求才能释放锁
var unlockScript = goredis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("del", KEYS[1])
else
	return 0
end
`)

// lockRetryInterval 获取分布式锁失败时的重试间隔
const lockRetryInterval = 20 * time.Millisecond

// NewClient 创建 Redis 客户端实例
func NewClient(cfg config.RedisConfig) *Client {
	client := goredis.NewClient(&goredis.Options{
		Addr:     fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Password: cfg.Password,
		DB:       cfg.DB,
	})
	return &Client{client: client, prefix: "feedsystem:"}
}

// Key 生成带前缀的 Redis key
func (c *Client) Key(format string, args ...interface{}) string {
	return c.prefix + fmt.Sprintf(format, args...)
}

// Set 设置字符串类型的键值对
func (c *Client) Set(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}

// SetBytes 设置字节数组类型的键值对
func (c *Client) SetBytes(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}

// Get 获取字符串类型的键值对
func (c *Client) Get(ctx context.Context, key string) (string, error) {
	return c.client.Get(ctx, key).Result()
}

// GetBytes 获取字节数组类型的键值对
func (c *Client) GetBytes(ctx context.Context, key string) ([]byte, error) {
	return c.client.Get(ctx, key).Bytes()
}

// Del 删除键值对
func (c *Client) Del(ctx context.Context, keys ...string) error {
	return c.client.Del(ctx, keys...).Err()
}

// Incr 增加键值对的数值
func (c *Client) Incr(ctx context.Context, key string) error {
	return c.client.Incr(ctx, key).Err()
}

// Decr 减少键值对的数值
func (c *Client) Decr(ctx context.Context, key string) error {
	return c.client.Decr(ctx, key).Err()
}

// ZAdd 添加有序集合元素
func (c *Client) ZAdd(ctx context.Context, key string, members ...interface{}) error {
	zs := make([]goredis.Z, 0, len(members))
	for _, m := range members {
		if z, ok := m.(goredis.Z); ok {
			zs = append(zs, z)
		}
	}
	return c.client.ZAdd(ctx, key, zs...).Err()
}

func (c *Client) ZIncrBy(ctx context.Context, key string, member string, increment float64) error {
	return c.client.ZIncrBy(ctx, key, increment, member).Err()
}

// ZAddMax 仅在成员不存在或新分数更高时更新成员分数（用于最高分榜）
func (c *Client) ZAddMax(ctx context.Context, key string, member string, score float64) error {
	return c.client.ZAddArgs(ctx, key, goredis.ZAddArgs{
		GT:      true,
		Members: []goredis.Z{{Score: score, Member: member}},
	}).Err()
}

// ZRange 获取有序集合元素（按分数升序）
func (c *Client) ZRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return c.client.ZRange(ctx, key, start, stop).Result()
}

// ZRevRange 获取有序集合元素（按分数降序）
func (c *Client) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return c.client.ZRangeArgs(ctx, goredis.ZRangeArgs{Key: key, Start: start, Stop: stop, Rev: true}).Result()
}

// ZRevRangeWithScores 获取有序集合元素及其分数（按分数降序）
func (c *Client) ZRevRangeWithScores(ctx context.Context, key string, start, stop int64) ([]goredis.Z, error) {
	return c.client.ZRevRangeWithScores(ctx, key, start, stop).Result()
}

// ZRevRank 获取成员在有序集合中的降序排名（从0开始），不存在返回 -1
func (c *Client) ZRevRank(ctx context.Context, key string, member string) (int64, error) {
	res, err := c.client.ZRevRank(ctx, key, member).Result()
	if err == goredis.Nil {
		return -1, nil
	}
	return res, err
}

// ZRem 删除有序集合元素
func (c *Client) ZRem(ctx context.Context, key string, members ...interface{}) error {
	return c.client.ZRem(ctx, key, members...).Err()
}

// SAdd 添加集合元素，返回实际新增元素个数
func (c *Client) SAdd(ctx context.Context, key string, members ...interface{}) (int64, error) {
	return c.client.SAdd(ctx, key, members...).Result()
}

// SRem 删除集合元素
func (c *Client) SRem(ctx context.Context, key string, members ...interface{}) error {
	return c.client.SRem(ctx, key, members...).Err()
}

// SIsMember 判断元素是否属于集合
func (c *Client) SIsMember(ctx context.Context, key string, member interface{}) (bool, error) {
	return c.client.SIsMember(ctx, key, member).Result()
}

// Exists 检查键是否存在
func (c *Client) Exists(ctx context.Context, key string) (bool, error) {
	result, err := c.client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	return result > 0, nil
}

// Expire 设置键的过期时间
func (c *Client) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return c.client.Expire(ctx, key, ttl).Err()
}

// TryLock 通过 SetNX 尝试获取分布式锁，成功设置返回 true
func (c *Client) TryLock(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	err := c.client.SetArgs(ctx, key, value, goredis.SetArgs{Mode: "NX", TTL: ttl}).Err()
	if errors.Is(err, goredis.Nil) {
		return false, nil // 键已存在，没有抢到锁
	}
	return err == nil, err
}

// Lock 尝试获取分布式锁，失败时按固定间隔重试 retries 次
func (c *Client) Lock(ctx context.Context, key, value string, ttl time.Duration, retries int) (bool, error) {
	timer := time.NewTimer(0)
	defer timer.Stop()

	for i := 0; i <= retries; i++ {
		ok, err := c.TryLock(ctx, key, value, ttl)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
		if i < retries {
			timer.Reset(lockRetryInterval)
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return false, nil
}

// Unlock 通过 Lua 脚本安全释放锁，仅当 value 匹配时删除，避免误删他人持有的锁
func (c *Client) Unlock(ctx context.Context, key, value string) error {
	_, err := unlockScript.Run(ctx, c.client, []string{key}, value).Result()
	return err
}

// Ping 发送 Ping 请求
func (c *Client) Ping(ctx context.Context) error {
	return c.client.Ping(ctx).Err()
}

// Close 关闭 Redis 连接
func (c *Client) Close() error {
	return c.client.Close()
}
