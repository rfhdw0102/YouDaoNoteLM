package storage

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/lifecycle"
)

// AC-OSS-01 桶生命周期 EnsureTmpLifecycle 验收测试（伪 lifecycle 客户端，不连真实 MinIO）

// *minio.Client 原生满足 LifecycleClient，无需适配器。
var _ LifecycleClient = (*minio.Client)(nil)

type oss01FakeLifecycleClient struct {
	getConfig  *lifecycle.Configuration
	getErr     error
	getCalls   int
	getBucket  string
	setConfigs []*lifecycle.Configuration
	setBuckets []string
	setErr     error
}

func (f *oss01FakeLifecycleClient) GetBucketLifecycle(_ context.Context, bucket string) (*lifecycle.Configuration, error) {
	f.getCalls++
	f.getBucket = bucket
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.getConfig, nil
}

func (f *oss01FakeLifecycleClient) SetBucketLifecycle(_ context.Context, bucket string, config *lifecycle.Configuration) error {
	f.setBuckets = append(f.setBuckets, bucket)
	f.setConfigs = append(f.setConfigs, config)
	return f.setErr
}

func oss01Rule(id, prefix string, days int, status string) lifecycle.Rule {
	return lifecycle.Rule{
		ID:         id,
		Status:     status,
		RuleFilter: lifecycle.Filter{Prefix: prefix},
		Expiration: lifecycle.Expiration{Days: lifecycle.ExpirationDays(days)},
	}
}

func oss01RulesByID(cfg *lifecycle.Configuration, id string) []lifecycle.Rule {
	var out []lifecycle.Rule
	if cfg == nil {
		return out
	}
	for _, rule := range cfg.Rules {
		if rule.ID == id {
			out = append(out, rule)
		}
	}
	return out
}

func oss01AssertTargetRule(t *testing.T, cfg *lifecycle.Configuration) {
	t.Helper()
	if cfg == nil {
		t.Fatal("写入的生命周期配置不应为 nil")
	}
	target := oss01RulesByID(cfg, TmpLifecycleRuleID)
	if len(target) != 1 {
		t.Fatalf("应恰有 1 条 ID=%q 的规则，实际 %d 条: %+v", TmpLifecycleRuleID, len(target), cfg.Rules)
	}
	rule := target[0]
	if rule.RuleFilter.Prefix != TmpLifecyclePrefix {
		t.Fatalf("规则前缀应为 %q，实际=%q", TmpLifecyclePrefix, rule.RuleFilter.Prefix)
	}
	if rule.RuleFilter.Prefix != "tmp/" {
		t.Fatalf("规则前缀应为 tmp/，实际=%q", rule.RuleFilter.Prefix)
	}
	if int(rule.Expiration.Days) != int(TmpLifecycleExpireDays) {
		t.Fatalf("规则过期天数应为 %d，实际=%d", int(TmpLifecycleExpireDays), int(rule.Expiration.Days))
	}
	if int(rule.Expiration.Days) != 1 {
		t.Fatalf("规则过期天数应为 1，实际=%d", int(rule.Expiration.Days))
	}
	if rule.Status != "Enabled" {
		t.Fatalf("规则状态应为 Enabled，实际=%q", rule.Status)
	}
	if rule.Prefix != "" {
		t.Fatalf("不应使用已废弃的顶层 Rule.Prefix 字段，实际=%q", rule.Prefix)
	}
}

func TestOss01_TmpLifecycleConstants(t *testing.T) {
	// # AC-OSS-01
	if TmpLifecycleRuleID != "expire-tmp-asr" {
		t.Fatalf("TmpLifecycleRuleID 应为 expire-tmp-asr，实际=%q", TmpLifecycleRuleID)
	}
	if TmpLifecyclePrefix != "tmp/" {
		t.Fatalf("TmpLifecyclePrefix 应为 tmp/，实际=%q", TmpLifecyclePrefix)
	}
	if int(TmpLifecycleExpireDays) != 1 {
		t.Fatalf("TmpLifecycleExpireDays 应为 1，实际=%d", int(TmpLifecycleExpireDays))
	}
}

