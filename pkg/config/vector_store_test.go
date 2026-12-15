package config

import "testing"

func validConfig() *Config {
	return &Config{
		App: AppConfig{Name: "test", Port: 8080},
		Database: DatabaseConfig{
			MySQL: MySQLConfig{Host: "mysql", Port: 3306, Username: "user", Database: "db"},
			Redis: RedisConfig{Host: "redis", Port: 6379},
		},
		JWT: JWTConfig{Secret: "test"}, Log: LogConfig{Filename: "test.log"},
		Email:  EmailConfig{Host: "smtp", Port: 587, Username: "test", Password: "test"},
		Milvus: MilvusConfig{Host: "milvus", Port: 19530},
		External: ExternalConfig{
			MarkItDown: MarkItDownConfig{URL: "http://markitdown"},
			MinIO:      MinIOConfig{Endpoint: "minio:9000", AccessKey: "test", SecretKey: "test", Bucket: "test"},
		},
		Security: SecurityConfig{EncryptionKey: "12345678901234567890123456789012"},
	}
}

func TestVectorStoreConfigValidation(t *testing.T) {
	cfg := validConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default Milvus config: %v", err)
	}
	cfg.VectorStore = VectorStoreConfig{Backend: VectorStoreQdrant, Qdrant: QdrantConfig{Host: "qdrant", Port: 6334}}
	cfg.Milvus = MilvusConfig{}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Qdrant must not require Milvus: %v", err)
	}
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
	cfg.VectorStore.Backend = "unknown"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected unsupported backend error")
	}
}
