package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/viper"
)

var globalConfig *Config

// Load 加载配置文件
func Load(configPath string) (*Config, error) {
	v := viper.New()

	// 设置配置文件路径
	if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("./configs")
		v.AddConfigPath(".")
	}

	// 环境变量前缀
	v.SetEnvPrefix("CLOUDQUE")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// 读取配置文件
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	// 解析配置
	config := &Config{}
	if err := v.Unmarshal(config); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}

	// 从环境变量覆盖敏感配置
	if val := os.Getenv("MYSQL_PASSWORD"); val != "" {
		config.Database.MySQL.Password = val
	}
	if val := os.Getenv("REDIS_PASSWORD"); val != "" {
		config.Database.Redis.Password = val
	}
	if val := os.Getenv("JWT_SECRET"); val != "" {
		config.JWT.Secret = val
	}
	if val := os.Getenv("EMAIL_PASSWORD"); val != "" {
		config.Email.Password = val
	}
	if val := os.Getenv("MINIO_PUBLIC_ENDPOINT"); val != "" {
		config.External.MinIO.PublicEndpoint = val
	}
	if val := os.Getenv("MINIO_ENDPOINT"); val != "" {
		config.External.MinIO.Endpoint = val
	}
	if val := os.Getenv("ENCRYPTION_KEY"); val != "" {
		config.Security.EncryptionKey = val
	}
	if val := os.Getenv("MINIO_ACCESS_KEY"); val != "" {
		config.External.MinIO.AccessKey = val
	}
	if val := os.Getenv("MINIO_SECRET_KEY"); val != "" {
		config.External.MinIO.SecretKey = val
	}
	if val := os.Getenv("BOCHA_API_KEY"); val != "" {
		config.External.Bocha.APIKey = val
	}
	if val := os.Getenv("VECTOR_STORE_BACKEND"); val != "" {
		if val != VectorStoreQdrant {
			return nil, fmt.Errorf("配置校验失败: VECTOR_STORE_BACKEND 仅支持 qdrant，Milvus 后端已移除")
		}
		config.VectorStore.Backend = val
	}
	if val := os.Getenv("QDRANT_HOST"); val != "" {
		config.VectorStore.Qdrant.Host = val
	}
	if val := os.Getenv("QDRANT_PORT"); val != "" {
		port, err := strconv.Atoi(val)
		if err != nil {
			return nil, fmt.Errorf("QDRANT_PORT 无效: %w", err)
		}
		config.VectorStore.Qdrant.Port = port
	}
	if val := os.Getenv("QDRANT_USE_TLS"); val != "" {
		useTLS, err := strconv.ParseBool(val)
		if err != nil {
			return nil, fmt.Errorf("QDRANT_USE_TLS 无效: %w", err)
		}
		config.VectorStore.Qdrant.UseTLS = useTLS
	}
	if val := os.Getenv("QDRANT_API_KEY"); val != "" {
		config.VectorStore.Qdrant.APIKey = val
	}
	// 设置默认发件人地址
	if config.Email.From == "" {
		config.Email.From = config.Email.Username
	}

	// 校验所有必填配置项
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("配置校验失败: %w", err)
	}

	globalConfig = config
	return config, nil
}

// Get 获取全局配置
func Get() *Config {
	if globalConfig == nil {
		panic("配置未初始化，请先调用 Load() 加载配置")
	}
	return globalConfig
}

// SetForTest 测试专用：直接设置全局配置（跳过文件加载）
func SetForTest(cfg *Config) {
	globalConfig = cfg
}

// MustLoad 加载配置，失败时 panic
func MustLoad(configPath string) *Config {
	config, err := Load(configPath)
	if err != nil {
		panic(err)
	}
	return config
}
