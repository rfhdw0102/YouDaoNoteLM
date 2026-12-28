package user_config

import (
	"testing"

	bizerrors "YoudaoNoteLm/pkg/errors"
)

func TestAC_ERR_02_NewErrorCodeMessagesAreRegistered(t *testing.T) {
	// AC-ERR-02
	cases := []struct {
		code int
		want string
	}{
		{code: 40040, want: "模型或外部服务认证失败，请前往「设置」检查 API Key 与权限"},
		{code: 40041, want: "模型服务账号欠费或额度不足，请充值或更换 API Key 后重试"},
		{code: 40042, want: "服务请求过于频繁，请稍后重试"},
		{code: 40043, want: "内容过长，超出模型上下文限制，请缩短内容后重试"},
		{code: 40044, want: "向量维度与索引不匹配，请检查 Embedding 维度配置"},
	}
	for _, tc := range cases {
		if got := bizerrors.GetMessage(tc.code); got != tc.want {
			t.Fatalf("GetMessage(%d) = %q, want %q", tc.code, got, tc.want)
		}
	}
}
