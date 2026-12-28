package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/service/external"
	"YoudaoNoteLm/internal/service/external/asr"
	"YoudaoNoteLm/internal/service/external/embedding"
	"YoudaoNoteLm/internal/service/external/reranker"
	"YoudaoNoteLm/internal/service/external/search"
	bizerrors "YoudaoNoteLm/pkg/errors"
	"YoudaoNoteLm/pkg/logger"

	"go.uber.org/zap"
)

// HealthCheckResult 健康检查结果
type HealthCheckResult struct {
	Healthy   bool   `json:"healthy"`          // 是否健康
	Message   string `json:"message"`          // 结果描述
	LatencyMs int64  `json:"latency_ms"`       // 检查耗时（毫秒）
	Detail    string `json:"detail,omitempty"` // 详细信息（仅放安全的下一步操作建议）
}

// ConfigHealthChecker 配置健康检查器
type ConfigHealthChecker struct {
	registry *external.Registry
}

// NewConfigHealthChecker 创建配置健康检查器
func NewConfigHealthChecker() *ConfigHealthChecker {
	return &ConfigHealthChecker{
		registry: external.GetGlobalRegistry(),
	}
}

// TestConfig 测试配置连通性
// configType: "llm", "search", "asr", "embedding", "reranker"
func (h *ConfigHealthChecker) TestConfig(configType string, config *entity.UserConfig) *HealthCheckResult {
	start := time.Now()

	var result *HealthCheckResult

	switch configType {
	case "llm":
		result = h.testLLM(config)
	case "search":
		result = h.testSearch(config)
	case "asr":
		result = h.testASR(config)
	case "embedding":
		result = h.testEmbedding(config)
	case "reranker":
		result = h.testReranker(config)
	default:
		result = &HealthCheckResult{
			Healthy: false,
			Message: fmt.Sprintf("不支持的配置类型: %s", sanitizeTypeLabel(configType)),
		}
	}

	result.Message = bizerrors.SanitizeUserMessage(result.Message)
	if result.Message == "" {
		result.Message = "服务暂时不可用，请稍后重试"
	}
	result.Detail = sanitizeHealthDetail(result.Detail)
	result.LatencyMs = time.Since(start).Milliseconds()
	return result
}

