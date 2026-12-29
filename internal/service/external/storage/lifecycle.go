package storage

import (
	"context"
	"errors"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/lifecycle"
)

// 临时对象生命周期规则常量。
const (
	TmpLifecycleRuleID     = "expire-tmp-asr"
	TmpLifecyclePrefix     = "tmp/"
	TmpLifecycleExpireDays = 1
)

// LifecycleClient 桶生命周期配置客户端（*minio.Client 原生满足该接口）。
type LifecycleClient interface {
	GetBucketLifecycle(ctx context.Context, bucket string) (*lifecycle.Configuration, error)
	SetBucketLifecycle(ctx context.Context, bucket string, config *lifecycle.Configuration) error
}

func isNoSuchLifecycle(err error) bool {
	var resp minio.ErrorResponse
	if errors.As(err, &resp) && resp.Code == "NoSuchLifecycleConfiguration" {
		return true
	}
	var respPtr *minio.ErrorResponse
	if errors.As(err, &respPtr) && respPtr != nil && respPtr.Code == "NoSuchLifecycleConfiguration" {
		return true
	}
	return false
}

// EnsureTmpLifecycle 确保桶上存在 tmp/ 前缀 1 天过期的生命周期规则：
//   - 无配置（含 NoSuchLifecycleConfiguration）时新建；
//   - 已存在一致的同 ID 规则时幂等返回（不改写）；
//   - 存在其它规则时合并保留后写入。
func EnsureTmpLifecycle(ctx context.Context, client LifecycleClient, bucket string) error {
	cfg, err := client.GetBucketLifecycle(ctx, bucket)
	if err != nil {
		if !isNoSuchLifecycle(err) {
			return err
		}
		cfg = nil
	}

	target := lifecycle.Rule{
		ID:         TmpLifecycleRuleID,
		Status:     "Enabled",
		RuleFilter: lifecycle.Filter{Prefix: TmpLifecyclePrefix},
		Expiration: lifecycle.Expiration{Days: lifecycle.ExpirationDays(TmpLifecycleExpireDays)},
	}

	if cfg != nil {
		for _, rule := range cfg.Rules {
			if rule.ID == TmpLifecycleRuleID &&
				rule.RuleFilter.Prefix == TmpLifecyclePrefix &&
				rule.Status == "Enabled" &&
				rule.Expiration.Days == lifecycle.ExpirationDays(TmpLifecycleExpireDays) {
				return nil
			}
		}
	}

	merged := make([]lifecycle.Rule, 0, 1)
	if cfg != nil {
		for _, rule := range cfg.Rules {
			if rule.ID == TmpLifecycleRuleID {
				continue
			}
			merged = append(merged, rule)
		}
	}
	merged = append(merged, target)

	return client.SetBucketLifecycle(ctx, bucket, &lifecycle.Configuration{Rules: merged})
}
