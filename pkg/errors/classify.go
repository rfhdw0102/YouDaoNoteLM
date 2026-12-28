package errors

import (
	"context"
	stderrors "errors"
	"net"
	"regexp"
	"strconv"
	"strings"

	mysql "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// ErrKind 错误分类枚举
type ErrKind string

const (
	KindUnknown       ErrKind = "unknown"
	KindAuth          ErrKind = "auth"
	KindQuota         ErrKind = "quota"
	KindRateLimit     ErrKind = "rate_limit"
	KindModelNotFound ErrKind = "model_not_found"
	KindContextLength ErrKind = "context_length"
	KindTimeout       ErrKind = "timeout"
	KindUnavailable   ErrKind = "unavailable"
	KindDimension     ErrKind = "dimension"
	KindConflict      ErrKind = "conflict"
	KindNotFound      ErrKind = "not_found"
)

// ClassifiedError 分类后的对外安全错误
type ClassifiedError struct {
	Kind    ErrKind
	Code    int
	Message string
}

const defaultSafeMessage = "服务暂时不可用，请稍后重试"

// statusInfoProvider 由 UpstreamError 等上游 typed error 实现，避免循环依赖
type statusInfoProvider interface {
	StatusInfo() (int, string)
}

var (
	statusCodePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)status\s*code\s*[:=]\s*(\d{3})\b`),
		regexp.MustCompile(`(?i)\bstatus\s*[:=]\s*(\d{3})\b`),
		regexp.MustCompile(`\bHTTP\s+(\d{3})\b`),
		regexp.MustCompile(`\bHTTP/[\d.]+\s+(\d{3})\b`),
		regexp.MustCompile(`(?i)\berror\s+code\s*[:=]?\s*(\d{3})\b`),
		regexp.MustCompile(`(?i)\bcode\s*[:=]\s*(\d{3})\b`),
		regexp.MustCompile(`返回错误\s*\[?(\d{3})\]?`),
	}
)

// Classify 将任意错误分类为面向用户的中文提示与稳定业务码（永不 panic）
func Classify(err error) (result ClassifiedError) {
	defer func() {
		if recover() != nil {
			result = classifiedForKind(KindUnknown)
		}
	}()
	if err == nil {
		return classifiedForKind(KindUnknown)
	}

	// 1. BizError 保留原 Code 与中文 Message（防御性清洗）
	var bizErr *BizError
	if stderrors.As(err, &bizErr) && bizErr != nil {
		msg := SanitizeUserMessage(bizErr.Message)
		if msg == "" {
			msg = GetMessage(bizErr.Code)
			if msg == "未知错误" || msg == "" {
				msg = defaultSafeMessage
			}
		}
		return ClassifiedError{
			Kind:    kindFromCode(bizErr.Code),
			Code:    bizErr.Code,
			Message: msg,
		}
	}

	return classifyNonBizError(err)
}

func classifyNonBizError(err error) ClassifiedError {
	// 2. gorm.ErrRecordNotFound
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return classifiedForKind(KindNotFound)
	}

	// 3. MySQL 特定错误码
	var myErr *mysql.MySQLError
	if stderrors.As(err, &myErr) && myErr != nil {
		switch myErr.Number {
		case 1062:
			return classifiedForKind(KindConflict)
		case 1205, 1213:
			return classifiedForKind(KindTimeout)
		default:
			// 其他 MySQL 错误不得误判为模型 API Key 认证失败，统一安全兜底
			return classifiedForKind(KindUnknown)
		}
	}

	// 4. context.DeadlineExceeded / net.Error 超时
	if stderrors.Is(err, context.DeadlineExceeded) {
		return classifiedForKind(KindTimeout)
	}
	var netErr net.Error
	if stderrors.As(err, &netErr) && netErr != nil && netErr.Timeout() {
		return classifiedForKind(KindTimeout)
	}

	return classifyFromTextAndChain(err)
}

func classifyFromTextAndChain(err error) ClassifiedError {
	statusCode := 0
	var textParts []string
	if err != nil {
		textParts = append(textParts, err.Error())
	}

	// 遍历错误包装链，收集 StatusInfo 与结构化 HTTP 状态码
	visited := 0
	var walk func(e error)
	walk = func(e error) {
		if e == nil || visited > 32 {
			return
		}
		visited++
		var si statusInfoProvider
		if stderrors.As(e, &si) && si != nil {
			sc, upCode := si.StatusInfo()
			if statusCode == 0 && sc > 0 {
				statusCode = sc
			}
			if upCode != "" {
				textParts = append(textParts, upCode)
			}
		}
		if hs, ok := e.(interface{ StatusCodeValue() int }); ok {
			if statusCode == 0 {
				if sc := hs.StatusCodeValue(); sc > 0 {
					statusCode = sc
				}
			}
		}
		if u, ok := e.(interface{ Unwrap() []error }); ok {
			for _, sub := range u.Unwrap() {
				walk(sub)
			}
			return
		}
		if u, ok := e.(interface{ Unwrap() error }); ok {
			walk(u.Unwrap())
		}
	}
	walk(err)

	fullText := strings.Join(textParts, " ")
	lower := strings.ToLower(fullText)

	// 无 typed status 时回退解析错误文本中的 HTTP 状态码
	if statusCode == 0 {
		for _, re := range statusCodePatterns {
			if m := re.FindStringSubmatch(fullText); len(m) > 1 {
				if n, convErr := strconv.Atoi(m[1]); convErr == nil && n >= 100 && n <= 599 {
					statusCode = n
					break
				}
			}
		}
	}

	return classifyKindBySignals(statusCode, lower)
}

func classifyKindBySignals(statusCode int, lower string) ClassifiedError {
	containsAny := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(lower, s) {
				return true
			}
		}
		return false
	}

	// 欠费 / quota 特征最高优先（即使 HTTP 400/401/403/429）
	if containsAny(
		"overdue", "arrearage", "insufficient quota", "insufficient_quota",
		"account is in good standing", "exceeded your current quota",
		"余额不足", "欠费", "额度不足", "额度已用尽", "配额耗尽",
	) {
		return classifiedForKind(KindQuota)
	}

	// 唯一键冲突文本兜底
	if containsAny("error 1062", "duplicate entry") {
		return classifiedForKind(KindConflict)
	}

	// 认证失败
	if statusCode == 401 || statusCode == 403 || containsAny(
		"invalid_api_key", "invalid api key", "authentication_error",
		"unauthorized", "incorrect api key", "access denied for user",
		"invalidaccesskeyid", "signaturedoesnotmatch",
	) {
		return classifiedForKind(KindAuth)
	}

	// 限流（非欠费）
	if statusCode == 429 || containsAny("throttling", "rate_limit_exceeded", "rate limit", "rate_limit") {
		return classifiedForKind(KindRateLimit)
	}

	// 上下文长度超限
	if containsAny("context_length_exceeded", "maximum context length", "上下文长度", "超出模型上下文") {
		return classifiedForKind(KindContextLength)
	}

	// 模型不存在 / 未开通
	if statusCode == 404 || containsAny("model_not_found", "model not found") ||
		(strings.Contains(lower, "model") && strings.Contains(lower, "does not exist")) ||
		(strings.Contains(lower, "模型") && strings.Contains(lower, "不存在")) {
		return classifiedForKind(KindModelNotFound)
	}

	// 向量维度不匹配
	if strings.Contains(lower, "dimension") &&
		(containsAny("match", "mismatch", "should be", "expected", "invalid dimension", "differ") ||
			(strings.Contains(lower, "dimension") && strings.Contains(lower, "error") && strings.Contains(lower, "vector"))) {
		return classifiedForKind(KindDimension)
	}
	if strings.Contains(lower, "向量维度") && containsAny("不匹配", "错误", "不一致") {
		return classifiedForKind(KindDimension)
	}

	// 上游 5xx 不可用（SPEC step 5：StatusCode >= 500 优先于网络文本特征，504 也归 KindUnavailable）
	if statusCode >= 500 {
		return classifiedForKind(KindUnavailable)
	}

	// 超时（文本特征或 408）
	if statusCode == 408 || containsAny("timeout", "timed out", "deadline exceeded", "i/o timeout", "timeout of", "超时") {
		return classifiedForKind(KindTimeout)
	}

	// 网络连接 / DNS / TLS 失败
	if containsAny(
		"connection refused", "dial tcp", "no such host", "tls", "x509:",
		"connection reset", "network is unreachable", "unexpected eof", "connection closed",
	) {
		return classifiedForKind(KindUnavailable)
	}

	return classifiedForKind(KindUnknown)
}

func classifiedForKind(kind ErrKind) ClassifiedError {
	switch kind {
	case KindAuth:
		return ClassifiedError{Kind: kind, Code: CodeUpstreamAuthFailed, Message: GetMessage(CodeUpstreamAuthFailed)}
	case KindQuota:
		return ClassifiedError{Kind: kind, Code: CodeUpstreamQuotaExhausted, Message: GetMessage(CodeUpstreamQuotaExhausted)}
	case KindRateLimit:
		return ClassifiedError{Kind: kind, Code: CodeUpstreamRateLimited, Message: GetMessage(CodeUpstreamRateLimited)}
	case KindContextLength:
		return ClassifiedError{Kind: kind, Code: CodeContextLengthExceeded, Message: GetMessage(CodeContextLengthExceeded)}
	case KindDimension:
		return ClassifiedError{Kind: kind, Code: CodeVectorDimensionMismatch, Message: GetMessage(CodeVectorDimensionMismatch)}
	case KindModelNotFound:
		return ClassifiedError{Kind: kind, Code: CodeLLMCallFailed, Message: "配置的模型不存在或未开通，请前往「设置」检查模型名称"}
	case KindTimeout:
		return ClassifiedError{Kind: kind, Code: CodeServiceUnavailable, Message: "服务响应超时，请稍后重试"}
	case KindUnavailable:
		return ClassifiedError{Kind: kind, Code: CodeServiceUnavailable, Message: defaultSafeMessage}
	case KindConflict:
		return ClassifiedError{Kind: kind, Code: CodeConflict, Message: "数据已存在，请勿重复提交"}
	case KindNotFound:
		return ClassifiedError{Kind: kind, Code: CodeNotFound, Message: "资源不存在或已被删除"}
	default:
		return ClassifiedError{Kind: KindUnknown, Code: CodeInternalServiceError, Message: defaultSafeMessage}
	}
}

func kindFromCode(code int) ErrKind {
	switch code {
	case CodeUpstreamAuthFailed, CodeUnauthorized, CodeInvalidToken, CodeTokenExpired, CodeInvalidCredentials, CodeInvalidYoudaoAPIKey, CodeSearchInvalidAPIKey:
		return KindAuth
	case CodeUpstreamQuotaExhausted, CodeSearchQuotaExhausted:
		return KindQuota
	case CodeUpstreamRateLimited, CodeVerifyCodeTooFrequent:
		return KindRateLimit
	case CodeContextLengthExceeded:
		return KindContextLength
	case CodeVectorDimensionMismatch:
		return KindDimension
	case CodeRequestTimeout, CodeSearchRequestTimeout, CodeSearchAgentTimeout, CodeConfigTestTimeout:
		return KindTimeout
	case CodeServiceUnavailable, CodeSearchProviderUnavailable:
		return KindUnavailable
	case CodeConflict, CodeDuplicateImport, CodeResourceAlreadyExists, CodeUserAlreadyExists:
		return KindConflict
	case CodeNotFound, CodeResourceNotFound, CodeUserNotFound, CodePreviewExpired:
		return KindNotFound
	default:
		return KindUnknown
	}
}