// sanitizeTypeLabel 过滤配置类型回显中的特殊字符
func sanitizeTypeLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 32 {
		s = s[:32]
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sanitizeHealthDetail 确保 detail 只包含安全的下一步操作建议（绝不回显 URL、上游 body、Key 或英文技术错误）
func sanitizeHealthDetail(detail string) string {
	trimmed := strings.TrimSpace(detail)
	if trimmed == "" {
		return ""
	}
	// 允许的格式示例："请将向量维度修改为 1536"
	if strings.HasPrefix(trimmed, "请将向量维度修改为 ") {
		numPart := strings.TrimSpace(strings.TrimPrefix(trimmed, "请将向量维度修改为 "))
		allDigits := numPart != ""
		for _, r := range numPart {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return trimmed
		}
	}
	return bizerrors.SanitizeUserMessage(trimmed)
}

// buildUpstreamCheckError 通过 StatusInfo 构造带真实状态码与响应体的 UpstreamError 供 Classify 使用
func buildUpstreamCheckError(serviceName string, statusCode int, body []byte) error {
	return external.NewUpstreamError(serviceName, statusCode, body)
}

// resultFromClassifiedError 将分类后的错误转换为健康检查结果（Detail 不泄漏原始错误）
func resultFromClassifiedError(ce bizerrors.ClassifiedError, allowTransientRateLimit bool) *HealthCheckResult {
	if ce.Kind == bizerrors.KindRateLimit && allowTransientRateLimit {
		return &HealthCheckResult{
			Healthy: true,
			Message: "配置可连通，但当前触发服务商限流，请稍后重试",
			Detail:  "",
		}
	}
	res := &HealthCheckResult{
		Healthy: false,
		Message: ce.Message,
		Detail:  "",
	}
	switch ce.Kind {
	case bizerrors.KindAuth:
		// 保留「API Key」引导语义便于用户理解，同时保留「认证失败」分类文案
		res.Message = ce.Message
	case bizerrors.KindTimeout:
		res.Detail = "请检查 API 地址是否正确或网络是否可达"
	case bizerrors.KindModelNotFound:
		res.Detail = "请前往「设置」核对模型名称是否已开通"
	case bizerrors.KindConflict, bizerrors.KindNotFound:
		res.Detail = "请检查配置参数是否正确"
	}
	return res
}

// testLLM 测试 LLM 配置
// 策略：调用 /models 端点验证 API Key（不调用模型，快速）
func (h *ConfigHealthChecker) testLLM(config *entity.UserConfig) *HealthCheckResult {
	if config == nil {
		return &HealthCheckResult{Healthy: false, Message: "配置不能为空"}
	}
	if config.Provider == "anthropic" {
		return h.testLLMAnthropic(config)
	}
	return h.testLLMOpenAICompatible(config)
}

// testLLMOpenAICompatible 测试 [OI] 兼容的 LLM 服务
// 使用 GET /models 端点，只需验证 API Key，不调用模型推理
func (h *ConfigHealthChecker) testLLMOpenAICompatible(config *entity.UserConfig) *HealthCheckResult {
	apiURL := h.resolveAPIURL(config.Provider, config.APIURL)
	if apiURL == "" {
		return &HealthCheckResult{Healthy: false, Message: "API 地址为空"}
	}
	if config.APIKey == "" {
		return &HealthCheckResult{Healthy: false, Message: "API Key 为空"}
	}

	// 用 /models 端点验证，比 /chat/completions 快得多
	url := strings.TrimRight(apiURL, "/") + "/models"

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return &HealthCheckResult{Healthy: false, Message: "API 地址格式不正确"}
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req = req.WithContext(ctx)

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return &HealthCheckResult{Healthy: false, Message: "服务响应超时，请稍后重试", Detail: "请检查 API 地址是否正确或网络是否可达"}
		}
		ce := bizerrors.Classify(err)
		return resultFromClassifiedError(ce, true)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Warn("关闭 HTTP 响应体失败", zap.Error(closeErr))
		}
	}()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if readErr != nil {
		return &HealthCheckResult{Healthy: false, Message: "服务暂时不可用，请稍后重试"}
	}

	// 非 2xx 且非回退可达性场景时优先按 Classify 精确分类（欠费 401/400/429、Key 无效 401、限流 429、模型 404、5xx）
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 404/405 在 /models 不支持时尝试回退可达性检查
		if resp.StatusCode == 404 || resp.StatusCode == 405 {
			lowerBody := strings.ToLower(string(respBody))
			modelMissing := strings.Contains(lowerBody, "model_not_found") || strings.Contains(lowerBody, "model not found") ||
				(strings.Contains(lowerBody, "model") && strings.Contains(lowerBody, "does not exist"))
			if !containsQuotaSignal(respBody) && !modelMissing {
				return h.fallbackReachabilityCheck(apiURL)
			}
		}
		ce := bizerrors.Classify(buildUpstreamCheckError("llm", resp.StatusCode, respBody))
		return resultFromClassifiedError(ce, true)
	}

	// 检查是否返回了模型列表
	var modelsResp struct {
		Data []interface{} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &modelsResp); err == nil && modelsResp.Data != nil {
		// 成功获取模型列表
		msg := fmt.Sprintf("API 连通正常，共 %d 个可用模型", len(modelsResp.Data))
		if config.Model != "" {
			// 检查配置的模型是否在列表中
			modelFound := false
			for _, m := range modelsResp.Data {
				if modelMap, ok := m.(map[string]interface{}); ok {
					if id, ok := modelMap["id"].(string); ok && id == config.Model {
						modelFound = true
						break
					}
				}
			}
			if modelFound {
				msg = fmt.Sprintf("API 连通正常，模型 %s 可用", config.Model)
			} else {
				return &HealthCheckResult{
					Healthy: false,
					Message: fmt.Sprintf("API 连通正常，但模型 %s 不存在或未开通", config.Model),
					Detail:  "请前往「设置」核对模型名称是否已开通",
				}
			}
		}
		return &HealthCheckResult{Healthy: true, Message: msg}
	}

	return &HealthCheckResult{Healthy: true, Message: "API 连通正常"}
}

