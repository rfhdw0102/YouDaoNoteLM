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
	mu              sync.Mutex
	client          *milvusclient.Client
	clientConfig    *milvusclient.ClientConfig
	indexers        map[componentCacheKey]indexer.Indexer
	retrievers      map[componentCacheKey]retriever.Retriever
	userLocks       map[uint]*sync.Mutex
	dimensions      map[embeddingIdentityKey]int
	listCollections func(context.Context) ([]string, error)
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
		userLocks: make(map[uint]*sync.Mutex), dimensions: make(map[embeddingIdentityKey]int),
	}, nil
}

// lockUser 只串行化同一用户的组件创建，网络调用不持有全局 map 锁。
func (s *milvusVectorStore) LockUser(userID uint) func() {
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

func (s *milvusVectorStore) LockUserContext(ctx context.Context, userID uint) (context.Context, func()) {
	unlock := s.LockUser(userID)
	return context.WithValue(ctx, userLockContextKey{}, userID), unlock
}

func (s *milvusVectorStore) resolveSpec(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (EmbeddingSpec, error) {
	if spec.Dimension > 0 {
		return spec, nil
	}
	identityKey := embeddingIdentityKey{userID: userID, identity: spec.Identity}
	s.mu.Lock()
	dimension := s.dimensions[identityKey]
	s.mu.Unlock()
	if dimension == 0 {
		var err error
		dimension, err = resolveEmbeddingDimension(ctx, emb, spec)
		if err != nil {
			return EmbeddingSpec{}, err
		}
		s.mu.Lock()
		for key := range s.dimensions {
			if key.userID == userID && key.identity != spec.Identity {
				delete(s.dimensions, key)
			}
		}
		s.dimensions[identityKey] = dimension
		s.mu.Unlock()
	}
	spec.Dimension = dimension
	return spec, nil
}

func (s *milvusVectorStore) evictUserComponents(userID uint) {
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

func (s *milvusVectorStore) getIndexerLocked(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (indexer.Indexer, error) {
	spec, err := s.resolveSpec(ctx, userID, emb, spec)
	if err != nil {
		return nil, err
	}
	key, err := newComponentCacheKey(userID, spec)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	idx, ok := s.indexers[key]
	s.mu.Unlock()
	if ok {
		return idx, nil
	}
	idx, err = milvus2.NewIndexer(ctx, &milvus2.IndexerConfig{
		ClientConfig: s.clientConfig,
		Collection:   userCollectionName(userID, spec),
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
	s.evictUserComponents(userID)
	s.indexers[key] = idx
	s.mu.Unlock()
	return idx, nil
}

func (s *milvusVectorStore) getIndexer(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (indexer.Indexer, error) {
	unlock := s.LockUser(userID)
	defer unlock()
	return s.getIndexerLocked(ctx, userID, emb, spec)
}

func (s *milvusVectorStore) EnsureCollection(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) error {
	_, err := s.getIndexer(ctx, userID, emb, spec)
	return err
}

func (s *milvusVectorStore) Ingest(ctx context.Context, userID uint, docs []*schema.Document, emb embedding.Embedder, spec EmbeddingSpec) error {
	return s.Store(ctx, userID, docs, emb, spec)
}

func (s *milvusVectorStore) Store(ctx context.Context, userID uint, docs []*schema.Document, emb embedding.Embedder, spec EmbeddingSpec) error {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	if len(docs) == 0 {
		return fmt.Errorf("没有可写入的文档")
	}
	if err := prepareDocuments(userID, docs, false); err != nil {
		return err
	}
	idx, err := s.getIndexerLocked(ctx, userID, emb, spec)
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

func (s *milvusVectorStore) getRetrieverLocked(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec, topK int) (retriever.Retriever, error) {
	spec, err := s.resolveSpec(ctx, userID, emb, spec)
	if err != nil {
		return nil, err
	}
	key, err := newComponentCacheKey(userID, spec)
	if err != nil {
		return nil, err
	}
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
		ClientConfig: s.clientConfig, Collection: userCollectionName(userID, spec), TopK: topK,
		SearchMode: hybridMode, Embedding: emb, OutputFields: []string{"content", "metadata"},
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Milvus Retriever 失败: %w", err)
	}
	s.mu.Lock()
	s.evictUserComponents(userID)
	s.retrievers[key] = r
	s.mu.Unlock()
	return r, nil
}

func (s *milvusVectorStore) getRetriever(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec, topK int) (retriever.Retriever, error) {
	unlock := s.LockUser(userID)
	defer unlock()
	return s.getRetrieverLocked(ctx, userID, emb, spec, topK)
}

func (s *milvusVectorStore) Retrieve(ctx context.Context, userID uint, query string, emb embedding.Embedder, spec EmbeddingSpec, topK int, sourceIDs []uint) ([]*schema.Document, error) {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	r, err := s.getRetrieverLocked(ctx, userID, emb, spec, topK)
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

func (s *milvusVectorStore) listUserCollections(ctx context.Context, userID uint) ([]string, error) {
	listFn := s.listCollections
	if listFn == nil {
		listFn = func(ctx context.Context) ([]string, error) {
			return s.client.ListCollections(ctx, milvusclient.NewListCollectionOption())
		}
	}
	collections, err := listFn(ctx)
	if err != nil {
		return nil, fmt.Errorf("列出 Milvus Collection 失败: %w", err)
	}
	var matched []string
	for _, collection := range collections {
		if isUserCollection(userID, collection) {
			matched = append(matched, collection)
		}
	}
	return matched, nil
}

func (s *milvusVectorStore) DeleteBySourceID(ctx context.Context, userID uint, sourceID uint) error {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	collections, err := s.listUserCollections(ctx, userID)
	if err != nil {
		return err
	}
	expr := fmt.Sprintf(`metadata["source_id"] == %d`, sourceID)
	for _, collection := range collections {
		if _, err := s.client.Delete(ctx, milvusclient.NewDeleteOption(collection).WithExpr(expr)); err != nil {
			return fmt.Errorf("删除 Milvus 文档失败: %w", err)
		}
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
	for key := range s.dimensions {
		if key.userID == userID {
			delete(s.dimensions, key)
		}
	}
}

func (s *milvusVectorStore) DropUserCollection(ctx context.Context, userID uint) error {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	collections, err := s.listUserCollections(ctx, userID)
	if err != nil {
		return err
	}
	for _, collection := range collections {
		if err := s.client.DropCollection(ctx, milvusclient.NewDropCollectionOption(collection)); err != nil {
			return fmt.Errorf("删除 Milvus Collection 失败: %w", err)
		}
	}
	s.clearUserCache(userID)
	return nil
}
