package external

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const upstreamSnippetMaxBytes = 500

// UpstreamError 上游服务非 2xx 响应的结构化错误（仅供内部日志/错误链诊断，不直接展示给用户）
type UpstreamError struct {
	Service      string
	StatusCode   int
	UpstreamCode string
	BodySnippet  string
}

// Error 实现 error 接口（含 Service、StatusCode、截断 500 字节的 BodySnippet）
func (e *UpstreamError) Error() string {
	if e == nil {
		return "upstream error"
	}
	snippet := TruncateUTF8(e.BodySnippet, upstreamSnippetMaxBytes)
	return fmt.Sprintf("%s 上游错误 (status=%d, code=%s): %s", e.Service, e.StatusCode, e.UpstreamCode, snippet)
}

// StatusInfo 返回 HTTP 状态码与上游业务错误码，供 pkg/errors.Classify 通过接口断言读取
func (e *UpstreamError) StatusInfo() (int, string) {
	if e == nil {
		return 0, ""
	}
	return e.StatusCode, e.UpstreamCode
}

// NewUpstreamError 根据非 2xx 响应构造 UpstreamError，自动解析上游 JSON code 并截断 body 摘要
func NewUpstreamError(service string, statusCode int, body []byte) *UpstreamError {
	return &UpstreamError{
		Service:      service,
		StatusCode:   statusCode,
		UpstreamCode: ExtractUpstreamCode(body),
		BodySnippet:  TruncateUTF8(string(body), upstreamSnippetMaxBytes),
	}
}

// TruncateUTF8 按字节上限截断字符串并保证 UTF-8 合法
func TruncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	s = s[:maxBytes]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s
}

// ExtractUpstreamCode 从上游 JSON 错误体中提取业务错误码（支持 OpenAI/阿里云/Anthropic/博查等常见格式）
func ExtractUpstreamCode(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	// SDK 错误文本可能以 "Error code: 400 - {...}" 形式包裹 JSON
	if idx := strings.Index(trimmed, "{"); idx > 0 {
		trimmed = trimmed[idx:]
	}
	if !strings.HasPrefix(trimmed, "{") {
		return ""
	}
	var raw struct {
		Code    json.RawMessage `json:"code"`
		Type    string          `json:"type"`
		Error   json.RawMessage `json:"error"`
		ErrCode string          `json:"error_code"`
	}
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return ""
	}
	if code := rawCodeToString(raw.Code); code != "" {
		return code
	}
	if raw.ErrCode != "" {
		return raw.ErrCode
	}
	if len(raw.Error) > 0 {
		if raw.Error[0] == '"' {
			var s string
			if json.Unmarshal(raw.Error, &s) == nil && s != "" {
				return s
			}
		} else {
			var inner struct {
				Code    json.RawMessage `json:"code"`
				Type    string          `json:"type"`
				ErrCode string          `json:"error_code"`
			}
			if json.Unmarshal(raw.Error, &inner) == nil {
				if code := rawCodeToString(inner.Code); code != "" {
					return code
				}
				if inner.ErrCode != "" {
					return inner.ErrCode
				}
				if inner.Type != "" {
					return inner.Type
				}
			}
		}
	}
	if raw.Type != "" && raw.Type != "error" {
		return raw.Type
	}
	return ""
}

func rawCodeToString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}