func containsQuotaSignal(body []byte) bool {
	s := strings.ToLower(string(body))
	return strings.Contains(s, "overdue") || strings.Contains(s, "quota") || strings.Contains(s, "arrearage") || strings.Contains(s, "good standing")
}

// fallbackReachabilityCheck 回退的可达性检查
func (h *ConfigHealthChecker) fallbackReachabilityCheck(apiURL string) *HealthCheckResult {
	if err := checkHTTPReachable(apiURL, 3*time.Second); err != nil {
		ce := bizerrors.Classify(err)
		res := resultFromClassifiedError(ce, true)
		if res.Message == "服务暂时不可用，请稍后重试" {
			res.Message = "API 地址不可达，请检查 API 地址与网络连接"
		}
		return res
	}
	return &HealthCheckResult{Healthy: true, Message: "API 地址可达（无法验证 API Key）"}
}

// testLLMAnthropic 测试 Anthropic Claude 服务
// Anthropic 没有 /models 端点，使用轻量级检查
func (h *ConfigHealthChecker) testLLMAnthropic(config *entity.UserConfig) *HealthCheckResult {
	apiURL := config.APIURL
	if apiURL == "" {
		apiURL = "https://api.anthropic.com"
	}
	if config.APIKey == "" {
		return &HealthCheckResult{Healthy: false, Message: "API Key 为空"}
	}

	// Anthropic 没有公开的 /models 端点，直接检查 API 格式和可达性
	url := strings.TrimRight(apiURL, "/") + "/v1/messages"

	// 发送一个故意缺字段的请求，验证 API Key 和端点
	// Anthropic 会返回 400（参数错误）表示 Key 正确，401 表示 Key 错误
	reqBody := map[string]interface{}{
		"model":      "test",
		"max_tokens": 1,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return &HealthCheckResult{Healthy: false, Message: "序列化请求体失败"}
	}
	req, err := http.NewRequest("POST", url, strings.NewReader(string(body)))
	if err != nil {
		return &HealthCheckResult{Healthy: false, Message: "API 地址格式不正确"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", config.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req = req.WithContext(ctx)

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return &HealthCheckResult{Healthy: false, Message: "服务响应超时，请稍后重试"}
		}
		ce := bizerrors.Classify(err)
		return resultFromClassifiedError(ce, true)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Warn("关闭 HTTP 响应体失败", zap.Error(closeErr))
		}
	}()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	if resp.StatusCode == 400 {
		// 400 可能是参数错误（Key 正确），也可能是欠费/额度不足，必须先判欠费
		ce := bizerrors.Classify(buildUpstreamCheckError("anthropic", resp.StatusCode, respBody))
		if ce.Kind == bizerrors.KindQuota || ce.Kind == bizerrors.KindAuth || ce.Kind == bizerrors.KindModelNotFound {
			return resultFromClassifiedError(ce, true)
		}
		return &HealthCheckResult{
			Healthy: true,
			Message: "Claude API 连通正常，API Key 有效",
		}
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return &HealthCheckResult{Healthy: true, Message: "Claude API 连通正常"}
	}

	ce := bizerrors.Classify(buildUpstreamCheckError("anthropic", resp.StatusCode, respBody))
	return resultFromClassifiedError(ce, true)
}

