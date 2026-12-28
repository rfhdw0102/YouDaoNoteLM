package user_config

import (
	"encoding/json"
	"strconv"
	"strings"

	"YoudaoNoteLm/internal/middleware"
	"YoudaoNoteLm/internal/model/dto/request"
	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/rag"
	"YoudaoNoteLm/internal/service"
	bizerrors "YoudaoNoteLm/pkg/errors"
	"YoudaoNoteLm/pkg/response"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

var logger *zap.Logger

func init() {
	logger = zap.L()
}

type Controller struct {
	configService    service.UserConfigService
	tokenBlacklist   service.TokenBlacklistService
	ingestionService rag.IngestionService
}

func NewController(configService service.UserConfigService, tokenBlacklist service.TokenBlacklistService, ingestionService rag.IngestionService) *Controller {
	return &Controller{configService: configService, tokenBlacklist: tokenBlacklist, ingestionService: ingestionService}
}

// ===== Config Health Check =====

// TestConfig 测试配置连通性（不保存，仅验证）
func (ctrl *Controller) TestConfig(c *gin.Context) {
	configType := c.Param("type")
	validTypes := map[string]bool{
		"llm": true, "search": true, "asr": true, "embedding": true, "reranker": true,
	}
	if !validTypes[configType] {
		response.BadRequest(c, "无效的配置类型")
		return
	}

	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Provider:    req.Provider,
		APIKey:      req.APIKey,
		APIURL:      req.APIURL,
		Model:       req.Model,
		Dimensions:  req.Dimensions,
		ExtraConfig: string(req.ExtraConfig),
	}

	result := ctrl.configService.TestConfig(configType, config)
	result.Message = bizerrors.SanitizeUserMessage(result.Message)
	if result.Message == "" {
		result.Message = "服务暂时不可用，请稍后重试"
	}
	result.Detail = sanitizeHealthResultDetail(result.Detail)
	if result.Healthy {
		response.SuccessWithMessage(c, result.Message, result)
	} else {
		response.ErrorWithData(c, bizerrors.CodeConfigTestFailed, result.Message, result)
	}
}

func sanitizeHealthResultDetail(detail string) string {
	trimmed := strings.TrimSpace(detail)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "请将向量维度修改为 ") {
		num := strings.TrimSpace(strings.TrimPrefix(trimmed, "请将向量维度修改为 "))
		if num != "" {
			if _, err := strconv.Atoi(num); err == nil {
				return trimmed
			}
		}
	}
	return bizerrors.SanitizeUserMessage(trimmed)
}

// validateBeforeSave 保存前验证配置连通性
// 如果验证失败，返回 false 并已写入响应；调用方应直接 return
func (ctrl *Controller) validateBeforeSave(c *gin.Context, configType string, config *entity.UserConfig) bool {
	result := ctrl.configService.TestConfig(configType, config)
	result.Message = bizerrors.SanitizeUserMessage(result.Message)
	if result.Message == "" {
		result.Message = "服务暂时不可用，请稍后重试"
	}
	result.Detail = sanitizeHealthResultDetail(result.Detail)
	if !result.Healthy {
		response.ErrorWithData(c, bizerrors.CodeConfigTestFailed,
			"配置验证失败："+result.Message, result)
		return false
	}
	return true
}

// ===== LLM Config =====

func (ctrl *Controller) ListLLMConfigs(c *gin.Context) {
	userID := middleware.GetUserID(c)
	configs, err := ctrl.configService.ListLLMConfigs(userID)
	if err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, configs)
}

func (ctrl *Controller) CreateLLMConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserLLMConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, Model: req.Model, Enabled: true,
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "llm", &entity.UserConfig{
		Provider: req.Provider, APIKey: req.APIKey, APIURL: req.APIURL, Model: req.Model,
	}) {
		return
	}

	if err := ctrl.configService.CreateLLMConfig(userID, config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) UpdateLLMConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserLLMConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, Model: req.Model,
	}

	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	} else {
		config.Enabled = true
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "llm", &entity.UserConfig{
		Provider: req.Provider, APIKey: req.APIKey, APIURL: req.APIURL, Model: req.Model,
	}) {
		return
	}

	if err := ctrl.configService.UpdateLLMConfig(userID, uint(id), config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) DeleteLLMConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	if err := ctrl.configService.DeleteLLMConfig(userID, uint(id)); err != nil {
		response.BizError(c, err)
		return
	}
	response.SuccessWithMessage(c, "删除成功", nil)
}

