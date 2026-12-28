package errors_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"YoudaoNoteLm/internal/service/external"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

type acErrNetTimeout struct{}

func (acErrNetTimeout) Error() string   { return "i/o timeout" }
func (acErrNetTimeout) Timeout() bool   { return true }
func (acErrNetTimeout) Temporary() bool { return true }

var _ net.Error = acErrNetTimeout{}

func TestAC_ERR_02_ClassifyNilAndDefaultMappings(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name    string
		err     error
		kind    bizerrors.ErrKind
		code    int
		message string
	}{
		{name: "nil", err: nil, kind: bizerrors.KindUnknown, code: 50001, message: "服务暂时不可用，请稍后重试"},
		{name: "auth", err: errors.New("invalid api key"), kind: bizerrors.KindAuth, code: 40040, message: "模型或外部服务认证失败，请前往「设置」检查 API Key 与权限"},
		{name: "quota", err: errors.New("overdue-payment"), kind: bizerrors.KindQuota, code: 40041, message: "模型服务账号欠费或额度不足，请充值或更换 API Key 后重试"},
		{name: "rate limit", err: errors.New("Throttling"), kind: bizerrors.KindRateLimit, code: 40042, message: "服务请求过于频繁，请稍后重试"},
		{name: "model not found", err: errors.New("model_not_found"), kind: bizerrors.KindModelNotFound, code: 40021, message: "配置的模型不存在或未开通，请前往「设置」检查模型名称"},
		{name: "context length", err: errors.New("context_length_exceeded"), kind: bizerrors.KindContextLength, code: 40043, message: "内容过长，超出模型上下文限制，请缩短内容后重试"},
		{name: "deadline", err: context.DeadlineExceeded, kind: bizerrors.KindTimeout, code: 503, message: "服务响应超时，请稍后重试"},
		{name: "net timeout", err: acErrNetTimeout{}, kind: bizerrors.KindTimeout, code: 503, message: "服务响应超时，请稍后重试"},
		{name: "unavailable", err: errors.New("connection refused"), kind: bizerrors.KindUnavailable, code: 503, message: "服务暂时不可用，请稍后重试"},
		{name: "dimension", err: errors.New("vector dimension mismatch: expected 1024 got 1536"), kind: bizerrors.KindDimension, code: 40044, message: "向量维度与索引不匹配，请检查 Embedding 维度配置"},
		{name: "conflict", err: &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}, kind: bizerrors.KindConflict, code: 409, message: "数据已存在，请勿重复提交"},
		{name: "not found", err: gorm.ErrRecordNotFound, kind: bizerrors.KindNotFound, code: 404, message: "资源不存在或已被删除"},
		{name: "unknown", err: errors.New("something odd happened"), kind: bizerrors.KindUnknown, code: 50001, message: "服务暂时不可用，请稍后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bizerrors.Classify(tc.err)
			if got.Kind != tc.kind || got.Code != tc.code || got.Message != tc.message {
				t.Fatalf("Classify(%v) = %#v, want kind=%s code=%d message=%q", tc.err, got, tc.kind, tc.code, tc.message)
			}
		})
	}
}

func TestAC_ERR_02_ClassifyUpstreamStatusAndWrappedStatusInfo(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name     string
		status   int
		upstream string
		body     string
		kind     bizerrors.ErrKind
		code     int
	}{
		{name: "401", status: 401, upstream: "invalid_api_key", body: "Incorrect API key", kind: bizerrors.KindAuth, code: 40040},
		{name: "403", status: 403, upstream: "forbidden", body: "Forbidden", kind: bizerrors.KindAuth, code: 40040},
		{name: "429", status: 429, upstream: "rate_limit_exceeded", body: "too many requests", kind: bizerrors.KindRateLimit, code: 40042},
		{name: "404 model", status: 404, upstream: "model_not_found", body: "model not found", kind: bizerrors.KindModelNotFound, code: 40021},
		{name: "500", status: 500, upstream: "internal", body: "internal error", kind: bizerrors.KindUnavailable, code: 503},
		{name: "502", status: 502, upstream: "bad_gateway", body: "bad gateway", kind: bizerrors.KindUnavailable, code: 503},
		{name: "503", status: 503, upstream: "unavailable", body: "unavailable", kind: bizerrors.KindUnavailable, code: 503},
		{name: "504", status: 504, upstream: "timeout", body: "gateway timeout", kind: bizerrors.KindUnavailable, code: 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &external.UpstreamError{Service: "embedding", StatusCode: tc.status, UpstreamCode: tc.upstream, BodySnippet: tc.body}
			status, code := upstream.StatusInfo()
			if status != tc.status || code != tc.upstream {
				t.Fatalf("StatusInfo() = %d/%q, want %d/%q", status, code, tc.status, tc.upstream)
			}
			for _, err := range []error{upstream, fmt.Errorf("outer: %w", upstream)} {
				got := bizerrors.Classify(err)
				if got.Kind != tc.kind || got.Code != tc.code {
					t.Fatalf("Classify(%v) = %#v, want kind=%s code=%d", err, got, tc.kind, tc.code)
				}
			}
		})
	}
}

