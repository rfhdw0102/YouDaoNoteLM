package response

import (
	stderrors "errors"
	"math"
	"strings"
	"unicode"

	"YoudaoNoteLm/pkg/errors"
	"YoudaoNoteLm/pkg/logger"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const safeUnavailableMessage = "服务暂时不可用，请稍后重试"

// Response 统一响应结构
type Response struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// Success 成功响应
func Success(c *gin.Context, data interface{}) {
	c.JSON(200, Response{
		Code:    errors.CodeSuccess,
		Message: errors.GetMessage(errors.CodeSuccess),
		Data:    data,
	})
}

// SuccessWithMessage 成功响应（自定义消息）
func SuccessWithMessage(c *gin.Context, message string, data interface{}) {
	c.JSON(200, Response{
		Code:    errors.CodeSuccess,
		Message: message,
		Data:    data,
	})
}

// sanitizeResponseMessage 统一清洗错误出口 message，确保非空且为安全中文可读文案
func sanitizeResponseMessage(code int, message string) string {
	msg := errors.SanitizeUserMessage(message)
	// 原始技术错误/上游脏文本经清洗发生替换时，对外 Error 统一返回安全兜底中文文案
	if msg != message && strings.TrimSpace(message) != "" {
		return safeUnavailableMessage
	}
	if msg == "" {
		if code == errors.CodeInternalError || code == errors.CodeServiceUnavailable || code == errors.CodeInternalServiceError {
			return safeUnavailableMessage
		}
		msg = errors.GetMessage(code)
		if msg == "" || msg == "未知错误" {
			return "请求处理失败，请稍后重试"
		}
	}
	if !containsChinese(msg) {
		if code == errors.CodeInternalError || code == errors.CodeServiceUnavailable || code == errors.CodeInternalServiceError {
			return safeUnavailableMessage
		}
		if fallback := errors.GetMessage(code); fallback != "" && fallback != "未知错误" && containsChinese(fallback) {
			return fallback
		}
		return "请求处理失败，请稍后重试"
	}
	return msg
}

func containsChinese(s string) bool {
	for _, r := range strings.TrimSpace(s) {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// Error 错误响应
func Error(c *gin.Context, code int, message string) {
	c.JSON(200, Response{
		Code:    code,
		Message: sanitizeResponseMessage(code, message),
	})
}

// ErrorWithData 错误响应（带数据）
func ErrorWithData(c *gin.Context, code int, message string, data interface{}) {
	c.JSON(200, Response{
		Code:    code,
		Message: sanitizeResponseMessage(code, message),
		Data:    data,
	})
}

// BizError 业务错误响应（统一出口：BizError 保留 code 与清洗后的 message，其余按 Classify 分类）
func BizError(c *gin.Context, err error) {
	if err == nil {
		Error(c, errors.CodeInternalServiceError, safeUnavailableMessage)
		return
	}

	var bizErr *errors.BizError
	if stderrors.As(err, &bizErr) && bizErr != nil {
		Error(c, bizErr.Code, errors.SanitizeUserMessage(bizErr.Message))
		return
	}

	logger.Error("请求处理失败", zap.Error(err))
	classified := errors.Classify(err)
	Error(c, classified.Code, classified.Message)
}

// BadRequest 400 错误
func BadRequest(c *gin.Context, message string) {
	Error(c, errors.CodeBadRequest, message)
}

// Unauthorized 401 错误
func Unauthorized(c *gin.Context, message string) {
	Error(c, errors.CodeUnauthorized, message)
}

// Forbidden 403 错误
func Forbidden(c *gin.Context, message string) {
	Error(c, errors.CodeForbidden, message)
}

// NotFound 404 错误
func NotFound(c *gin.Context, message string) {
	Error(c, errors.CodeNotFound, message)
}

// InternalError 500 错误
func InternalError(c *gin.Context, message string) {
	Error(c, errors.CodeInternalError, message)
}

// PageRequest 分页请求参数
type PageRequest struct {
	Page int `form:"page" binding:"required,min=1"`         // 页码，从1开始
	Size int `form:"size" binding:"required,min=1,max=100"` // 每页大小，最大100
}

// PageResponse 分页响应结构
type PageResponse struct {
	List      interface{} `json:"list"`       // 数据列表
	Total     int64       `json:"total"`      // 总记录数
	Page      int         `json:"page"`       // 当前页码
	Size      int         `json:"size"`       // 每页大小
	TotalPage int         `json:"total_page"` // 总页数
}

// NewPageResponse 创建分页响应
func NewPageResponse(list interface{}, total int64, page, size int) *PageResponse {
	totalPage := int(math.Ceil(float64(total) / float64(size)))
	return &PageResponse{
		List:      list,
		Total:     total,
		Page:      page,
		Size:      size,
		TotalPage: totalPage,
	}
}