// ===== Search Config =====

func (ctrl *Controller) ListSearchConfigs(c *gin.Context) {
	userID := middleware.GetUserID(c)
	configs, err := ctrl.configService.ListSearchConfigs(userID)
	if err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, configs)
}

func (ctrl *Controller) CreateSearchConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, DailyQuota: req.DailyQuota,
		ExtraConfig: string(req.ExtraConfig), Enabled: true,
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "search", config) {
		return
	}

	if err := ctrl.configService.CreateSearchConfig(userID, config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) UpdateSearchConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, DailyQuota: req.DailyQuota,
		ExtraConfig: string(req.ExtraConfig),
	}

	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	} else {
		config.Enabled = true
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "search", config) {
		return
	}

	userID := middleware.GetUserID(c)
	if err := ctrl.configService.UpdateSearchConfigForUser(userID, uint(id), config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) DeleteSearchConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	userID := middleware.GetUserID(c)
	if err := ctrl.configService.DeleteSearchConfigForUser(userID, uint(id)); err != nil {
		response.BizError(c, err)
		return
	}
	response.SuccessWithMessage(c, "删除成功", nil)
}

// ===== ASR Config =====

func (ctrl *Controller) ListASRConfigs(c *gin.Context) {
	userID := middleware.GetUserID(c)
	configs, err := ctrl.configService.ListASRConfigs(userID)
	if err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, configs)
}

func (ctrl *Controller) CreateASRConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, ExtraConfig: string(req.ExtraConfig), Enabled: true,
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "asr", config) {
		return
	}

	if err := ctrl.configService.CreateASRConfig(userID, config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) UpdateASRConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, ExtraConfig: string(req.ExtraConfig),
	}

	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	} else {
		config.Enabled = true
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "asr", config) {
		return
	}

	userID := middleware.GetUserID(c)
	if err := ctrl.configService.UpdateASRConfigForUser(userID, uint(id), config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) DeleteASRConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	userID := middleware.GetUserID(c)
	if err := ctrl.configService.DeleteASRConfigForUser(userID, uint(id)); err != nil {
		response.BizError(c, err)
		return
	}
	response.SuccessWithMessage(c, "删除成功", nil)
}

// ===== Embedding Config =====

func (ctrl *Controller) ListEmbeddingConfigs(c *gin.Context) {
	userID := middleware.GetUserID(c)
	configs, err := ctrl.configService.ListEmbeddingConfigs(userID)
	if err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, configs)
}

// ===== Active Config =====

// GetActiveConfig 获取当前生效的配置
func (ctrl *Controller) GetActiveConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	configType := c.Param("type")

	// 验证配置类型
	validTypes := map[string]bool{
		"llm":       true,
		"search":    true,
		"asr":       true,
		"embedding": true,
	}
	if !validTypes[configType] {
		response.BadRequest(c, "无效的配置类型")
		return
	}

	config, err := ctrl.configService.GetActiveConfig(userID, configType)
	if err != nil {
		response.BizError(c, err)
		return
	}

	// 如果没有配置，返回空对象
	if config == nil {
		response.Success(c, gin.H{
			"config_type": configType,
			"active":      false,
			"message":     "未配置",
		})
		return
	}

	// 检查来源
	source := "user"
	if config.ExtraConfig != "" {
		var extra map[string]interface{}
		if json.Unmarshal([]byte(config.ExtraConfig), &extra) == nil {
			if s, ok := extra["source"].(string); ok {
				source = s
			}
		}
	}

	response.Success(c, gin.H{
		"config_type": config.ConfigType,
		"name":        config.Name,
		"provider":    config.Provider,
		"api_url":     config.APIURL,
		"model":       config.Model,
		"enabled":     config.Enabled,
		"source":      source, // user 或 system
		"active":      true,
	})
}

