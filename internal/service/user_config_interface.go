package service

import "YoudaoNoteLm/internal/model/entity"

// UserConfigService 用户配置服务接口
type UserConfigService interface {
	// LLM 配置（独立表 user_llm_config，支持多条）
	ListLLMConfigs(userID uint) ([]*entity.UserLLMConfig, error)
	CreateLLMConfig(userID uint, config *entity.UserLLMConfig) error
	UpdateLLMConfig(userID uint, id uint, config *entity.UserLLMConfig) error
	DeleteLLMConfig(userID uint, id uint) error

	// 搜索配置
	ListSearchConfigs(userID uint) ([]*entity.UserConfig, error)
	CreateSearchConfig(userID uint, config *entity.UserConfig) error
	UpdateSearchConfig(id uint, config *entity.UserConfig) error
	DeleteSearchConfig(id uint) error

	// ASR 配置
	ListASRConfigs(userID uint) ([]*entity.UserConfig, error)
	CreateASRConfig(userID uint, config *entity.UserConfig) error
	UpdateASRConfig(id uint, config *entity.UserConfig) error
	DeleteASRConfig(id uint) error

	// Embedding 配置
	ListEmbeddingConfigs(userID uint) ([]*entity.UserConfig, error)
	CreateEmbeddingConfig(userID uint, config *entity.UserConfig) error
	UpdateEmbeddingConfig(id uint, config *entity.UserConfig) error
	DeleteEmbeddingConfig(id uint) error

	// Reranker 配置
	ListRerankerConfigs(userID uint) ([]*entity.UserConfig, error)
	CreateRerankerConfig(userID uint, config *entity.UserConfig) error
	UpdateRerankerConfig(id uint, config *entity.UserConfig) error
	DeleteRerankerConfig(id uint) error

	// 带归属校验的更新/删除（越权 403、不存在 404）
	UpdateSearchConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteSearchConfigForUser(userID uint, id uint) error
	UpdateASRConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteASRConfigForUser(userID uint, id uint) error
	UpdateEmbeddingConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteEmbeddingConfigForUser(userID uint, id uint) error
	UpdateRerankerConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteRerankerConfigForUser(userID uint, id uint) error

	// 获取当前生效的配置（用户配置 > 系统配置 > 默认值）
	GetActiveConfig(userID uint, configType string) (*entity.UserConfig, error)

	// TestConfig 测试配置连通性（保存前验证）
	TestConfig(configType string, config *entity.UserConfig) *HealthCheckResult
}
