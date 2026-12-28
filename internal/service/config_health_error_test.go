package service_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/service"
)

const acErrFakeAPIKey = "sk-fake-test-key-12345678"

func acErrAssertCleanHealthResult(t *testing.T, result *service.HealthCheckResult) {
	t.Helper()
	if result == nil {
		t.Fatal("HealthCheckResult is nil")
	}
	combined := result.Message + "\n" + result.Detail
	for _, forbidden := range []string{
		"http://", "https://", "Access denied", "overdue-payment", "insufficient_quota",
		"invalid_api_key", "rate_limit_exceeded", "status code:", "account is in good standing",
		acErrFakeAPIKey, "Incorrect API key", "too many requests",
	} {
		if strings.Contains(combined, forbidden) {
			t.Fatalf("health result leaks %q: message=%q detail=%q", forbidden, result.Message, result.Detail)
		}
	}
}

func acErrEmbeddingServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/embeddings") {
			t.Errorf("path = %q, want suffix /embeddings", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return server
}

func acErrEmbeddingConfig(serverURL string) (*entity.UserConfig, *int) {
	dimensions := 1024
	return &entity.UserConfig{
		Provider:   "openai",
		APIKey:     acErrFakeAPIKey,
		APIURL:     serverURL,
		Model:      "text-embedding-v3",
		Dimensions: &dimensions,
	}, &dimensions
}

func TestAC_ERR_06_EmbeddingQuotaAndAuthAreClassifiedAndClean(t *testing.T) {
	// AC-ERR-06
	cases := []struct {
		name        string
		status      int
		body        string
		wantHealthy bool
		wantQuota   bool
	}{
		{
			name:        "400 overdue",
			status:      400,
			body:        `{"error":{"code":"overdue-payment","message":"Access denied, please make sure your account is in good standing. https://help.aliyun.com/zh/model-studio/error-code#overdue-payment"}}`,
			wantHealthy: false,
			wantQuota:   true,
		},
		{
			name:        "401 invalid key",
			status:      401,
			body:        `{"error":{"code":"invalid_api_key","message":"Incorrect API key provided"}}`,
			wantHealthy: false,
		},
		{
			name:        "429 quota",
			status:      429,
			body:        `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota"}}`,
			wantHealthy: false,
			wantQuota:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := acErrEmbeddingServer(t, tc.status, tc.body)
			config, _ := acErrEmbeddingConfig(server.URL)
			result := service.NewConfigHealthChecker().TestConfig("embedding", config)
			if result.Healthy != tc.wantHealthy {
				t.Fatalf("Healthy = %v, want %v; message=%q detail=%q", result.Healthy, tc.wantHealthy, result.Message, result.Detail)
			}
			if tc.wantQuota {
				if !strings.Contains(result.Message, "欠费") && !strings.Contains(result.Message, "额度") {
					t.Fatalf("message = %q, want quota guidance", result.Message)
				}
				if strings.Contains(result.Message, "API Key 无效") {
					t.Fatalf("quota message misclassified as invalid API key: %q", result.Message)
				}
			} else if !strings.Contains(result.Message, "认证失败") && !strings.Contains(result.Message, "API Key") {
				t.Fatalf("message = %q, want authentication guidance", result.Message)
			}
			acErrAssertCleanHealthResult(t, result)
		})
	}
}

func TestAC_ERR_06_EmbeddingTransientRateLimitRemainsHealthyWithSafeMessage(t *testing.T) {
	// AC-ERR-06
	server := acErrEmbeddingServer(t, 429, `{"error":{"code":"rate_limit_exceeded","message":"too many requests"}}`)
	config, _ := acErrEmbeddingConfig(server.URL)
	result := service.NewConfigHealthChecker().TestConfig("embedding", config)
	if !result.Healthy {
		t.Fatalf("Healthy = false, want true; message=%q detail=%q", result.Message, result.Detail)
	}
	if result.Message != "配置可连通，但当前触发服务商限流，请稍后重试" {
		t.Fatalf("message = %q, want fixed transient-rate-limit guidance", result.Message)
	}
	if result.Detail != "" {
		t.Fatalf("detail = %q, want empty for transient rate limit", result.Detail)
	}
	acErrAssertCleanHealthResult(t, result)
}