// testSearch 测试搜索配置
// 策略：发起真实的测试搜索请求验证配置有效性
func (h *ConfigHealthChecker) testSearch(config *entity.UserConfig) *HealthCheckResult {
	if config == nil {
		return &HealthCheckResult{Healthy: false, Message: "配置不能为空"}
	}
	sc := external.NewServiceConfigFromEntity(
		config.Provider, config.APIURL, config.APIKey, config.Model, config.ExtraConfig)

	// 通过 Registry 创建搜索引擎实例
	engineInterface, err := h.registry.Create("search", config.Provider, sc)
	if err != nil {
		ce := bizerrors.Classify(err)
		msg := "搜索配置格式错误，请检查服务商与 API 地址"
		if ce.Kind != bizerrors.KindUnknown {
			msg = ce.Message
		}
		return &HealthCheckResult{
			Healthy: false,
			Message: msg,
		}
	}

	// 类型断言为 SearchEngine
	engine, ok := engineInterface.(search.SearchEngine)
	if !ok {
		return &HealthCheckResult{
			Healthy: false,
			Message: "搜索引擎类型不支持",
		}
	}

	// 发起真实的测试搜索请求
	_, err = engine.Search("test connectivity", 1)
	if err != nil {
		ce := bizerrors.Classify(err)
		return resultFromClassifiedError(ce, true)
	}

	return &HealthCheckResult{
		Healthy: true,
		Message: fmt.Sprintf("搜索 API 连通正常（%s）", sanitizeTypeLabel(config.Provider)),
	}
}

// testASR 测试 ASR 配置
// 策略：验证配置格式 + 验证 API 凭证有效性
func (h *ConfigHealthChecker) testASR(config *entity.UserConfig) *HealthCheckResult {
	if config == nil || config.Provider == "" {
		return &HealthCheckResult{Healthy: false, Message: "服务商为空"}
	}

	sc := external.NewServiceConfigFromEntity(
		config.Provider, config.APIURL, config.APIKey, config.Model, config.ExtraConfig)
	_, err := h.registry.Create("asr", config.Provider, sc)
	if err != nil {
		ce := bizerrors.Classify(err)
		msg := "ASR 配置格式错误，请检查必填参数"
		if ce.Kind != bizerrors.KindUnknown {
			msg = ce.Message
		}
		return &HealthCheckResult{
			Healthy: false,
			Message: msg,
		}
	}

	// Whisper 类型：使用 /models 端点验证 API Key
	if config.Provider == "whisper" || config.Provider == "openai" {
		apiURL := config.APIURL
		if apiURL == "" {
			apiURL = "https://api.openai.com/v1"
		}
		if config.APIKey == "" {
			return &HealthCheckResult{Healthy: false, Message: "API Key 为空"}
		}

		url := strings.TrimRight(apiURL, "/") + "/models"
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return &HealthCheckResult{Healthy: false, Message: "API 地址格式不正确"}
		}
		req.Header.Set("Authorization", "Bearer "+config.APIKey)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req = req.WithContext(ctx)

		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			ce := bizerrors.Classify(err)
			if ce.Kind == bizerrors.KindUnknown {
				return &HealthCheckResult{Healthy: false, Message: "连接失败，请检查 API 地址是否正确"}
			}
			return resultFromClassifiedError(ce, true)
		}
		defer func() {
			if closeErr := resp.Body.Close(); closeErr != nil {
				logger.Warn("关闭 HTTP 响应体失败", zap.Error(closeErr))
			}
		}()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return &HealthCheckResult{Healthy: true, Message: "ASR API 连通正常，API Key 有效"}
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		ce := bizerrors.Classify(buildUpstreamCheckError("asr", resp.StatusCode, respBody))
		return resultFromClassifiedError(ce, true)
	}

	// 阿里云 NLS：验证 AccessKey 凭证
	if config.Provider == "aliyun_nls" {
		// 解析 extra_config
		var extraConfig map[string]interface{}
		if config.ExtraConfig != "" {
			if err := json.Unmarshal([]byte(config.ExtraConfig), &extraConfig); err != nil {
				return &HealthCheckResult{
					Healthy: false,
					Message: "阿里云 ASR 扩展配置格式错误，请检查 JSON 格式",
				}
			}
		}

		accessKeyID := config.APIKey
		if v, ok := extraConfig["access_key_id"].(string); ok && v != "" {
			accessKeyID = v
		}
		accessKeySecret, _ := extraConfig["access_key_secret"].(string)
		appKey, _ := extraConfig["app_key"].(string)

		if accessKeyID == "" || accessKeySecret == "" || appKey == "" {
			return &HealthCheckResult{
				Healthy: false,
				Message: "阿里云 ASR 配置不完整，access_key_id、access_key_secret、app_key 均为必填",
			}
		}

		// 创建 SDK 客户端，验证凭证格式（构造失败返回 nil）
		client := asr.NewAliyunNLSASRService(accessKeyID, accessKeySecret, appKey)
		if client == nil {
			return &HealthCheckResult{
				Healthy: false,
				Message: "创建阿里云 ASR 客户端失败，请检查 AccessKey 凭证格式",
			}
		}

		// 真实验证凭证：发送轻量请求到阿里云触发鉴权
		if err := asr.ValidateAliyunCredentials(client); err != nil {
			logger.Warn("阿里云 ASR 凭证验证失败", zap.Error(err))
			ce := bizerrors.Classify(err)
			if ce.Kind != bizerrors.KindUnknown {
				return resultFromClassifiedError(ce, true)
			}
			return &HealthCheckResult{
				Healthy: false,
				Message: bizerrors.SanitizeUserMessage(err.Error()),
			}
		}

		return &HealthCheckResult{
			Healthy: true,
			Message: "阿里云 ASR 配置验证通过，AccessKey 凭证有效",
		}
	}

	// 其他 ASR 服务：仅验证配置格式（未实现真实连通性检查，不轻易放行）
	return &HealthCheckResult{
		Healthy: false,
		Message: fmt.Sprintf("ASR 服务商 %s 暂不支持测试连接", sanitizeTypeLabel(config.Provider)),
	}
}

