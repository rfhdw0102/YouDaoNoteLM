package external_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"YoudaoNoteLm/internal/service/external"
	"YoudaoNoteLm/internal/service/external/embedding"
	"YoudaoNoteLm/internal/service/external/llm"
	"YoudaoNoteLm/internal/service/external/markitdown"
	"YoudaoNoteLm/internal/service/external/reranker"
	"YoudaoNoteLm/internal/service/external/search"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

func TestAC_ERR_02_UpstreamErrorImplementsStatusInfoAndTruncatesDiagnosticBody(t *testing.T) {
	// AC-ERR-02
	upstream := &external.UpstreamError{
		Service:      "embedding",
		StatusCode:   400,
		UpstreamCode: "overdue-payment",
		BodySnippet:  strings.Repeat("x", 600),
	}
	status, code := upstream.StatusInfo()
	if status != 400 || code != "overdue-payment" {
		t.Fatalf("StatusInfo() = %d/%q, want 400/overdue-payment", status, code)
	}
	message := upstream.Error()
	if !strings.Contains(message, "embedding") || !strings.Contains(message, "400") {
		t.Fatalf("Error() = %q, want service and status", message)
	}
	if count := strings.Count(message, "x"); count > 500 {
		t.Fatalf("Error() contains %d body bytes, want <= 500", count)
	}
	var target *external.UpstreamError
	if !errors.As(fmt.Errorf("outer: %w", upstream), &target) || target != upstream {
		t.Fatal("wrapped UpstreamError was not recovered with errors.As")
	}
}

func TestAC_ERR_02_OpenAIClientNon2xxErrorsAreTypedAndClassified(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		name   string
		status int
		body   string
		code   int
	}{
		{name: "401", status: 401, body: `{"error":{"code":"invalid_api_key","message":"Incorrect API key provided"}}`, code: 40040},
		{name: "400 overdue", status: 400, body: `{"error":{"code":"overdue-payment","message":"Access denied, account is in good standing. https://help.aliyun.com/error"}}`, code: 40041},
		{name: "429", status: 429, body: `{"error":{"code":"rate_limit_exceeded","message":"too many requests"}}`, code: 40042},
		{name: "400 context", status: 400, body: `{"error":{"code":"context_length_exceeded","message":"maximum context length exceeded"}}`, code: 40043},
		{name: "500", status: 500, body: `{"error":{"code":"internal","message":"internal server error"}}`, code: 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					t.Errorf("path = %q, want /chat/completions", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := llm.NewOpenAIClient("test", server.URL, "fake-key", "model-x")
			_, err := client.Chat([]llm.Message{{Role: "user", Content: "hello"}})
			if err == nil {
				t.Fatal("expected non-2xx error")
			}
			var upstream *external.UpstreamError
			if !errors.As(err, &upstream) {
				t.Fatalf("error %T %v is not *external.UpstreamError", err, err)
			}
			status, _ := upstream.StatusInfo()
			if status != tc.status {
				t.Fatalf("StatusInfo status = %d, want %d", status, tc.status)
			}
			if len(upstream.BodySnippet) > 500 {
				t.Fatalf("BodySnippet len = %d, want <= 500", len(upstream.BodySnippet))
			}
			classified := bizerrors.Classify(err)
			if classified.Code != tc.code {
				t.Fatalf("Classify() = %#v, want code %d", classified, tc.code)
			}
			for _, forbidden := range []string{"https://", "Access denied", "overdue-payment", "status code:", "Incorrect API key"} {
				if strings.Contains(classified.Message, forbidden) {
					t.Fatalf("classified message %q contains %q", classified.Message, forbidden)
				}
			}
		})
	}
}