func TestOss01_EnsureTmpLifecycleCreatesWhenNoSuchConfiguration(t *testing.T) {
	// # AC-OSS-01
	client := &oss01FakeLifecycleClient{
		getErr: minio.ErrorResponse{Code: "NoSuchLifecycleConfiguration"},
	}
	if err := EnsureTmpLifecycle(context.Background(), client, "test-bucket"); err != nil {
		t.Fatalf("无生命周期配置时应新建成功，实际 err=%v", err)
	}
	if client.getCalls != 1 {
		t.Fatalf("应调用 GetBucketLifecycle 1 次，实际 %d 次", client.getCalls)
	}
	if len(client.setConfigs) != 1 {
		t.Fatalf("应调用 SetBucketLifecycle 1 次，实际 %d 次", len(client.setConfigs))
	}
	if len(client.setConfigs[0].Rules) != 1 {
		t.Fatalf("新建配置应恰有 1 条规则，实际=%+v", client.setConfigs[0].Rules)
	}
	oss01AssertTargetRule(t, client.setConfigs[0])
	if client.getBucket != "test-bucket" || client.setBuckets[0] != "test-bucket" {
		t.Fatalf("bucket 参数应透传 test-bucket，实际 get=%q set=%q", client.getBucket, client.setBuckets[0])
	}
}

func TestOss01_EnsureTmpLifecycleTreatsNilConfigAsEmpty(t *testing.T) {
	// # AC-OSS-01
	client := &oss01FakeLifecycleClient{} // Get 返回 (nil, nil)
	if err := EnsureTmpLifecycle(context.Background(), client, "test-bucket"); err != nil {
		t.Fatalf("Get 返回 (nil, nil) 时按空配置新建，实际 err=%v", err)
	}
	if len(client.setConfigs) != 1 {
		t.Fatalf("Get 返回 (nil, nil) 应调用 SetBucketLifecycle 1 次，实际 %d 次", len(client.setConfigs))
	}
	if len(client.setConfigs[0].Rules) != 1 {
		t.Fatalf("新建配置应恰有 1 条规则，实际=%+v", client.setConfigs[0].Rules)
	}
	oss01AssertTargetRule(t, client.setConfigs[0])
}

func TestOss01_EnsureTmpLifecycleIsIdempotentWhenRuleExists(t *testing.T) {
	// # AC-OSS-01
	existing := &lifecycle.Configuration{Rules: []lifecycle.Rule{
		oss01Rule(TmpLifecycleRuleID, TmpLifecyclePrefix, 1, "Enabled"),
		oss01Rule("keep-other", "logs/", 7, "Enabled"),
	}}
	client := &oss01FakeLifecycleClient{getConfig: existing}
	if err := EnsureTmpLifecycle(context.Background(), client, "test-bucket"); err != nil {
		t.Fatalf("规则已一致时应幂等返回 nil，实际 err=%v", err)
	}
	if client.getCalls != 1 {
		t.Fatalf("幂等路径应调用 GetBucketLifecycle 1 次，实际 %d 次", client.getCalls)
	}
	if len(client.setConfigs) != 0 {
		t.Fatalf("规则已一致时不应调用 SetBucketLifecycle，实际调用 %d 次", len(client.setConfigs))
	}
}

func TestOss01_EnsureTmpLifecycleMergesOtherRules(t *testing.T) {
	// # AC-OSS-01
	existing := &lifecycle.Configuration{Rules: []lifecycle.Rule{
		oss01Rule("keep-other", "logs/", 7, "Enabled"),
	}}
	client := &oss01FakeLifecycleClient{getConfig: existing}
	if err := EnsureTmpLifecycle(context.Background(), client, "test-bucket"); err != nil {
		t.Fatalf("合并写入应成功，实际 err=%v", err)
	}
	if len(client.setConfigs) != 1 {
		t.Fatalf("应调用 SetBucketLifecycle 1 次，实际 %d 次", len(client.setConfigs))
	}
	merged := client.setConfigs[0]
	if len(merged.Rules) != 2 {
		t.Fatalf("合并后应保留 keep-other 并追加目标规则，实际规则=%+v", merged.Rules)
	}
	kept := oss01RulesByID(merged, "keep-other")
	if len(kept) != 1 {
		t.Fatalf("应保留 keep-other 规则，实际=%+v", merged.Rules)
	}
	if kept[0].RuleFilter.Prefix != "logs/" || int(kept[0].Expiration.Days) != 7 || kept[0].Status != "Enabled" {
		t.Fatalf("keep-other 规则内容应保持不变，实际=%+v", kept[0])
	}
	if merged.Rules[len(merged.Rules)-1].ID != TmpLifecycleRuleID {
		t.Fatalf("目标规则应追加到末尾，实际顺序=%+v", merged.Rules)
	}
	oss01AssertTargetRule(t, merged)
}

