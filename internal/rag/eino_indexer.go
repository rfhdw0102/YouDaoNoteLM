package rag

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/cloudwego/eino-ext/components/indexer/milvus2"
	retrieverMilvus "github.com/cloudwego/eino-ext/components/retriever/milvus2"
	"github.com/cloudwego/eino-ext/components/retriever/milvus2/search_mode"
	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/components/indexer"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	"github.com/milvus-io/milvus/client/v2/milvusclient"
)

type milvusVectorStore struct {
	mu           sync.Mutex
	client       *milvusclient.Client
	clientConfig *milvusclient.ClientConfig
	indexers     map[componentCacheKey]indexer.Indexer
	retrievers   map[componentCacheKey]retriever.Retriever
	userLocks    map[uint]*sync.Mutex
}

func newMilvusVectorStore(ctx context.Context, address string) (*milvusVectorStore, error) {
	if address == "" || strings.HasSuffix(address, ":0") {
		return nil, fmt.Errorf("Milvus 地址不能为空")
	}
	clientConfig := &milvusclient.ClientConfig{Address: address}
	client, err := milvusclient.New(ctx, clientConfig)
	if err != nil {
		return nil, fmt.Errorf("创建 Milvus 客户端失败: %w", err)
	}
	return &milvusVectorStore{
		client: client, clientConfig: clientConfig,
		indexers: make(map[componentCacheKey]indexer.Indexer), retrievers: make(map[componentCacheKey]retriever.Retriever),
		userLocks: make(map[uint]*sync.Mutex),
	}, nil
}

