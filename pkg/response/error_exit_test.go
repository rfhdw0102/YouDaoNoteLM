package response_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"

	bizerrors "YoudaoNoteLm/pkg/errors"
	"YoudaoNoteLm/pkg/response"
)

type acErrEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func acErrPerformResponse(t *testing.T, handler func(*gin.Context)) (int, acErrEnvelope, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/", handler)
	recorder := httptest.NewRecorder()
	var panicText string
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				panicText = fmt.Sprint(recovered)
			}
		}()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	}()
	if panicText != "" {
		t.Fatalf("handler panicked: %s", panicText)
	}
	if recorder.Code != http.StatusOK {
		t.Fatalf("HTTP status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope acErrEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, recorder.Body.String())
	}
	return recorder.Code, envelope, recorder.Body.String()
}

func acErrAssertSafeMessage(t *testing.T, message string, forbidden ...string) {
	t.Helper()
	if strings.TrimSpace(message) == "" {
		t.Fatal("message is empty")
	}
	for _, token := range forbidden {
		if strings.Contains(message, token) {
			t.Fatalf("message %q contains forbidden token %q", message, token)
		}
	}
}

func TestAC_ERR_01_BizErrorUnknownHidesRawMessage(t *testing.T) {
	// AC-ERR-01
	cases := []struct {
		name string
		err  error
		code int
	}{
		{name: "plain unknown", err: errors.New("unexpected internal failure"), code: 50001},
		{name: "wrapped network", err: fmt.Errorf("写入缓存失败: %w", errors.New("dial tcp 10.0.0.1:6379: connection refused")), code: 503},
		{name: "mysql duplicate", err: &mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'x' for key 'uk_x'"}, code: 409},
		{name: "sql error", err: errors.New("sql: SELECT * FROM users WHERE password = 'secret'"), code: 50001},
		{name: "url error", err: errors.New("upstream failed at https://example.internal/v1/chat?token=secret"), code: 50001},
		{name: "nil", err: nil, code: 50001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, envelope, _ := acErrPerformResponse(t, func(c *gin.Context) {
				response.BizError(c, tc.err)
			})
			if envelope.Code != tc.code {
				t.Fatalf("code = %d, want %d; message=%q", envelope.Code, tc.code, envelope.Message)
			}
			acErrAssertSafeMessage(t, envelope.Message,
				"10.0.0.1", "6379", "dial tcp", "connection refused",
				"Duplicate entry", "SELECT *", "https://", "token=", "unexpected internal failure",
			)
			if tc.code == 50001 && envelope.Message != "服务暂时不可用，请稍后重试" {
				t.Fatalf("unknown message = %q, want fixed safe fallback", envelope.Message)
			}
			if tc.code == 409 && envelope.Message != "数据已存在，请勿重复提交" {
				t.Fatalf("conflict message = %q, want fixed Chinese conflict message", envelope.Message)
			}
		})
	}
}

func TestAC_ERR_01_BizErrorPreservesCodeAndSanitizesMessage(t *testing.T) {
	// AC-ERR-01
	cases := []struct {
		name    string
		err     error
		code    int
		message string
	}{
		{
			name:    "wrapped forbidden",
			err:     fmt.Errorf("controller: %w", bizerrors.New(bizerrors.CodeForbidden, "无权访问该笔记本")),
			code:    bizerrors.CodeForbidden,
			message: "无权访问该笔记本",
		},
		{
			name:    "expired token",
			err:     bizerrors.New(bizerrors.CodeTokenExpired, "登录已过期，请重新登录"),
			code:    bizerrors.CodeTokenExpired,
			message: "登录已过期，请重新登录",
		},
		{
			name:    "dirty biz message",
			err:     bizerrors.New(bizerrors.CodeForbidden, "Access denied: overdue-payment https://help.aliyun.com/error"),
			code:    bizerrors.CodeForbidden,
			message: "模型服务账号欠费或额度不足，请充值或更换 API Key 后重试",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, envelope, _ := acErrPerformResponse(t, func(c *gin.Context) {
				response.BizError(c, tc.err)
			})
			if envelope.Code != tc.code {
				t.Fatalf("code = %d, want %d", envelope.Code, tc.code)
			}
			if envelope.Message != tc.message {
				t.Fatalf("message = %q, want %q", envelope.Message, tc.message)
			}
			acErrAssertSafeMessage(t, envelope.Message, "https://", "overdue-payment", "Access denied")
		})
	}
}