// testEmbedding 测试 Embedding 配置
// 策略：先对 APIURL 发轻量 HTTP POST /embeddings 预检获得精确状态码与错误码，再验证向量维度
func (h *ConfigHealthChecker) testEmbedding(config *entity.UserConfig) *HealthCheckResult {
	if config == nil {
		return &HealthCheckResult{Healthy: false, Message: "配置不能为空"}
	}
	apiURL := h.resolveAPIURL(config.Provider, config.APIURL)
	if apiURL == "" {
		return &HealthCheckResult{Healthy: false, Message: "API 地址为空"}
	}
	if config.APIKey == "" {
		return &HealthCheckResult{Healthy: false, Message: "API Key 为空"}
	}
	if config.Model == "" {
		return &HealthCheckResult{Healthy: false, Message: "模型名称未配置"}
	}

	// 获取配置的维度
	configuredDimensions := 0
	if config.Dimensions != nil && *config.Dimensions > 0 {
		configuredDimensions = *config.Dimensions
	}

	// 火山引擎 Ark multi_modal 接口路径不同，非 Ark 的 [OI] 兼容接口先做 HTTP 预检以获取精确 HTTP 状态码与上游错误码
	if config.Provider != "volcengine" && config.Provider != "doubao" {
		endpoint := strings.TrimRight(apiURL, "/") + "/embeddings"
		payload := map[string]interface{}{
			"model":           config.Model,
			"input":           []string{"connectivity test"},
			"encoding_format": "float",
		}
		if configuredDimensions > 0 {
			payload["dimensions"] = configuredDimensions
		}
		bodyBytes, marshalErr := json.Marshal(payload)
		if marshalErr == nil {
			preflightRes, preflightVector := h.preflightEmbeddingHTTP(endpoint, config.APIKey, bodyBytes)
			if preflightRes != nil {
				return preflightRes
			}
			if len(preflightVector) > 0 {
				actualDimensions := len(preflightVector)
				return h.checkEmbeddingDimensionAndSummary(config, configuredDimensions, actualDimensions)
			}
		}
	}

	// 根据 provider 类型创建 embedding 服务（Ark 或预检降级路径）
	embedService, err := h.createEmbeddingService(config)
	if err != nil {
		logger.Warn("创建 Embedding 服务失败", zap.Error(err))
		ce := bizerrors.Classify(err)
		msg := ce.Message
		if ce.Kind == bizerrors.KindUnknown {
			msg = "创建 Embedding 服务失败，请检查配置参数"
		}
		return &HealthCheckResult{
			Healthy: false,
			Message: msg,
		}
	}

	// 实际调用 embedding API，发送测试文本
	testText := "Hello, this is a connectivity test."
	vector, err := embedService.Embed(testText)
	if err != nil {
		logger.Warn("Embedding 测试调用失败", zap.Error(err))
		return h.classifyEmbeddingError(err)
	}

	actualDimensions := len(vector)
	return h.checkEmbeddingDimensionAndSummary(config, configuredDimensions, actualDimensions)
}

