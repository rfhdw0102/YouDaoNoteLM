package errors_test

import (
	"strings"
	"testing"

	bizerrors "YoudaoNoteLm/pkg/errors"
)

func TestAC_ERR_02_SanitizeUserMessagePreservesWhitelist(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name string
		msg  string
		want string
	}{
		{name: "empty", msg: "", want: ""},
		{name: "whitespace", msg: " \t\n ", want: ""},
		{name: "api key required", msg: "API Key 不能为空", want: "API Key 不能为空"},
		{name: "notebook missing", msg: "笔记本不存在", want: "笔记本不存在"},
		{name: "youdao rebind", msg: "笔记同步凭证已失效，请重新绑定有道云笔记", want: "笔记同步凭证已失效，请重新绑定有道云笔记"},
		{name: "dimension mismatch", msg: "向量维度不匹配: 配置 1024 维, 模型返回 1536 维", want: "向量维度不匹配: 配置 1024 维, 模型返回 1536 维"},
		{name: "healthy rate limited", msg: "配置正确（当前被限流，但连通性正常）", want: "配置正确（当前被限流，但连通性正常）"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bizerrors.SanitizeUserMessage(tc.msg); got != tc.want {
				t.Fatalf("SanitizeUserMessage(%q) = %q, want unchanged %q", tc.msg, got, tc.want)
			}
		})
	}
}

func TestAC_ERR_02_SanitizeUserMessageMapsKnownDangerousCategories(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name string
		msg  string
		want string
	}{
		{name: "quota", msg: "Access denied, account is in good standing. https://help.aliyun.com/error#overdue-payment", want: "模型服务账号欠费或额度不足，请充值或更换 API Key 后重试"},
		{name: "auth", msg: "status code: 401 invalid_api_key: Incorrect API key", want: "模型或外部服务认证失败，请前往「设置」检查 API Key 与权限"},
		{name: "rate limit", msg: "status code: 429 rate_limit_exceeded: too many requests", want: "服务请求过于频繁，请稍后重试"},
		{name: "timeout", msg: "dial tcp: i/o timeout while calling upstream", want: "服务响应超时，请稍后重试"},
		{name: "conflict", msg: "Error 1062: Duplicate entry 'x' for key 'uk_x'", want: "数据已存在，请勿重复提交"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bizerrors.SanitizeUserMessage(tc.msg)
			if got != tc.want {
				t.Fatalf("SanitizeUserMessage(%q) = %q, want %q", tc.msg, got, tc.want)
			}
			for _, forbidden := range []string{"https://", "Access denied", "overdue-payment", "invalid_api_key", "rate_limit_exceeded", "Error 1062", "Duplicate entry", "i/o timeout"} {
				if strings.Contains(got, forbidden) {
					t.Fatalf("sanitized message %q contains %q", got, forbidden)
				}
			}
		})
	}
}

func TestAC_ERR_02_SanitizeUserMessageDangerousPatternsUseSafeFallback(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name string
		msg  string
	}{
		{name: "url", msg: "请求失败 https://example.internal/private"},
		{name: "ip port", msg: "dial tcp 10.1.2.3:6379: connection refused"},
		{name: "sql", msg: "sql: SELECT * FROM users"},
		{name: "stack", msg: "goroutine 1 [running]:\nmain.main()\n\t/srv/app/main.go:42"},
		{name: "panic", msg: "panic: runtime error: invalid memory address"},
		{name: "status code", msg: "status code: 400 Bad Request"},
		{name: "invalid character", msg: "invalid character 'x' looking for beginning of value"},
		{name: "cannot unmarshal", msg: "cannot unmarshal string into Go struct field"},
		{name: "dns", msg: "no such host: upstream.internal"},
		{name: "tls", msg: "x509: certificate signed by unknown authority"},
		{name: "secret", msg: "request failed with sk-1234567890abcdef"},
		{name: "bearer", msg: "Authorization: Bearer abcdef123456"},
		{name: "english", msg: "unexpected upstream error while processing request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bizerrors.SanitizeUserMessage(tc.msg)
			if got != "服务暂时不可用，请稍后重试" {
				t.Fatalf("SanitizeUserMessage(%q) = %q, want safe fallback", tc.msg, got)
			}
			if got == tc.msg {
				t.Fatalf("dangerous message was returned unchanged: %q", got)
			}
		})
	}
}