func TestAC_ERR_06_EmbeddingServerErrorAndDimensionMismatchAreSafe(t *testing.T) {
	// AC-ERR-06
	t.Run("server error", func(t *testing.T) {
		server := acErrEmbeddingServer(t, 500, `{"error":{"message":"internal server error https://example.internal/private"}}`)
		config, _ := acErrEmbeddingConfig(server.URL)
		result := service.NewConfigHealthChecker().TestConfig("embedding", config)
		if result.Healthy {
			t.Fatalf("Healthy = true, want false; message=%q", result.Message)
		}
		if !strings.Contains(result.Message, "暂时不可用") && !strings.Contains(result.Message, "稍后重试") {
			t.Fatalf("message = %q, want unavailable guidance", result.Message)
		}
		acErrAssertCleanHealthResult(t, result)
	})

	t.Run("dimension mismatch", func(t *testing.T) {
		vector := make([]float64, 1536)
		for i := range vector {
			vector[i] = 0.1
		}
		body, err := json.Marshal(map[string]any{
			"data":  []map[string]any{{"embedding": vector}},
			"model": "text-embedding-v3",
		})
		if err != nil {
			t.Fatalf("marshal embedding response: %v", err)
		}
		server := acErrEmbeddingServer(t, 200, string(body))
		config, _ := acErrEmbeddingConfig(server.URL)
		result := service.NewConfigHealthChecker().TestConfig("embedding", config)
		if result.Healthy {
			t.Fatalf("Healthy = true, want false; message=%q", result.Message)
		}
		if !strings.Contains(result.Message, "维度") || !strings.Contains(result.Message, "1024") || !strings.Contains(result.Message, "1536") {
			t.Fatalf("message = %q, want dimension mismatch details", result.Message)
		}
		if !strings.Contains(result.Detail, "请将向量维度修改为 1536") {
			t.Fatalf("detail = %q, want safe next-step dimension advice", result.Detail)
		}
		acErrAssertCleanHealthResult(t, result)
	})
}

func TestAC_ERR_06_LLMHealthCheckUsesSameQuotaAuthAndRateLimitRules(t *testing.T) {
	// AC-ERR-06
	cases := []struct {
		name        string
		status      int
		body        string
		wantHealthy bool
		wantQuota   bool
		wantMessage string
	}{
		{name: "quota 400", status: 400, body: `{"error":{"code":"overdue-payment","message":"Access denied, account is in good standing. https://help.aliyun.com/error"}}`, wantHealthy: false, wantQuota: true},
		{name: "auth 401", status: 401, body: `{"error":{"code":"invalid_api_key","message":"Incorrect API key provided"}}`, wantHealthy: false},
		{name: "transient 429", status: 429, body: `{"error":{"code":"rate_limit_exceeded","message":"too many requests"}}`, wantHealthy: true, wantMessage: "配置可连通，但当前触发服务商限流，请稍后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/models" {
					t.Errorf("path = %q, want /models", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			result := service.NewConfigHealthChecker().TestConfig("llm", &entity.UserConfig{
				Provider: "openai",
				APIKey:   acErrFakeAPIKey,
				APIURL:   server.URL,
				Model:    "model-x",
			})
			if result.Healthy != tc.wantHealthy {
				t.Fatalf("Healthy = %v, want %v; message=%q detail=%q", result.Healthy, tc.wantHealthy, result.Message, result.Detail)
			}
			if tc.wantQuota && !strings.Contains(result.Message, "欠费") && !strings.Contains(result.Message, "额度") {
				t.Fatalf("message = %q, want quota guidance", result.Message)
			}
			if tc.wantMessage != "" && result.Message != tc.wantMessage {
				t.Fatalf("message = %q, want %q", result.Message, tc.wantMessage)
			}
			acErrAssertCleanHealthResult(t, result)
		})
	}
}