func TestOss01_EnsureTmpLifecycleReplacesMismatchedSameIDRule(t *testing.T) {
	// # AC-OSS-01
	cases := []struct {
		name string
		rule lifecycle.Rule
	}{
		{name: "days_mismatch", rule: oss01Rule(TmpLifecycleRuleID, TmpLifecyclePrefix, 3, "Enabled")},
		{name: "prefix_mismatch", rule: oss01Rule(TmpLifecycleRuleID, "other/", 1, "Enabled")},
		{name: "status_disabled", rule: oss01Rule(TmpLifecycleRuleID, TmpLifecyclePrefix, 1, "Disabled")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			other := oss01Rule("keep-other", "logs/", 7, "Enabled")
			client := &oss01FakeLifecycleClient{
				getConfig: &lifecycle.Configuration{Rules: []lifecycle.Rule{tc.rule, other}},
			}
			if err := EnsureTmpLifecycle(context.Background(), client, "test-bucket"); err != nil {
				t.Fatalf("同 ID 参数不一致时应修正写入，实际 err=%v", err)
			}
			if len(client.setConfigs) != 1 {
				t.Fatalf("应调用 SetBucketLifecycle 1 次，实际 %d 次", len(client.setConfigs))
			}
			merged := client.setConfigs[0]
			if len(merged.Rules) != 2 {
				t.Fatalf("修正后应仍为 2 条规则（其它规则保留 + 目标规则恰一条），实际=%+v", merged.Rules)
			}
			oss01AssertTargetRule(t, merged)
			if kept := oss01RulesByID(merged, "keep-other"); len(kept) != 1 || kept[0].RuleFilter.Prefix != "logs/" || int(kept[0].Expiration.Days) != 7 {
				t.Fatalf("keep-other 规则应保持不变，实际=%+v", merged.Rules)
			}
		})
	}
}

func TestOss01_EnsureTmpLifecycleReturnsGetErrorWithoutSet(t *testing.T) {
	// # AC-OSS-01
	getErr := errors.New("minio unreachable")
	client := &oss01FakeLifecycleClient{getErr: getErr}
	err := EnsureTmpLifecycle(context.Background(), client, "test-bucket")
	if err == nil {
		t.Fatal("GetBucketLifecycle 返回其它错误时应返回非 nil 错误")
	}
	if !errors.Is(err, getErr) {
		t.Fatalf("应原样返回 GetBucketLifecycle 错误，实际=%v", err)
	}
	if len(client.setConfigs) != 0 {
		t.Fatalf("Get 失败时不应调用 SetBucketLifecycle，实际调用 %d 次", len(client.setConfigs))
	}
}

func TestOss01_EnsureTmpLifecycleReturnsSetError(t *testing.T) {
	// # AC-OSS-01
	setErr := errors.New("access denied")
	client := &oss01FakeLifecycleClient{setErr: setErr}
	err := EnsureTmpLifecycle(context.Background(), client, "test-bucket")
	if !errors.Is(err, setErr) {
		t.Fatalf("SetBucketLifecycle 失败应返回该错误，实际=%v", err)
	}
	if len(client.setConfigs) != 1 {
		t.Fatalf("应尝试调用 SetBucketLifecycle 1 次，实际 %d 次", len(client.setConfigs))
	}
}

func TestOss01_MinIOStorageUsesNewKeyAndLifecycleStaticCheck(t *testing.T) {
	// # AC-OSS-01
	data, err := os.ReadFile("minio_storage.go")
	if err != nil {
		t.Fatalf("读取 minio_storage.go 失败: %v", err)
	}
	src := string(data)
	if !strings.Contains(src, "GenerateUploadObjectKey") {
		t.Fatal("MinioStorage.Upload 应使用 GenerateUploadObjectKey 生成上传对象键")
	}
	if strings.Contains(src, "uploads/%d%s") {
		t.Fatal("MinioStorage.Upload 不应再使用旧的 uploads/<时间戳><扩展名> 拼接")
	}
	if !strings.Contains(src, "EnsureTmpLifecycle") {
		t.Fatal("NewMinIOStorage 应在 bucket 就绪后调用 EnsureTmpLifecycle")
	}
}