func (h *ConfigHealthChecker) checkEmbeddingDimensionAndSummary(config *entity.UserConfig, configuredDimensions, actualDimensions int) *HealthCheckResult {
	if configuredDimensions > 0 && actualDimensions != configuredDimensions {
		return &HealthCheckResult{
			Healthy: false,
			Message: fmt.Sprintf("向量维度不匹配: 配置 %d 维, 模型返回 %d 维", configuredDimensions, actualDimensions),
			Detail:  fmt.Sprintf("请将向量维度修改为 %d", actualDimensions),
		}
	}
	msg := fmt.Sprintf("Embedding API 连通正常（模型: %s, 维度: %d）", config.Model, actualDimensions)
	return &HealthCheckResult{Healthy: true, Message: msg}
}

// preflightEmbeddingHTTP 直接对 APIURL + /embeddings 发轻量 POST，获取精确状态码与响应体做 Classify 分类。
// 返回 (非 nil 的结果表示测试已结束；nil + vector 表示预检成功可直接检查维度；nil + nil 表示需降级到 SDK 路径)
func (h *ConfigHealthChecker) preflightEmbeddingHTTP(endpoint, apiKey string, body []byte) (*HealthCheckResult, []float64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return &HealthCheckResult{Healthy: false, Message: "API 地址格式不正确"}, nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		logger.Warn("Embedding 预检请求失败", zap.Error(err))
		ce := bizerrors.Classify(err)
		if ce.Kind == bizerrors.KindUnknown {
			return &HealthCheckResult{Healthy: false, Message: "服务暂时不可用，请稍后重试"}, nil
		}
		return resultFromClassifiedError(ce, true), nil
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Warn("关闭 HTTP 响应体失败", zap.Error(closeErr))
		}
	}()

	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if readErr != nil {
		return &HealthCheckResult{Healthy: false, Message: "服务暂时不可用，请稍后重试"}, nil
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		vector, ok := parseFirstEmbeddingVector(respBody)
		if ok {
			return nil, vector
		}
		// 非标准 200 body（例如自定义兼容网关回包结构不同）→ 交给 SDK Embed 再确认一次
		return nil, nil
	}

	logger.Warn("Embedding 预检返回非 2xx",
		zap.Int("status", resp.StatusCode),
		zap.String("body", string(respBody)),
	)
	ce := bizerrors.Classify(buildUpstreamCheckError("embedding", resp.StatusCode, respBody))
	res := resultFromClassifiedError(ce, true)

	// 欠费/quota 即使返回 429 也必须 Healthy=false（Classify 已将欠费排在限流之前）
	if ce.Kind == bizerrors.KindDimension {
		dimsList := parseSupportedDimensions(string(respBody))
		if dimsList != "" {
			res.Message = fmt.Sprintf("向量维度错误，该向量模型支持 %s 维度，请更改后重试", dimsList)
			res.Detail = ""
		} else {
			res.Message = "向量维度配置错误，请检查 Embedding 维度配置"
			res.Detail = ""
		}
	}
	// 模型不存在时给出更贴近配置的提示
	if ce.Kind == bizerrors.KindModelNotFound {
		res.Message = "配置的模型不存在或未开通，请前往「设置」检查模型名称"
	}
	return res, nil
}

