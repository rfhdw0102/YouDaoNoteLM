package response_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	"YoudaoNoteLm/pkg/response"
)

// loginLikeRequest 字段名与 JSON 名不一致（CaptchaID/captcha_id、CaptchaX/captcha_x），
// 用于回归“参数不能为空；参数不能为空”重复文案问题。
type loginLikeRequest struct {
	Email     string `json:"email" binding:"required,email"`
	Password  string `json:"password" binding:"required"`
	CaptchaID string `json:"captcha_id" binding:"required"`
	CaptchaX  int    `json:"captcha_x" binding:"required"`
}

// 回归：Go 字段名（CaptchaID/CaptchaX）应映射为带字段名的中文提示，而不是统一的“参数不能为空”。
func TestParseValidationErrorsMapsGoFieldNamesWithUnderscoreJSON(t *testing.T) {
	err := binding.Validator.ValidateStruct(loginLikeRequest{Email: "a@b.com", Password: "x"})
	if err == nil {
		t.Fatal("expected validation errors")
	}
	var ve validator.ValidationErrors
	if !errors.As(err, &ve) {
		t.Fatalf("expected validator.ValidationErrors, got %T", err)
	}
	msg := response.ParseValidationErrors(err)
	for _, want := range []string{"验证码标识不能为空", "验证码位置不能为空"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q missing %q", msg, want)
		}
	}
	if strings.Contains(msg, "参数不能为空") {
		t.Fatalf("message %q still contains generic 参数不能为空", msg)
	}
}

// 未映射字段仍回退为“参数”，且不泄露 Go 字段名。
type unknownFieldRequest struct {
	MysteryValue string `json:"mystery_value" binding:"required"`
}

func TestParseValidationErrorsUnknownFieldStillFallsBack(t *testing.T) {
	err := binding.Validator.ValidateStruct(unknownFieldRequest{})
	if err == nil {
		t.Fatal("expected validation errors")
	}
	msg := response.ParseValidationErrors(err)
	if !strings.Contains(msg, "参数不能为空") {
		t.Fatalf("message %q should fall back to 参数不能为空", msg)
	}
	if strings.Contains(msg, "MysteryValue") || strings.Contains(msg, "mystery_value") {
		t.Fatalf("message %q leaked field name", msg)
	}
}