func TestAC_ERR_02_ClassifyQuotaPrecedesAuthAndRateLimit(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name   string
		status int
		code   string
		body   string
	}{
		{name: "400 overdue", status: 400, code: "overdue-payment", body: "Access denied"},
		{name: "401 overdue", status: 401, code: "overdue-payment", body: "Access denied, account is in good standing"},
		{name: "403 arrearage", status: 403, code: "Arrearage", body: "余额不足"},
		{name: "429 quota", status: 429, code: "insufficient_quota", body: "You exceeded your current quota"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &external.UpstreamError{Service: "llm", StatusCode: tc.status, UpstreamCode: tc.code, BodySnippet: tc.body}
			got := bizerrors.Classify(fmt.Errorf("wrapped: %w", upstream))
			if got.Kind != bizerrors.KindQuota || got.Code != 40041 {
				t.Fatalf("Classify() = %#v, want quota/40041", got)
			}
			if !strings.Contains(got.Message, "欠费") && !strings.Contains(got.Message, "额度") {
				t.Fatalf("message = %q, want quota guidance", got.Message)
			}
			if strings.Contains(got.Message, "API Key 无效") {
				t.Fatalf("quota was misclassified as invalid API key: %q", got.Message)
			}
		})
	}
}

func TestAC_ERR_02_ClassifyTextStatusFallbackAndAliyunQuota(t *testing.T) {
	// AC-ERR-02
	aliyun := errors.New("写入向量库失败: 写入 Qdrant 失败 (batch 0-2): [batchUpsert] embedding failed, error, status code: 400, status: 400 Bad Request, message: Access denied, please make sure your account is in good standing. For details, see: https://help.aliyun.com/zh/model-studio/error-code#overdue-payment")
	cases := []struct {
		name string
		err  error
		kind bizerrors.ErrKind
		code int
	}{
		{name: "aliyun quota text", err: aliyun, kind: bizerrors.KindQuota, code: 40041},
		{name: "http 401", err: errors.New("request failed: HTTP 401 unauthorized"), kind: bizerrors.KindAuth, code: 40040},
		{name: "status 429", err: errors.New("request failed: status: 429"), kind: bizerrors.KindRateLimit, code: 40042},
		{name: "status code 404", err: errors.New("request failed: status code: 404 model_not_found"), kind: bizerrors.KindModelNotFound, code: 40021},
		{name: "http 503", err: errors.New("request failed: HTTP 503"), kind: bizerrors.KindUnavailable, code: 503},
		{name: "wrapped timeout text", err: fmt.Errorf("outer: %w", errors.New("i/o timeout")), kind: bizerrors.KindTimeout, code: 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bizerrors.Classify(tc.err)
			if got.Kind != tc.kind || got.Code != tc.code {
				t.Fatalf("Classify() = %#v, want kind=%s code=%d", got, tc.kind, tc.code)
			}
			for _, forbidden := range []string{"https://", "status code:", "Access denied", "[batchUpsert]", "overdue-payment"} {
				if strings.Contains(got.Message, forbidden) {
					t.Fatalf("message %q contains forbidden token %q", got.Message, forbidden)
				}
			}
		})
	}
}