func parseFirstEmbeddingVector(body []byte) ([]float64, bool) {
	var parsed struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, false
	}
	vec := parsed.Data[0].Embedding
	if vec == nil {
		vec = []float64{}
	}
	return vec, true
}

func (h *ConfigHealthChecker) classifyEmbeddingError(err error) *HealthCheckResult {
	ce := bizerrors.Classify(err)
	if ce.Kind == bizerrors.KindRateLimit {
		return resultFromClassifiedError(ce, true)
	}
	if ce.Kind == bizerrors.KindDimension || strings.Contains(strings.ToLower(err.Error()), "dimension") {
		errMsg := err.Error()
		supportedDims := parseSupportedDimensions(errMsg)
		if supportedDims != "" {
			return &HealthCheckResult{
				Healthy: false,
				Message: fmt.Sprintf("向量维度错误，该向量模型支持 %s 维度，请更改后重试", supportedDims),
			}
		}
		return &HealthCheckResult{
			Healthy: false,
			Message: "向量维度配置错误，请检查 Embedding 维度配置",
		}
	}
	return resultFromClassifiedError(ce, true)
}

// testReranker 测试 Reranker 配置
// 策略：实际调用 reranker API，验证 API Key 有效性
func (h *ConfigHealthChecker) testReranker(config *entity.UserConfig) *HealthCheckResult {
	if config == nil || config.Provider == "" {
		return &HealthCheckResult{Healthy: false, Message: "服务商为空"}
	}
	if config.APIKey == "" {
		return &HealthCheckResult{Healthy: false, Message: "API Key 为空"}
	}

	sc := external.NewServiceConfigFromEntity(
		config.Provider, config.APIURL, config.APIKey, config.Model, config.ExtraConfig)

	// 通过 Registry 创建 Reranker 服务实例
	svcInterface, err := h.registry.Create("reranker", config.Provider, sc)
	if err != nil {
		logger.Warn("创建 Reranker 服务失败", zap.Error(err))
		ce := bizerrors.Classify(err)
		msg := ce.Message
		if ce.Kind == bizerrors.KindUnknown {
			msg = "Reranker 配置格式错误，请检查必填参数"
		}
		return &HealthCheckResult{
			Healthy: false,
			Message: msg,
		}
	}

	// 类型断言为 RerankerService
	rerankerSvc, ok := svcInterface.(reranker.RerankerService)
	if !ok {
		return &HealthCheckResult{
			Healthy: false,
			Message: "Reranker 服务类型不支持",
		}
	}

	// 发起真实的测试请求
	testQuery := "test connectivity"
	testDocs := []string{"This is a test document.", "Another test document."}
	_, err = rerankerSvc.Rerank(testQuery, testDocs, 2)
	if err != nil {
		logger.Warn("Reranker 测试调用失败", zap.Error(err))
		ce := bizerrors.Classify(err)
		return resultFromClassifiedError(ce, true)
	}

	return &HealthCheckResult{
		Healthy: true,
		Message: fmt.Sprintf("Reranker API 连通正常（%s）", sanitizeTypeLabel(config.Provider)),
	}
}

