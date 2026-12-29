package response

import (
	"errors"
	"fmt"
	"strings"

	"YoudaoNoteLm/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"go.uber.org/zap"
)

// 字段名中文映射（key 全小写，匹配时忽略大小写）
var fieldLabelMap = map[string]string{
	"name":             "配置名称",
	"provider":         "服务商",
	"api_key":          "API Key",
	"apikey":           "API Key",
	"apiurl":           "API 地址",
	"api_url":          "API 地址",
	"model":            "模型名称",
	"dimensions":       "向量维度",
	"daily_quota":      "每日配额",
	"dailyquota":       "每日配额",
	"extra_config":     "扩展配置",
	"extraconfig":      "扩展配置",
	"enabled":          "启用状态",
	"email":            "邮箱",
	"password":         "密码",
	"nickname":         "昵称",
	"username":         "用户名",
	"code":             "验证码",
	"refresh_token":    "刷新令牌",
	"refreshtoken":     "刷新令牌",
	"access_token":     "访问令牌",
	"title":            "标题",
	"content":          "内容",
	"url":              "链接",
	"urls":             "链接列表",
	"markdown":         "正文内容",
	"type":             "类型",
	"items":            "列表项",
	"notebook_id":      "笔记本",
	"notebookid":       "笔记本",
	"nbid":             "笔记本",
	"source_id":        "知识源",
	"sourceid":         "知识源",
	"source_ids":       "知识源列表",
	"sourceids":        "知识源列表",
	"conversation_id":  "对话",
	"conversationid":   "对话",
	"message_id":       "消息",
	"messageid":        "消息",
	"task_id":          "任务",
	"taskid":           "任务",
	"query":            "搜索关键词",
	"rating":           "评价类型",
	"reason":           "评价原因",
	"limit":            "数量限制",
	"size":             "每页数量",
	"page":             "页码",
	"confirm_password": "确认密码",
	"confirmpassword":  "确认密码",
	"new_password":     "新密码",
	"newpassword":      "新密码",
	"captcha_id":       "验证码标识",
	"captcha_x":        "验证码位置",
	"prompt":           "提示词",
	"options":          "生成选项",
	"template":         "模板",
}

// 验证 tag 中文提示
var tagMessageMap = map[string]string{
	"required": "不能为空",
	"min":      "长度不足",
	"max":      "长度超出限制",
	"email":    "格式不正确",
	"oneof":    "值不合法",
	"len":      "长度不正确",
	"gt":       "值太小",
	"gte":      "值太小",
	"lt":       "值太大",
	"lte":      "值太大",
	"url":      "格式不正确，请输入有效的 URL",
	"uuid":     "格式不正确",
}

// BindError 请求参数绑定/校验错误统一出口：HTTP 200 + code=400 + 中文提示
func BindError(c *gin.Context, err error) {
	if err == nil {
		BadRequest(c, "请求参数错误")
		return
	}

	var validationErrors validator.ValidationErrors
	if errors.As(err, &validationErrors) && len(validationErrors) > 0 {
		msg := ParseValidationErrors(err)
		BadRequest(c, msg)
		return
	}

	logger.Warn("请求参数绑定失败", zap.Error(err))
	BadRequest(c, "请求体格式错误，请检查后重试")
}

// ParseValidationErrors 将 validator.ValidationErrors 转为友好的中文错误信息
// 返回格式如："配置名称不能为空；API Key 不能为空"
func ParseValidationErrors(err error) string {
	if err == nil {
		return "请求参数格式错误"
	}
	var validationErrors validator.ValidationErrors
	if !errors.As(err, &validationErrors) || len(validationErrors) == 0 {
		return "请求参数格式错误"
	}

	var msgs []string
	for _, fieldErr := range validationErrors {
		if fieldErr == nil {
			continue
		}
		// fieldErr.Field() 可能返回 "UserConfigRequest.Name" 这种带命名空间的格式
		// fieldErr.StructField() 返回 "Name"
		label := resolveFieldLabel(fieldErr)
		msg := buildFieldMessage(label, fieldErr)
		msgs = append(msgs, msg)
	}

	if len(msgs) == 0 {
		return "请求参数格式错误"
	}
	return strings.Join(msgs, "；")
}

// fieldLabelCompactMap 由 fieldLabelMap 生成的归一化映射：键去掉下划线/连字符并小写，
// 用于匹配 validator 返回的 Go 字段名（如 "CaptchaID"）与 JSON 名（如 "captcha_id"）不一致的情况。
var fieldLabelCompactMap = func() map[string]string {
	m := make(map[string]string, len(fieldLabelMap))
	normalize := strings.NewReplacer("_", "", "-", "")
	for k, v := range fieldLabelMap {
		m[normalize.Replace(strings.ToLower(k))] = v
	}
	return m
}()

// resolveFieldLabel 从 validator.FieldError 解析出中文字段标签
func resolveFieldLabel(fieldErr validator.FieldError) string {
	// 优先用 StructField()（不带命名空间），如 "Name"
	structField := fieldErr.StructField()
	lower := strings.ToLower(structField)

	if label, ok := fieldLabelMap[lower]; ok {
		return label
	}
	// 兼容 snake_case / 连字符 / Go 字段名（如 CaptchaID -> captchaid 命中 captcha_id 的归一化键）
	compact := strings.NewReplacer("_", "", "-", "").Replace(lower)
	if label, ok := fieldLabelCompactMap[compact]; ok {
		return label
	}
	// 未映射的英文字段统一回退为 "参数"，不暴露 Go struct 内部字段名
	return "参数"
}

// buildFieldMessage 根据验证 tag 构建错误提示
func buildFieldMessage(label string, fieldErr validator.FieldError) string {
	tag := fieldErr.Tag()

	switch tag {
	case "required":
		return fmt.Sprintf("%s不能为空", label)
	case "min":
		return fmt.Sprintf("%s长度至少为 %s 个字符", label, fieldErr.Param())
	case "max":
		return fmt.Sprintf("%s长度不能超过 %s 个字符", label, fieldErr.Param())
	case "email":
		return fmt.Sprintf("%s格式不正确", label)
	case "oneof":
		return fmt.Sprintf("%s的值不合法", label)
	case "url":
		return fmt.Sprintf("%s格式不正确，请输入有效的 URL", label)
	case "gt":
		return fmt.Sprintf("%s必须大于 %s", label, fieldErr.Param())
	case "gte":
		return fmt.Sprintf("%s必须大于等于 %s", label, fieldErr.Param())
	case "lt":
		return fmt.Sprintf("%s必须小于 %s", label, fieldErr.Param())
	case "lte":
		return fmt.Sprintf("%s必须小于等于 %s", label, fieldErr.Param())
	default:
		if msg, ok := tagMessageMap[tag]; ok {
			return fmt.Sprintf("%s%s", label, msg)
		}
		return fmt.Sprintf("%s格式不正确", label)
	}
}
