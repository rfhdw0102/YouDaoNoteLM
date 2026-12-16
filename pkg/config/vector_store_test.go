package config

import (
	"os"
	"path/filepath"
	"testing"
)

func validConfig() *Config {
	return &Config{
		App: AppConfig{Name: "test", Port: 8080},
		Database: DatabaseConfig{
			MySQL: MySQLConfig{Host: "mysql", Port: 3306, Username: "user", Database: "db"},
			Redis: RedisConfig{Host: "redis", Port: 6379},
		},
		JWT: JWTConfig{Secret: "test"}, Log: LogConfig{Filename: "test.log"},
		Email: EmailConfig{Host: "smtp", Port: 587, Username: "test", Password: "test"},
		External: ExternalConfig{
			MarkItDown: MarkItDownConfig{URL: "http://markitdown"},
			MinIO:      MinIOConfig{Endpoint: "minio:9000", AccessKey: "test", SecretKey: "test", Bucket: "test"},
		},
		Security: SecurityConfig{EncryptionKey: "12345678901234567890123456789012"},
	}
}

func TestDockerExampleInternalQdrantStartsWithoutAPIKey(t *testing.T) {
	for key, value := range map[string]string{
		"MYSQL_PASSWORD": "fictional", "REDIS_PASSWORD": "fictional", "JWT_SECRET": "fictional",
		"EMAIL_PASSWORD": "fictional", "ENCRYPTION_KEY": "12345678901234567890123456789012",
		"MINIO_ACCESS_KEY": "fictional", "MINIO_SECRET_KEY": "fictional",
		"QDRANT_API_KEY": "", "QDRANT_USE_TLS": "false",
	} {
		t.Setenv(key, value)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "configs", "docker_config.yaml.example"))
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Compose internal Qdrant config must start without API Key: %v", err)
	}
	if cfg.VectorStore.Qdrant.Host != "qdrant" || cfg.VectorStore.Qdrant.APIKey != "" {
		t.Fatalf("unexpected internal Qdrant config: %+v", cfg.VectorStore.Qdrant)
	}
	if cfg.VectorStore.Backend != "" && cfg.VectorStore.Backend != VectorStoreQdrant {
		t.Fatalf("example config must not select a non-Qdrant backend: %q", cfg.VectorStore.Backend)
	}
}

func TestVectorStoreConfigValidation(t *testing.T) {
	cfg := validConfig()
	cfg.VectorStore = VectorStoreConfig{Qdrant: QdrantConfig{Host: "qdrant", Port: 6334}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("empty backend defaults to Qdrant: %v", err)
	}
	cfg.VectorStore.Backend = VectorStoreQdrant
	if err := cfg.Validate(); err != nil {
		t.Fatalf("explicit qdrant backend: %v", err)
	}
	cfg.VectorStore.Backend = "milvus"
	if err := cfg.Validate(); err == nil {
		t.Fatal("milvus backend must be rejected now that it has been removed")
	}
	cfg.VectorStore.Backend = "unknown"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected unsupported backend error")
	}
	cfg.VectorStore.Backend = VectorStoreQdrant
	cfg.VectorStore.Qdrant.Host = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected missing Qdrant host error")
	}
	cfg.VectorStore.Qdrant.Host = "qdrant"
	cfg.VectorStore.Qdrant.APIKey = "fictional"
	if err := cfg.Validate(); err == nil {
		t.Fatal("remote API key without TLS must fail fast")
	}
	cfg.VectorStore.Qdrant.UseTLS = true
	if err := cfg.Validate(); err != nil {
		t.Fatalf("remote API key with TLS: %v", err)
	}
	cfg.VectorStore.Qdrant.Host = "127.0.0.1"
	cfg.VectorStore.Qdrant.UseTLS = false
	if err := cfg.Validate(); err != nil {
		t.Fatalf("loopback API key may use local plaintext: %v", err)
	}
	cfg.VectorStore.Qdrant.Host = "localhost"
	cfg.VectorStore.Qdrant.Port = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected missing Qdrant port error")
	}
}