// parseSupportedDimensions 从错误信息中解析支持的维度列表
// 示例输入: "its value should be in [64, 128, 256, 512, 768, 1024, 1536, 2048, 3072]"
// 示例输出: "64、128、256、512、768、1024、1536、2048、3072"
func parseSupportedDimensions(errMsg string) string {
	// 查找 [ 和 ] 之间的内容
	start := strings.Index(errMsg, "[")
	end := strings.Index(errMsg, "]")
	if start == -1 || end == -1 || end <= start {
		return ""
	}
	dimsStr := errMsg[start+1 : end]
	if dimsStr == "" {
		return ""
	}
	// 仅允许数字、逗号与空格，避免注入其他错误文本
	for _, r := range dimsStr {
		if (r < '0' || r > '9') && r != ',' && r != ' ' {
			return ""
		}
	}
	// 将逗号替换为顿号，去除空格
	dims := strings.ReplaceAll(dimsStr, ",", "、")
	dims = strings.ReplaceAll(dims, " ", "")
	return dims
}

// createEmbeddingService 根据配置创建 embedding 服务实例
func (h *ConfigHealthChecker) createEmbeddingService(config *entity.UserConfig) (embedding.EmbeddingService, error) {
	dimensions := 2048 // 默认维度
	if config.Dimensions != nil && *config.Dimensions > 0 {
		dimensions = *config.Dimensions
	}

	apiURL := h.resolveAPIURL(config.Provider, config.APIURL)

	// 火山引擎使用 Ark 原生接口
	if config.Provider == "volcengine" || config.Provider == "doubao" {
		return embedding.NewArkEmbeddingService(config.APIKey, config.Model, "multi_modal_api", apiURL, dimensions)
	}

	// 其他 provider 使用 [OI] 兼容接口
	return embedding.NewOpenAIEmbeddingService(config.APIKey, config.Model, apiURL, dimensions)
}

// resolveAPIURL 解析 API URL（provider 默认值）
func (h *ConfigHealthChecker) resolveAPIURL(provider, apiURL string) string {
	if apiURL != "" {
		return apiURL
	}
	defaults := map[string]string{
		"openai":     "https://api.openai.com/v1",
		"anthropic":  "https://api.anthropic.com",
		"deepseek":   "https://api.deepseek.com/v1",
		"doubao":     "https://ark.cn-beijing.volces.com/api/v3",
		"zhipu":      "https://open.bigmodel.cn/api/paas/v4",
		"qwen":       "https://dashscope.aliyuncs.com/compatible-mode/v1",
		"baichuan":   "https://api.baichuan-ai.com/v1",
		"moonshot":   "https://api.moonshot.cn/v1",
		"minimax":    "https://api.minimax.chat/v1",
		"volcengine": "https://ark.cn-beijing.volces.com/api/v3",
	}
	if url, ok := defaults[provider]; ok {
		return url
	}
	return ""
}

// checkHTTPReachable 检查 HTTP 地址是否可达
func checkHTTPReachable(url string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}
	req = req.WithContext(ctx)

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return context.DeadlineExceeded
		}
		return checkTCPReachable(url, timeout)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			logger.Warn("关闭 HTTP 响应体失败", zap.Error(closeErr))
		}
	}()
	return nil
}

// checkTCPReachable 检查 TCP 地址是否可达（保留供内部复用）
func checkTCPReachable(rawURL string, timeout time.Duration) error {
	host := rawURL
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimPrefix(host, "https://")
	if idx := strings.Index(host, "/"); idx != -1 {
		host = host[:idx]
	}
	if !strings.Contains(host, ":") {
		if strings.HasPrefix(rawURL, "https://") {
			host += ":443"
		} else {
			host += ":80"
		}
	}

	conn, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return fmt.Errorf("TCP 连接失败: %w", err)
	}
	if closeErr := conn.Close(); closeErr != nil {
		logger.Warn("关闭 TCP 连接失败", zap.Error(closeErr))
	}
	return nil
}