func TestAC_ERR_02_ClassifyMySQLAndTimeoutPriority(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name string
		err  error
		kind bizerrors.ErrKind
		code int
	}{
		{name: "mysql 1062", err: &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}, kind: bizerrors.KindConflict, code: 409},
		{name: "mysql 1205", err: fmt.Errorf("wrapped: %w", &mysql.MySQLError{Number: 1205, Message: "Lock wait timeout"}), kind: bizerrors.KindTimeout, code: 503},
		{name: "mysql 1213", err: &mysql.MySQLError{Number: 1213, Message: "Deadlock"}, kind: bizerrors.KindTimeout, code: 503},
		{name: "context deadline", err: fmt.Errorf("wrapped: %w", context.DeadlineExceeded), kind: bizerrors.KindTimeout, code: 503},
		{name: "net timeout", err: fmt.Errorf("wrapped: %w", acErrNetTimeout{}), kind: bizerrors.KindTimeout, code: 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bizerrors.Classify(tc.err)
			if got.Kind != tc.kind || got.Code != tc.code {
				t.Fatalf("Classify() = %#v, want kind=%s code=%d", got, tc.kind, tc.code)
			}
		})
	}
}

func TestAC_ERR_02_ClassifyBizErrorPreservesCodeAndSanitizesMessage(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name    string
		err     error
		code    int
		message string
	}{
		{name: "safe forbidden", err: bizerrors.New(bizerrors.CodeForbidden, "无权访问该笔记本"), code: 403, message: "无权访问该笔记本"},
		{name: "wrapped safe token", err: fmt.Errorf("outer: %w", bizerrors.New(bizerrors.CodeTokenExpired, "登录已过期，请重新登录")), code: 1006, message: "登录已过期，请重新登录"},
		{name: "dirty quota", err: bizerrors.NewWithErr(bizerrors.CodeForbidden, "Access denied: overdue-payment https://help.aliyun.com/error", errors.New("raw")), code: 403, message: "模型服务账号欠费或额度不足，请充值或更换 API Key 后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bizerrors.Classify(tc.err)
			if got.Code != tc.code || got.Message != tc.message {
				t.Fatalf("Classify() = %#v, want code=%d message=%q", got, tc.code, tc.message)
			}
		})
	}
}

func TestAC_ERR_02_NewCodeConstantsAndMessages(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		code    int
		message string
	}{
		{code: bizerrors.CodeUpstreamAuthFailed, message: "模型或外部服务认证失败，请前往「设置」检查 API Key 与权限"},
		{code: bizerrors.CodeUpstreamQuotaExhausted, message: "模型服务账号欠费或额度不足，请充值或更换 API Key 后重试"},
		{code: bizerrors.CodeUpstreamRateLimited, message: "服务请求过于频繁，请稍后重试"},
		{code: bizerrors.CodeContextLengthExceeded, message: "内容过长，超出模型上下文限制，请缩短内容后重试"},
		{code: bizerrors.CodeVectorDimensionMismatch, message: "向量维度与索引不匹配，请检查 Embedding 维度配置"},
	}
	wantCodes := []int{40040, 40041, 40042, 40043, 40044}
	for i, tc := range cases {
		if tc.code != wantCodes[i] {
			t.Fatalf("code = %d, want %d", tc.code, wantCodes[i])
		}
		if got := bizerrors.GetMessage(tc.code); got != tc.message {
			t.Fatalf("GetMessage(%d) = %q, want %q", tc.code, got, tc.message)
		}
	}
}

func TestAC_ERR_02_UpstreamErrorDiagnosticStringTruncatesBody(t *testing.T) {
	// AC-ERR-02
	upstream := &external.UpstreamError{
		Service:      "embedding",
		StatusCode:   400,
		UpstreamCode: "overdue-payment",
		BodySnippet:  strings.Repeat("x", 600),
	}
	message := upstream.Error()
	if !strings.Contains(message, "embedding") || !strings.Contains(message, "400") {
		t.Fatalf("Error() = %q, want service and status", message)
	}
	if count := strings.Count(message, "x"); count > 500 {
		t.Fatalf("Error() contains %d body bytes, want <= 500", count)
	}
}
