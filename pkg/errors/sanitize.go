package errors

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	ipPortPattern           = regexp.MustCompile(`\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`)
	mysqlErrPattern         = regexp.MustCompile(`(?i)Error\s+1\d{3,}`)
	skKeyPattern            = regexp.MustCompile(`sk-[A-Za-z0-9_\-]{8,}`)
	bearerPattern           = regexp.MustCompile(`Bearer\s+\S+`)
	selectSQLPattern        = regexp.MustCompile(`(?i)\bselect\b[\s\S]{1,500}\bfrom\b`)
	englishErrorWordPattern = regexp.MustCompile(`(?i)\berror\b`)
)

// SanitizeUserMessage 清洗面向用户的错误文案：
// 空串原样返回空串；正常中文业务文案原样保留；
// 含原始上游错误、URL/IP、SQL、堆栈、密钥等危险特征时返回分类中文提示或安全兜底。
func SanitizeUserMessage(msg string) string {
	if strings.TrimSpace(msg) == "" {
		return ""
	}
	if !containsUnsafeMessageFeature(msg) {
		return msg
	}

	// 触发清洗：尝试按明确类别映射中文提示
	classified := classifyNonBizErrorString(msg)
	if classified.Kind != KindUnknown {
		return classified.Message
	}
	return defaultSafeMessage
}

func classifyNonBizErrorString(msg string) ClassifiedError {
	return classifyKindBySignals(extractStatusCodeFromText(msg), strings.ToLower(msg))
}

func extractStatusCodeFromText(text string) int {
	for _, re := range statusCodePatterns {
		if m := re.FindStringSubmatch(text); len(m) > 1 {
			n := 0
			for _, ch := range m[1] {
				if ch >= '0' && ch <= '9' {
					n = n*10 + int(ch-'0')
				}
			}
			if n >= 100 && n <= 599 {
				return n
			}
		}
	}
	return 0
}

func containsUnsafeMessageFeature(msg string) bool {
	lower := strings.ToLower(msg)

	// URL / 链接
	if strings.Contains(lower, "http://") || strings.Contains(lower, "https://") || strings.Contains(lower, "www.") {
		return true
	}
	// IP / IP:端口
	if ipPortPattern.MatchString(msg) {
		return true
	}
	// SQL / 数据库错误特征
	if mysqlErrPattern.MatchString(msg) ||
		selectSQLPattern.MatchString(msg) ||
		containsAnyFold(lower, "sql:", "sqlstate", "duplicate entry", "gorm.err", "insert into", "delete from", "update set") {
		return true
	}
	// 堆栈 / panic / runtime
	if containsAnyFold(lower, "goroutine ", "panic:", "runtime error", ".go:", "stack trace") {
		return true
	}
	// 上游英文技术错误特征
	if containsAnyFold(lower,
		"status code:", "status code :", "status:", "[batchupsert]",
		"invalid character", "cannot unmarshal", "json: cannot",
		"dial tcp", "dial udp", "connection refused", "no such host",
		"x509:", "access denied", "account is in good standing",
		"overdue-payment", "insufficient_quota", "context_deadline_exceeded",
		"deadline exceeded", "i/o timeout", "tls handshake timeout",
		"requesterror code:", "error code: ",
	) {
		return true
	}
	// 疑似密钥
	if skKeyPattern.MatchString(msg) || bearerPattern.MatchString(msg) {
		return true
	}
	// 英文原始错误词（含中文前缀中拼入 %w 长英文段的情况）
	if strings.Contains(lower, "failed") || strings.Contains(lower, "bad request") ||
		strings.Contains(lower, "exception") || strings.Contains(lower, "unexpected eof") ||
		strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out") ||
		strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "context canceled") || strings.Contains(lower, "context cancelled") ||
		englishErrorWordPattern.MatchString(msg) {
		return true
	}
	// 纯英文长句含 error / failed / Bad Request（不含中文字符）
	if !containsHan(msg) && len(msg) >= 20 &&
		(strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "bad request")) {
		return true
	}
	// 常见主机/容器绝对路径
	if strings.Contains(msg, "C:\\") || strings.Contains(msg, ":\\Users\\") ||
		containsAnyFold(msg, "/home/", "/Users/", "/var/", "/tmp/", "/opt/") {
		return true
	}
	return false
}

func containsAnyFold(lower string, subs ...string) bool {
	for _, s := range subs {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