func TestAC_ERR_02_EmbeddingNon2xxTextFallbackClassifiesQuota(t *testing.T) {
	// AC-ERR-02
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/embeddings") {
			t.Errorf("path = %q, want suffix /embeddings", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, `{"error":{"code":"overdue-payment","message":"Access denied, account is in good standing. https://help.aliyun.com/error#overdue-payment"}}`)
	}))
	defer server.Close()
	service, err := embedding.NewOpenAIEmbeddingService("fake-key", "text-embedding-v3", server.URL, 1024)
	if err != nil {
		t.Fatalf("NewOpenAIEmbeddingService: %v", err)
	}
	_, err = service.Embed("test")
	if err == nil {
		t.Fatal("expected embedding error")
	}
	classified := bizerrors.Classify(err)
	if classified.Kind != bizerrors.KindQuota || classified.Code != 40041 {
		t.Fatalf("Classify() = %#v, want quota/40041; raw=%v", classified, err)
	}
	if !strings.Contains(classified.Message, "欠费") && !strings.Contains(classified.Message, "额度") {
		t.Fatalf("message = %q, want quota guidance", classified.Message)
	}
}

func TestAC_ERR_02_SearchNon2xxPreservesBizCodesAndClassifiesRawEngine(t *testing.T) {
	// AC-ERR-02
	t.Run("provider client keeps 40011", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"error":"invalid key"}`)
		}))
		defer server.Close()
		client := external.NewBochaSearchClient(server.Client(), "/v1/web-search")
		_, err := client.Search(context.Background(), external.SearchProviderConfig{BaseURL: server.URL, APIKey: "fake-key"}, &external.SearchProviderRequest{Query: "test"})
		if err == nil {
			t.Fatal("expected search error")
		}
		var bizErr *bizerrors.BizError
		if !errors.As(err, &bizErr) || bizErr.Code != 40011 {
			t.Fatalf("error = %#v, want BizError code 40011", err)
		}
	})

	for _, tc := range []struct {
		name   string
		status int
		code   int
	}{
		{name: "engine auth", status: 401, code: 40040},
		{name: "engine unavailable", status: 500, code: 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, `{"error":"upstream failure"}`)
			}))
			defer server.Close()
			engine := search.NewBochaEngine(server.URL, "fake-key")
			_, err := engine.Search("test", 1)
			if err == nil {
				t.Fatal("expected search engine error")
			}
			if got := bizerrors.Classify(err).Code; got != tc.code {
				t.Fatalf("Classify() code = %d, want %d; raw=%v", got, tc.code, err)
			}
		})
	}
}

func TestAC_ERR_02_RerankerNon2xxIsClassified(t *testing.T) {
	// AC-ERR-02
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/rerank" {
			t.Errorf("path = %q, want /v1/rerank", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, `{"error":"invalid api key"}`)
	}))
	defer server.Close()
	service, err := reranker.NewJinaReranker("fake-key", server.URL, "model-x")
	if err != nil {
		t.Fatalf("NewJinaReranker: %v", err)
	}
	_, err = service.Rerank("query", []string{"doc"}, 1)
	if err == nil {
		t.Fatal("expected reranker error")
	}
	if got := bizerrors.Classify(err).Code; got != 40040 {
		t.Fatalf("Classify() code = %d, want 40040; raw=%v", got, err)
	}
}

func TestAC_ERR_02_MarkItDownNon2xxIsClassified(t *testing.T) {
	// AC-ERR-02
	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   int
	}{
		{name: "quota", status: 400, body: `{"error":{"code":"overdue-payment","message":"Access denied, account is in good standing"}}`, code: 40041},
		{name: "unavailable", status: 503, body: `{"error":"service unavailable"}`, code: 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/convert" {
					t.Errorf("path = %q, want /convert", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := markitdown.NewClient(server.URL)
			_, err := client.ConvertReader("test.txt", strings.NewReader("hello"))
			if err == nil {
				t.Fatal("expected MarkItDown error")
			}
			if got := bizerrors.Classify(err).Code; got != tc.code {
				t.Fatalf("Classify() code = %d, want %d; raw=%v", got, tc.code, err)
			}
		})
	}
}
