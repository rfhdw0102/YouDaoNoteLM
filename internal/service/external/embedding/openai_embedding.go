// internal/service/external/embedding/openai_embedding.go
package embedding

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"YoudaoNoteLm/internal/service/external"
	einoOpenai "github.com/cloudwego/eino-ext/components/embedding/openai"
	"github.com/cloudwego/eino/components/embedding"
)

// OpenAIEmbeddingService 基于 Eino openai 组件的 Embedding 服务
// 支持 OpenAI 及其兼容接口（千问、智谱等）
type OpenAIEmbeddingService struct {
	embedder embedding.Embedder
}

// NewOpenAIEmbeddingService 创建 OpenAI 兼容 Embedding 服务
// apiKey: API Key
// model: 模型名称（如 text-embedding-3-small、text-embedding-v3）
// baseURL: API 地址（如 https://dashscope.aliyuncs.com/compatible-mode/v1）
// dimensions: 向量维度
func NewOpenAIEmbeddingService(apiKey, model, baseURL string, dimensions int) (*OpenAIEmbeddingService, error) {
	if model == "" {
		return nil, fmt.Errorf("Embedding 模型名称未配置")
	}
	if baseURL == "" {
		return nil, fmt.Errorf("API 地址未配置")
	}
	if dimensions <= 0 {
		return nil, fmt.Errorf("向量维度必须是正整数")
	}

	conf := &einoOpenai.EmbeddingConfig{
		APIKey:     apiKey,
		Model:      model,
		BaseURL:    baseURL,
		Dimensions: &dimensions,
	}

	embedder, err := einoOpenai.NewEmbedder(context.Background(), conf)
	if err != nil {
		return nil, fmt.Errorf("创建 OpenAI Embedder 失败: %w", err)
	}

	return &OpenAIEmbeddingService{embedder: embedder}, nil
}

func (s *OpenAIEmbeddingService) Name() string {
	return "openai"
}

func (s *OpenAIEmbeddingService) Embed(text string) ([]float64, error) {
	results, err := s.embedder.EmbedStrings(context.Background(), []string{text})
	if err != nil {
		return nil, wrapEmbeddingUpstreamError("embedding", err)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("Embedding 返回空结果")
	}
	return results[0], nil
}

func (s *OpenAIEmbeddingService) EmbedBatch(texts []string) ([][]float64, error) {
	results, err := s.embedder.EmbedStrings(context.Background(), texts)
	if err != nil {
		return nil, wrapEmbeddingUpstreamError("embedding", err)
	}
	return results, nil
}

var embedStatusCodePattern = regexp.MustCompile(`(?i)(?:status\s*code|error\s*code|code)\s*[:=]?\s*(\d{3})\b`)

// wrapEmbeddingUpstreamError 将 Eino/SDK 返回的非 2xx 文本错误包装为带状态码的 UpstreamError，
// 同时通过 %w 保留原始错误链供 Classify 提取 body 特征（欠费/维度/上下文长度等）。
func wrapEmbeddingUpstreamError(service string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	m := embedStatusCodePattern.FindStringSubmatch(msg)
	if len(m) > 1 {
		if code, convErr := strconv.Atoi(m[1]); convErr == nil && code >= 100 && code <= 599 {
			return fmt.Errorf("向量服务请求失败: %w", &external.UpstreamError{
				Service:      service,
				StatusCode:   code,
				UpstreamCode: external.ExtractUpstreamCode([]byte(msg)),
				BodySnippet:  external.TruncateUTF8(msg, 500),
			})
		}
	}
	return fmt.Errorf("向量服务请求失败: %w", err)
}

// GetEmbedder 获取底层的 eino Embedder（供 RAG 流程直接使用）
func (s *OpenAIEmbeddingService) GetEmbedder() embedding.Embedder {
	return s.embedder
}