func (ctrl *Controller) CreateEmbeddingConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, Model: req.Model, Dimensions: req.Dimensions,
		ExtraConfig: string(req.ExtraConfig), Enabled: true,
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "embedding", config) {
		return
	}

	if err := ctrl.configService.CreateEmbeddingConfig(userID, config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) UpdateEmbeddingConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, Model: req.Model, Dimensions: req.Dimensions,
		ExtraConfig: string(req.ExtraConfig),
	}

	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	} else {
		config.Enabled = true
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "embedding", config) {
		return
	}

	userID := middleware.GetUserID(c)
	if err := ctrl.configService.UpdateEmbeddingConfigForUser(userID, uint(id), config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) DeleteEmbeddingConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	userID := middleware.GetUserID(c)
	if err := ctrl.configService.DeleteEmbeddingConfigForUser(userID, uint(id)); err != nil {
		response.BizError(c, err)
		return
	}
	response.SuccessWithMessage(c, "删除成功", nil)
}

// DeleteEmbeddingAndCollection 删除 Embedding 配置并清除用户的 Qdrant Collection
func (ctrl *Controller) DeleteEmbeddingAndCollection(c *gin.Context) {
	userID := middleware.GetUserID(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}

	// 1. 先校验归属并删除 Embedding 配置（越权/不存在时不得产生任何副作用）
	if err := ctrl.configService.DeleteEmbeddingConfigForUser(userID, uint(id)); err != nil {
		response.BizError(c, err)
		return
	}

	// 2. 归属校验通过后再删除用户的 Qdrant Collection
	if ctrl.ingestionService != nil {
		if err := ctrl.ingestionService.DropUserCollection(c.Request.Context(), userID); err != nil {
			// 记录错误但不阻止删除配置
			logger.Warn("删除用户 Qdrant Collection 失败",
				zap.Uint("user_id", userID),
				zap.Error(err),
			)
		}
	}

	response.SuccessWithMessage(c, "删除成功，知识库数据已清除", nil)
}

// ===== Reranker Config =====

func (ctrl *Controller) ListRerankerConfigs(c *gin.Context) {
	userID := middleware.GetUserID(c)
	configs, err := ctrl.configService.ListRerankerConfigs(userID)
	if err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, configs)
}

func (ctrl *Controller) CreateRerankerConfig(c *gin.Context) {
	userID := middleware.GetUserID(c)
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, Model: req.Model,
		ExtraConfig: string(req.ExtraConfig), Enabled: true,
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "reranker", config) {
		return
	}

	if err := ctrl.configService.CreateRerankerConfig(userID, config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) UpdateRerankerConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	var req request.UserConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	config := &entity.UserConfig{
		Name: req.Name, Provider: req.Provider, APIKey: req.APIKey,
		APIURL: req.APIURL, Model: req.Model,
		ExtraConfig: string(req.ExtraConfig),
	}

	if req.Enabled != nil {
		config.Enabled = *req.Enabled
	} else {
		config.Enabled = true
	}

	// 保存前验证连通性
	if !ctrl.validateBeforeSave(c, "reranker", config) {
		return
	}

	userID := middleware.GetUserID(c)
	if err := ctrl.configService.UpdateRerankerConfigForUser(userID, uint(id), config); err != nil {
		response.BizError(c, err)
		return
	}
	response.Success(c, config)
}

func (ctrl *Controller) DeleteRerankerConfig(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.BadRequest(c, "无效的配置ID")
		return
	}
	userID := middleware.GetUserID(c)
	if err := ctrl.configService.DeleteRerankerConfigForUser(userID, uint(id)); err != nil {
		response.BizError(c, err)
		return
	}
	response.SuccessWithMessage(c, "删除成功", nil)
}
