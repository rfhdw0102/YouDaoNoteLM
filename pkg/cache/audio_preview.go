package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// AudioPreview 音频预览缓存结构
type AudioPreview struct {
	PreviewID       string `json:"preview_id"`       // 预览ID(UUID)
	UserID          uint   `json:"user_id"`          // 所属用户
	NotebookID      uint   `json:"notebook_id"`      // 所属笔记本
	FileName        string `json:"file_name"`        // 文件名
	FilePath        string `json:"file_path"`        // 对象存储路径
	FileSize        int64  `json:"file_size"`        // 文件大小(字节)
	TranscribedText string `json:"transcribed_text"` // ASR转写文本（转写完成后填充）
	Status          string `json:"status"`           // 状态: pending/processing/ready/failed
	ErrorMsg        string `json:"error_msg"`        // 失败原因
	ExpiresAt       int64  `json:"expires_at"`       // 过期时间戳
}

// AudioPreviewCache 音频预览缓存操作
type AudioPreviewCache struct {
	cache *Cache
}

// NewAudioPreviewCache 创建音频预览缓存
func NewAudioPreviewCache(cache *Cache) *AudioPreviewCache {
	return &AudioPreviewCache{cache: cache}
}

// key 前缀
const audioPreviewPrefix = "audio:preview:"

// 音频确认租约锁 TTL
const audioConfirmLockTTL = 5 * time.Minute

// AcquireConfirmLock 原子抢占音频确认租约锁：key audio:preview:<previewID>:confirm_lock，
// SET NX + 随机 token + TTL 5 分钟。抢到返回 (token, true, nil)；已被占用返回 ("", false, nil)；
// Redis 出错返回 ("", false, err)。
func (c *AudioPreviewCache) AcquireConfirmLock(ctx context.Context, previewID string) (string, bool, error) {
	key := fmt.Sprintf("%s%s:confirm_lock", audioPreviewPrefix, previewID)
	token := uuid.New().String()
	ok, err := c.cache.client.SetNX(ctx, key, token, audioConfirmLockTTL).Result()
	if err != nil {
		return "", false, err
	}
	return token, ok, nil
}

// releaseConfirmLockScript 仅当锁值等于 token 时删除（同 chat_cache.go 的 releaseLockScript 模式）
var releaseConfirmLockScript = redis.NewScript(`
	if redis.call("get", KEYS[1]) == ARGV[1] then
		return redis.call("del", KEYS[1])
	end
	return 0
`)

// ReleaseConfirmLock 仅当锁值等于 token 时删除（Lua 脚本，同 chat_cache.go 的 releaseLockScript 模式）；
// token 不匹配（锁已被他人持有或已过期）不视为错误，返回 nil；Redis 出错返回 err。
func (c *AudioPreviewCache) ReleaseConfirmLock(ctx context.Context, previewID string, token string) error {
	key := fmt.Sprintf("%s%s:confirm_lock", audioPreviewPrefix, previewID)
	return releaseConfirmLockScript.Run(ctx, c.cache.client, []string{key}, token).Err()
}

// Save 保存音频预览（按过期时间设置TTL）
func (c *AudioPreviewCache) Save(ctx context.Context, preview *AudioPreview) error {
	key := fmt.Sprintf("%s%s", audioPreviewPrefix, preview.PreviewID)
	expireAt := time.Unix(preview.ExpiresAt, 0)
	return c.cache.SetWithExpire(ctx, key, preview, expireAt)
}

// Get 获取音频预览
func (c *AudioPreviewCache) Get(ctx context.Context, previewID string) (*AudioPreview, error) {
	key := fmt.Sprintf("%s%s", audioPreviewPrefix, previewID)
	var preview AudioPreview
	err := c.cache.Get(ctx, key, &preview)
	if err != nil {
		return nil, err
	}
	return &preview, nil
}

// UpdateStatus 更新预览状态
func (c *AudioPreviewCache) UpdateStatus(ctx context.Context, previewID string, status string) error {
	preview, err := c.Get(ctx, previewID)
	if err != nil {
		return err
	}
	preview.Status = status
	return c.Save(ctx, preview)
}

// Delete 删除音频预览
func (c *AudioPreviewCache) Delete(ctx context.Context, previewID string) error {
	key := fmt.Sprintf("%s%s", audioPreviewPrefix, previewID)
	return c.cache.Delete(ctx, key)
}

// Exists 检查预览是否存在
func (c *AudioPreviewCache) Exists(ctx context.Context, previewID string) (bool, error) {
	key := fmt.Sprintf("%s%s", audioPreviewPrefix, previewID)
	return c.cache.Exists(ctx, key)
}
