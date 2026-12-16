package rag

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	qdrant "github.com/qdrant/go-client/qdrant"
)

const vectorStoreBatchSize = 10

// VectorStoreConfig 是 Qdrant 唯一向量库的连接配置。
type VectorStoreConfig struct {
	QdrantHost   string
	QdrantPort   int
	QdrantAPIKey string
	QdrantUseTLS bool
}

type userLockContextKey struct{}

// acquireUserLock 在完整入库上下文内复用已持有的用户锁，避免重复加锁。
func acquireUserLock(ctx context.Context, userID uint, lock func(uint) func()) func() {
	if owner, ok := ctx.Value(userLockContextKey{}).(uint); ok && owner == userID {
		return func() {}
	}
	return lock(userID)
}

// EmbeddingSpec 标识当前 Embedding 配置与维度，用于组件缓存失效。
type EmbeddingSpec struct {
	Embedder  embedding.Embedder
	Identity  string
	Dimension int
}

type embeddingIdentityKey struct {
	userID   uint
	identity string
}

type componentCacheKey struct {
	userID   uint
	identity string
	dim      int
}

func newComponentCacheKey(userID uint, spec EmbeddingSpec) (componentCacheKey, error) {
	if spec.Identity == "" {
		return componentCacheKey{}, fmt.Errorf("Embedding 配置身份不能为空")
	}
	if spec.Dimension < 0 {
		return componentCacheKey{}, fmt.Errorf("Embedding 维度不能为负数")
	}
	return componentCacheKey{userID: userID, identity: spec.Identity, dim: spec.Dimension}, nil
}

// VectorStore 是业务层可见的薄适配接口；后端算法由 Eino 官方组件实现。
type VectorStore interface {
	EnsureCollection(ctx context.Context, userID uint, embedder embedding.Embedder, spec EmbeddingSpec) error
	// Ingest 在单用户临界区内完成集合确保、向量写入与可见性确认。
	Ingest(ctx context.Context, userID uint, docs []*schema.Document, embedder embedding.Embedder, spec EmbeddingSpec) error
	Store(ctx context.Context, userID uint, docs []*schema.Document, embedder embedding.Embedder, spec EmbeddingSpec) error
	Retrieve(ctx context.Context, userID uint, query string, embedder embedding.Embedder, spec EmbeddingSpec, topK int, sourceIDs []uint) ([]*schema.Document, error)
	DeleteBySourceID(ctx context.Context, userID uint, sourceID uint) error
	DropUserCollection(ctx context.Context, userID uint) error
	// LockUser 协调完整入库临界区与删除操作。
	LockUser(userID uint) func()
	// LockUserContext 覆盖完整 IngestSingle；后续同上下文 Store 不会重复加锁。
	LockUserContext(ctx context.Context, userID uint) (context.Context, func())
}

// NewVectorStore 创建 Qdrant 向量存储适配器（Qdrant 为唯一向量库）。
func NewVectorStore(cfg VectorStoreConfig) (VectorStore, error) {
	return newQdrantVectorStore(cfg)
}

// resolveEmbeddingDimension 在可选 Dimensions 缺省时从实际 Embedding 输出确定维度。
func resolveEmbeddingDimension(ctx context.Context, emb embedding.Embedder, spec EmbeddingSpec) (int, error) {
	if spec.Dimension > 0 {
		return spec.Dimension, nil
	}
	if emb == nil {
		return 0, fmt.Errorf("Embedding 维度未配置且 Embedder 不可用")
	}
	vectors, err := emb.EmbedStrings(ctx, []string{"dimension probe"})
	if err != nil {
		return 0, fmt.Errorf("探测 Embedding 维度失败: %w", err)
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return 0, fmt.Errorf("Embedding 返回了无效维度")
	}
	return len(vectors[0]), nil
}

// userCollectionPrefix 同时匹配旧版无版本 Collection 和新版版本 Collection。
func userCollectionPrefix(userID uint) string {
	return fmt.Sprintf("user_%d_chunks", userID)
}

// userCollectionName 以 Embedding identity + dimension 隔离不同向量空间。
func userCollectionName(userID uint, spec EmbeddingSpec) string {
	identity := sha256.Sum256([]byte(spec.Identity))
	return fmt.Sprintf("%s_%012x_%d", userCollectionPrefix(userID), identity[:6], spec.Dimension)
}

// isUserCollection 仅接受旧版精确名或严格符合当前生成结构的版本名，避免误删相似前缀 Collection。
func isUserCollection(userID uint, collection string) bool {
	prefix := userCollectionPrefix(userID)
	if collection == prefix {
		return true
	}
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `_[0-9a-f]{12}_[1-9][0-9]*$`)
	return pattern.MatchString(collection)
}