func TestAC_ERR_01_ErrorAndInternalErrorSanitizeRawMessages(t *testing.T) {
	// AC-ERR-01
	cases := []struct {
		name    string
		code    int
		message string
		want    string
	}{
		{name: "internal raw url", code: 500, message: "failed https://example.internal/private", want: "服务暂时不可用，请稍后重试"},
		{name: "unavailable raw sql", code: 503, message: "Error 1062: Duplicate entry 'x'", want: "服务暂时不可用，请稍后重试"},
		{name: "internal service raw ip", code: 50001, message: "dial tcp 10.1.2.3:6379: connection refused", want: "服务暂时不可用，请稍后重试"},
		{name: "safe chinese", code: 500, message: "数据库维护中，请稍后重试", want: "数据库维护中，请稍后重试"},
		{name: "bad request raw", code: 400, message: "invalid character 'x' looking for beginning of value", want: "服务暂时不可用，请稍后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, envelope, _ := acErrPerformResponse(t, func(c *gin.Context) {
				response.Error(c, tc.code, tc.message)
			})
			if envelope.Code != tc.code {
				t.Fatalf("code = %d, want %d", envelope.Code, tc.code)
			}
			if envelope.Message != tc.want {
				t.Fatalf("message = %q, want %q", envelope.Message, tc.want)
			}
			acErrAssertSafeMessage(t, envelope.Message, "https://", "Error 1062", "Duplicate entry", "10.1.2.3", "dial tcp", "invalid character")
		})
	}

	t.Run("InternalError uses same defense", func(t *testing.T) {
		_, envelope, _ := acErrPerformResponse(t, func(c *gin.Context) {
			response.InternalError(c, "panic: runtime error at /srv/app/main.go:42")
		})
		if envelope.Code != 500 {
			t.Fatalf("code = %d, want 500", envelope.Code)
		}
		if envelope.Message != "服务暂时不可用，请稍后重试" {
			t.Fatalf("message = %q, want safe fallback", envelope.Message)
		}
		acErrAssertSafeMessage(t, envelope.Message, "panic:", "runtime error", "/srv/app", ".go:")
	})
}

func TestAC_ERR_01_AllHelperMessagesAreSanitized(t *testing.T) {
	// AC-ERR-01
	raw := "status code: 502 Bad Request https://upstream.example/internal"
	cases := []struct {
		name   string
		code   int
		handle func(*gin.Context)
	}{
		{name: "BadRequest", code: 400, handle: func(c *gin.Context) { response.BadRequest(c, raw) }},
		{name: "Unauthorized", code: 401, handle: func(c *gin.Context) { response.Unauthorized(c, raw) }},
		{name: "Forbidden", code: 403, handle: func(c *gin.Context) { response.Forbidden(c, raw) }},
		{name: "NotFound", code: 404, handle: func(c *gin.Context) { response.NotFound(c, raw) }},
		{name: "ErrorWithData", code: 400, handle: func(c *gin.Context) { response.ErrorWithData(c, 400, raw, map[string]string{"echo": "safe"}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, envelope, body := acErrPerformResponse(t, tc.handle)
			if envelope.Code != tc.code {
				t.Fatalf("code = %d, want %d", envelope.Code, tc.code)
			}
			acErrAssertSafeMessage(t, envelope.Message, "status code:", "Bad Request", "https://", "upstream.example")
			if strings.Contains(body, "status code:") || strings.Contains(body, "https://") {
				t.Fatalf("response body leaks raw message: %s", body)
			}
		})
	}
}
