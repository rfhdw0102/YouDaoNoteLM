package response_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"YoudaoNoteLm/pkg/response"
)

type acErrBindRequest struct {
	Title      string `json:"title" binding:"required"`
	Content    string `json:"content" binding:"required"`
	URL        string `json:"url" binding:"required"`
	NotebookID string `json:"notebook_id" binding:"required"`
	SourceID   string `json:"source_id" binding:"required"`
	Mystery    string `json:"mystery" binding:"required"`
}

func TestAC_ERR_03_BindErrorNilAndMalformedJSONAreChineseAndSafe(t *testing.T) {
	// AC-ERR-03
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "syntax", body: `{"title":`, want: "请求体格式错误，请检查后重试"},
		{name: "type", body: `{"title":123}`, want: "请求体格式错误，请检查后重试"},
		{name: "empty", body: "", want: "请求体格式错误，请检查后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, envelope, _ := acErrPerformResponse(t, func(c *gin.Context) {
				var payload acErrBindRequest
				err := c.ShouldBindJSON(&payload)
				response.BindError(c, err)
			})
			if envelope.Code != 400 {
				t.Fatalf("code = %d, want 400", envelope.Code)
			}
			if envelope.Message != tc.want {
				t.Fatalf("message = %q, want %q", envelope.Message, tc.want)
			}
			for _, forbidden := range []string{"invalid character", "cannot unmarshal", "unmarshal", "EOF", "Go struct", "json:"} {
				if strings.Contains(envelope.Message, forbidden) {
					t.Fatalf("message %q contains forbidden token %q", envelope.Message, forbidden)
				}
			}
		})
	}

	t.Run("nil", func(t *testing.T) {
		_, envelope, _ := acErrPerformResponse(t, func(c *gin.Context) {
			response.BindError(c, nil)
		})
		if envelope.Code != 400 || envelope.Message != "请求参数错误" {
			t.Fatalf("envelope = %#v, want code=400 message=请求参数错误", envelope)
		}
	})
}

func TestAC_ERR_03_BindErrorValidatorUsesChineseLabelsAndFallback(t *testing.T) {
	// AC-ERR-03
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/", func(c *gin.Context) {
		var payload acErrBindRequest
		err := c.ShouldBindJSON(&payload)
		response.BindError(c, err)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("HTTP status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	var envelope acErrEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 400 {
		t.Fatalf("code = %d, want 400", envelope.Code)
	}
	for _, label := range []string{"标题", "内容", "链接", "笔记本", "知识源", "参数"} {
		if !strings.Contains(envelope.Message, label) {
			t.Fatalf("message %q does not contain Chinese label %q", envelope.Message, label)
		}
	}
	for _, forbidden := range []string{"Title", "Content", "NotebookID", "SourceID", "Mystery", "Field validation", "required"} {
		if strings.Contains(envelope.Message, forbidden) {
			t.Fatalf("message %q leaks internal field/tag %q", envelope.Message, forbidden)
		}
	}
}