// prepareDocuments 生成确定性 UUID ID，并把 Metadata 规范化为 Qdrant 支持的类型。
func prepareDocuments(userID uint, docs []*schema.Document) error {
	for _, doc := range docs {
		if doc == nil {
			return fmt.Errorf("文档不能为 nil")
		}
		if doc.MetaData == nil {
			doc.MetaData = make(map[string]any)
		}
		sourceID, _ := numericUint(doc.MetaData["source_id"])
		parentBlockID, _ := numericUint(doc.MetaData["parent_block_id"])
		childIndex, _ := numericInt(doc.MetaData["child_index"])
		key := fmt.Sprintf("%d_%d_%d_%d", userID, sourceID, parentBlockID, childIndex)
		if doc.ID == "" {
			doc.ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
		}
		doc.MetaData["user_id"] = userID
		if _, err := uuid.Parse(doc.ID); err != nil {
			return fmt.Errorf("Qdrant 文档 ID 必须为 UUID: %w", err)
		}
		normalized, err := normalizeMetadata(doc.MetaData)
		if err != nil {
			return fmt.Errorf("规范化 Metadata 失败: %w", err)
		}
		doc.MetaData = normalized
	}
	return nil
}

// normalizeMetadata 通过 JSON 消除 uint/int 差异，并在官方组件转换前拒绝非法值。
func normalizeMetadata(metadata map[string]any) (map[string]any, error) {
	data, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	var normalized map[string]any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return nil, err
	}
	for _, key := range []string{"source_id", "user_id", "parent_block_id", "child_index"} {
		if value, ok := normalized[key]; ok {
			integer, err := metadataInt64(value)
			if err != nil {
				return nil, fmt.Errorf("Metadata %s 必须为整数: %w", key, err)
			}
			normalized[key] = integer
		}
	}
	return normalized, nil
}

func metadataInt64(value any) (int64, error) {
	switch v := value.(type) {
	case int:
		return int64(v), nil
	case int64:
		return v, nil
	case uint:
		return int64(v), nil
	case uint64:
		return int64(v), nil
	case float64:
		if v != float64(int64(v)) {
			return 0, fmt.Errorf("非整数 %v", v)
		}
		return int64(v), nil
	case json.Number:
		return v.Int64()
	default:
		return 0, fmt.Errorf("不支持的类型 %T", value)
	}
}

// flattenQdrantMetadata 展开官方 Retriever 返回的 metadata 子对象。
// 官方 Retriever 直接放置 Qdrant payload 的 map[string]*qdrant.Value，
// 兼容测试或其它版本返回的 map[string]any。
func flattenQdrantMetadata(doc *schema.Document) {
	var nested map[string]any
	switch raw := doc.MetaData["metadata"].(type) {
	case map[string]any:
		nested = raw
	case map[string]*qdrant.Value:
		nested = make(map[string]any, len(raw))
		for key, value := range raw {
			nested[key] = qdrantValueToAny(value)
		}
	default:
		return
	}
	for key, value := range nested {
		if _, exists := doc.MetaData[key]; !exists {
			doc.MetaData[key] = value
		}
	}
}

// qdrantValueToAny 把 Qdrant payload Value 转换回业务层期望的 Go 值。
func qdrantValueToAny(value *qdrant.Value) any {
	if value == nil {
		return nil
	}
	switch kind := value.Kind.(type) {
	case *qdrant.Value_NullValue:
		return nil
	case *qdrant.Value_DoubleValue:
		return kind.DoubleValue
	case *qdrant.Value_IntegerValue:
		return kind.IntegerValue
	case *qdrant.Value_StringValue:
		return kind.StringValue
	case *qdrant.Value_BoolValue:
		return kind.BoolValue
	case *qdrant.Value_StructValue:
		fields := kind.StructValue.GetFields()
		out := make(map[string]any, len(fields))
		for key, field := range fields {
			out[key] = qdrantValueToAny(field)
		}
		return out
	case *qdrant.Value_ListValue:
		values := kind.ListValue.GetValues()
		out := make([]any, len(values))
		for i, item := range values {
			out[i] = qdrantValueToAny(item)
		}
		return out
	default:
		return nil
	}
}

func numericUint(value any) (uint, bool) {
	switch v := value.(type) {
	case uint:
		return v, true
	case uint64:
		return uint(v), true
	case int:
		return uint(v), v >= 0
	case int64:
		return uint(v), v >= 0
	case float64:
		return uint(v), v >= 0
	case json.Number:
		n, err := v.Int64()
		return uint(n), err == nil && n >= 0
	default:
		return 0, false
	}
}

func numericInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case uint:
		return int(v), true
	case float64:
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil
	default:
		return 0, false
	}
}
