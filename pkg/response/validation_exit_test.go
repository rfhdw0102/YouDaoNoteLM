package response_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"YoudaoNoteLm/pkg/response"
)

type acErrValidationRequest struct {
	Title      string `json:"title" binding:"required" validate:"required"`
	Content    string `json:"content" binding:"required" validate:"required"`
	URL        string `json:"url" binding:"required" validate:"required"`
	NotebookID string `json:"notebook_id" binding:"required" validate:"required"`
	SourceID   string `json:"source_id" binding:"required" validate:"required"`
	Mystery    string `json:"mystery" binding:"required" validate:"required"`
}

func acErrValidationErrors(t *testing.T) error {
	t.Helper()
	if err := validator.New().Struct(acErrValidationRequest{}); err != nil {
		return err
	}
	t.Fatal("expected validator errors for empty required fields")
	return nil
}

func acErrCallString(t *testing.T, fn func() string) (value, panicText string) {
	t.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			panicText = fmt.Sprint(recovered)
		}
	}()
	value = fn()
	return value, panicText
}

func TestAC_ERR_03_ParseValidationErrorsNilAndNonValidatorAreSafe(t *testing.T) {
	// AC-ERR-03
	cases := []struct {
		name string
		err  error
	}{
		{name: "nil", err: nil},
		{name: "json syntax", err: errors.New("invalid character 'x' looking for beginning of value")},
		{name: "eof", err: errors.New("EOF")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, panicText := acErrCallString(t, func() string { return response.ParseValidationErrors(tc.err) })
			if panicText != "" {
				t.Fatalf("ParseValidationErrors panicked: %s", panicText)
			}
			if got != "请求参数格式错误" {
				t.Fatalf("message = %q, want %q", got, "请求参数格式错误")
			}
			for _, forbidden := range []string{"invalid character", "EOF", "panic"} {
				if strings.Contains(got, forbidden) {
					t.Fatalf("message %q contains %q", got, forbidden)
				}
			}
		})
	}
}

func TestAC_ERR_03_ParseValidationErrorsMapsCommonFieldsAndFallsBack(t *testing.T) {
	// AC-ERR-03
	validationErr := acErrValidationErrors(t)
	for _, err := range []error{validationErr, fmt.Errorf("binding failed: %w", validationErr)} {
		got, panicText := acErrCallString(t, func() string { return response.ParseValidationErrors(err) })
		if panicText != "" {
			t.Fatalf("ParseValidationErrors panicked: %s", panicText)
		}
		for _, label := range []string{"标题", "内容", "链接", "笔记本", "知识源", "参数"} {
			if !strings.Contains(got, label) {
				t.Fatalf("message %q does not contain Chinese label %q", got, label)
			}
		}
		for _, forbidden := range []string{"Title", "Content", "NotebookID", "SourceID", "Mystery", "Field validation", "binding:"} {
			if strings.Contains(got, forbidden) {
				t.Fatalf("message %q leaks Go/validator detail %q", got, forbidden)
			}
		}
	}
}