// lockUser 只串行化同一用户的组件创建，网络调用不持有全局 map 锁。
func (s *milvusVectorStore) lockUser(userID uint) func() {
	s.mu.Lock()
	lock := s.userLocks[userID]
	if lock == nil {
		lock = &sync.Mutex{}
		s.userLocks[userID] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (s *milvusVectorStore) getIndexer(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (indexer.Indexer, error) {
	key, err := newComponentCacheKey(userID, spec)
	if err != nil {
		return nil, err
	}
	unlock := s.lockUser(userID)
	defer unlock()
	s.mu.Lock()
	idx, ok := s.indexers[key]
	s.mu.Unlock()
	if ok {
		return idx, nil
	}
	idx, err = milvus2.NewIndexer(ctx, &milvus2.IndexerConfig{
		ClientConfig: s.clientConfig,
		Collection:   userCollectionName(userID),
		Description:  fmt.Sprintf("User %d knowledge base", userID),
		Embedding:    emb,
		Vector: &milvus2.VectorConfig{
			Dimension: int64(spec.Dimension), MetricType: milvus2.COSINE,
			IndexBuilder: milvus2.NewHNSWIndexBuilder().WithM(16).WithEfConstruction(200),
			VectorField:  "vector",
		},
		Sparse: &milvus2.SparseVectorConfig{
			IndexBuilder: milvus2.NewSparseInvertedIndexBuilder(), VectorField: "sparse_vector",
			MetricType: milvus2.BM25, Method: milvus2.SparseMethodAuto,
		},
		FieldParams: map[string]map[string]string{
			"content": {"enable_analyzer": "true", "analyzer_params": `{"type":"chinese"}`},
		},
		EnableDynamicSchema: true,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Milvus Indexer 失败: %w", err)
	}
	s.mu.Lock()
	s.indexers[key] = idx
	s.mu.Unlock()
	return idx, nil
}

func (s *milvusVectorStore) EnsureCollection(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) error {
	_, err := s.getIndexer(ctx, userID, emb, spec)
	return err
}

func (s *milvusVectorStore) Store(ctx context.Context, userID uint, docs []*schema.Document, emb embedding.Embedder, spec EmbeddingSpec) error {
	if len(docs) == 0 {
		return fmt.Errorf("没有可写入的文档")
	}
	if err := prepareDocuments(userID, docs, false); err != nil {
		return err
	}
	idx, err := s.getIndexer(ctx, userID, emb, spec)
	if err != nil {
		return err
	}
	for i := 0; i < len(docs); i += vectorStoreBatchSize {
		end := min(i+vectorStoreBatchSize, len(docs))
		if _, err := idx.Store(ctx, docs[i:end]); err != nil {
			return fmt.Errorf("写入 Milvus 失败 (batch %d-%d): %w", i, end, err)
		}
	}
	return nil
}

func (s *milvusVectorStore) getRetriever(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec, topK int) (retriever.Retriever, error) {
	key, err := newComponentCacheKey(userID, spec)
	if err != nil {
		return nil, err
	}
	unlock := s.lockUser(userID)
	defer unlock()
	s.mu.Lock()
	r, ok := s.retrievers[key]
	s.mu.Unlock()
	if ok {
		return r, nil
	}
	hybridMode := search_mode.NewHybrid(
		milvusclient.NewRRFReranker().WithK(60),
		&search_mode.SubRequest{VectorField: "vector", VectorType: retrieverMilvus.DenseVector, TopK: 20, MetricType: retrieverMilvus.COSINE, SearchParams: map[string]string{"ef": "200"}},
		&search_mode.SubRequest{VectorField: "sparse_vector", VectorType: retrieverMilvus.SparseVector, TopK: 20, MetricType: retrieverMilvus.BM25},
	)
	r, err = retrieverMilvus.NewRetriever(ctx, &retrieverMilvus.RetrieverConfig{
		ClientConfig: s.clientConfig, Collection: userCollectionName(userID), TopK: topK,
		SearchMode: hybridMode, Embedding: emb, OutputFields: []string{"content", "metadata"},
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Milvus Retriever 失败: %w", err)
	}
	s.mu.Lock()
	s.retrievers[key] = r
	s.mu.Unlock()
	return r, nil
}

func (s *milvusVectorStore) Retrieve(ctx context.Context, userID uint, query string, emb embedding.Embedder, spec EmbeddingSpec, topK int, sourceIDs []uint) ([]*schema.Document, error) {
	r, err := s.getRetriever(ctx, userID, emb, spec, topK)
	if err != nil {
		return nil, err
	}
	opts := []retriever.Option{retriever.WithTopK(topK)}
	if len(sourceIDs) > 0 {
		ids := make([]string, len(sourceIDs))
		for i, id := range sourceIDs {
			ids[i] = fmt.Sprintf("%d", id)
		}
		// 官方 Milvus 组件使用动态字段 metadata["source_id"]。
		opts = append(opts, retrieverMilvus.WithFilter(fmt.Sprintf("metadata[\"source_id\"] in [%s]", strings.Join(ids, ","))))
	}
	docs, err := r.Retrieve(ctx, query, opts...)
	if err != nil {
		return nil, fmt.Errorf("Milvus 检索失败: %w", err)
	}
	sort.SliceStable(docs, func(i, j int) bool { return docs[i].Score() > docs[j].Score() })
	return docs, nil
}

func (s *milvusVectorStore) DeleteBySourceID(ctx context.Context, userID uint, sourceID uint) error {
	expr := fmt.Sprintf(`metadata["source_id"] == %d`, sourceID)
	if _, err := s.client.Delete(ctx, milvusclient.NewDeleteOption(userCollectionName(userID)).WithExpr(expr)); err != nil {
		return fmt.Errorf("删除 Milvus 文档失败: %w", err)
	}
	return nil
}

func (s *milvusVectorStore) clearUserCache(userID uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.indexers {
		if key.userID == userID {
			delete(s.indexers, key)
		}
	}
	for key := range s.retrievers {
		if key.userID == userID {
			delete(s.retrievers, key)
		}
	}
}

func (s *milvusVectorStore) DropUserCollection(ctx context.Context, userID uint) error {
	unlock := s.lockUser(userID)
	defer unlock()
	collName := userCollectionName(userID)
	has, err := s.client.HasCollection(ctx, milvusclient.NewHasCollectionOption(collName))
	if err != nil {
		return fmt.Errorf("检查 Milvus Collection 失败: %w", err)
	}
	if !has {
		s.clearUserCache(userID)
		return nil
	}
	if err := s.client.DropCollection(ctx, milvusclient.NewDropCollectionOption(collName)); err != nil {
		return fmt.Errorf("删除 Milvus Collection 失败: %w", err)
	}
	s.clearUserCache(userID)
	return nil
}
