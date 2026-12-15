package rag

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"

	indexerQdrant "github.com/cloudwego/eino-ext/components/indexer/qdrant"
	retrieverQdrant "github.com/cloudwego/eino-ext/components/retriever/qdrant"
	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/components/indexer"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	qdrant "github.com/qdrant/go-client/qdrant"
)

type qdrantVectorStore struct {
	mu                sync.Mutex
	client            *qdrant.Client
	indexers          map[componentCacheKey]indexer.Indexer
	retrievers        map[componentCacheKey]retriever.Retriever
	userLocks         map[uint]*sync.Mutex
	dimensions        map[embeddingIdentityKey]int
	listCollections   func(context.Context) ([]string, error)
	deletePoints      func(context.Context, *qdrant.DeletePoints) error
	deleteCollection  func(context.Context, string) error
	collectionExists  func(context.Context, string) (bool, error)
	visiblePointCount func(context.Context, string, []*qdrant.PointId) (int, error)
}

func newQdrantVectorStore(cfg VectorStoreConfig) (*qdrantVectorStore, error) {
	if cfg.QdrantHost == "" || cfg.QdrantPort <= 0 {
		return nil, fmt.Errorf("Qdrant host/port 不能为空")
	}
	if cfg.QdrantAPIKey != "" && !cfg.QdrantUseTLS {
		host := strings.Trim(strings.TrimSpace(cfg.QdrantHost), "[]")
		ip := net.ParseIP(host)
		if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			return nil, fmt.Errorf("远程 Qdrant 使用 API Key 时必须启用 TLS")
		}
	}
	client, err := qdrant.NewClient(&qdrant.Config{
		Host: cfg.QdrantHost, Port: cfg.QdrantPort, APIKey: cfg.QdrantAPIKey, UseTLS: cfg.QdrantUseTLS,
		SkipCompatibilityCheck: true,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Qdrant 客户端失败: %w", err)
	}
	return &qdrantVectorStore{
		client: client, indexers: make(map[componentCacheKey]indexer.Indexer),
		retrievers: make(map[componentCacheKey]retriever.Retriever), userLocks: make(map[uint]*sync.Mutex),
		dimensions: make(map[embeddingIdentityKey]int),
	}, nil
}

func (s *qdrantVectorStore) LockUser(userID uint) func() {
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

func (s *qdrantVectorStore) LockUserContext(ctx context.Context, userID uint) (context.Context, func()) {
	unlock := s.LockUser(userID)
	return context.WithValue(ctx, userLockContextKey{}, userID), unlock
}

func (s *qdrantVectorStore) resolveSpec(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (EmbeddingSpec, error) {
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

func (s *qdrantVectorStore) evictUserComponents(userID uint) {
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

func (s *qdrantVectorStore) getIndexerLocked(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (indexer.Indexer, error) {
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
	idx, err = indexerQdrant.NewIndexer(ctx, &indexerQdrant.Config{
		Client: s.client, Collection: userCollectionName(userID, spec), VectorDim: spec.Dimension,
		Distance: qdrant.Distance_Cosine, BatchSize: vectorStoreBatchSize, Embedding: emb,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Qdrant Indexer 失败: %w", err)
	}
	s.mu.Lock()
	s.evictUserComponents(userID)
	s.indexers[key] = idx
	s.mu.Unlock()
	return idx, nil
}

func (s *qdrantVectorStore) getIndexer(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) (indexer.Indexer, error) {
	unlock := s.LockUser(userID)
	defer unlock()
	return s.getIndexerLocked(ctx, userID, emb, spec)
}

func (s *qdrantVectorStore) EnsureCollection(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec) error {
	_, err := s.getIndexer(ctx, userID, emb, spec)
	return err
}

func (s *qdrantVectorStore) Ingest(ctx context.Context, userID uint, docs []*schema.Document, emb embedding.Embedder, spec EmbeddingSpec) error {
	return s.Store(ctx, userID, docs, emb, spec)
}

func (s *qdrantVectorStore) Store(ctx context.Context, userID uint, docs []*schema.Document, emb embedding.Embedder, spec EmbeddingSpec) error {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	if len(docs) == 0 {
		return fmt.Errorf("没有可写入的文档")
	}
	if err := prepareDocuments(userID, docs, true); err != nil {
		return err
	}
	idx, err := s.getIndexerLocked(ctx, userID, emb, spec)
	if err != nil {
		return err
	}
	for i := 0; i < len(docs); i += vectorStoreBatchSize {
		end := min(i+vectorStoreBatchSize, len(docs))
		if _, err := idx.Store(ctx, docs[i:end]); err != nil {
			return fmt.Errorf("写入 Qdrant 失败 (batch %d-%d): %w", i, end, err)
		}
	}
	// 官方 Indexer 的 Upsert 未启用 wait；读取确认全部点可见后才允许业务标记 ready。
	ids := make([]*qdrant.PointId, len(docs))
	for i, doc := range docs {
		ids[i] = qdrant.NewIDUUID(doc.ID)
	}
	countFn := s.visiblePointCount
	if countFn == nil {
		countFn = func(ctx context.Context, collection string, ids []*qdrant.PointId) (int, error) {
			points, err := s.client.Get(ctx, &qdrant.GetPoints{CollectionName: collection, Ids: ids})
			return len(points), err
		}
	}
	count, err := countFn(ctx, userCollectionName(userID, spec), ids)
	if err != nil {
		return fmt.Errorf("确认 Qdrant 写入可见性失败: %w", err)
	}
	if count != len(ids) {
		return fmt.Errorf("Qdrant 写入尚未全部可见: 期望 %d，实际 %d", len(ids), count)
	}
	return nil
}

func (s *qdrantVectorStore) getRetrieverLocked(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec, topK int) (retriever.Retriever, error) {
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
	r, err = retrieverQdrant.NewRetriever(ctx, &retrieverQdrant.Config{
		Client: s.client, Collection: userCollectionName(userID, spec), Embedding: emb, TopK: topK,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Qdrant Retriever 失败: %w", err)
	}
	s.mu.Lock()
	s.evictUserComponents(userID)
	s.retrievers[key] = r
	s.mu.Unlock()
	return r, nil
}

func (s *qdrantVectorStore) getRetriever(ctx context.Context, userID uint, emb embedding.Embedder, spec EmbeddingSpec, topK int) (retriever.Retriever, error) {
	unlock := s.LockUser(userID)
	defer unlock()
	return s.getRetrieverLocked(ctx, userID, emb, spec, topK)
}

func (s *qdrantVectorStore) Retrieve(ctx context.Context, userID uint, query string, emb embedding.Embedder, spec EmbeddingSpec, topK int, sourceIDs []uint) ([]*schema.Document, error) {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	r, err := s.getRetrieverLocked(ctx, userID, emb, spec, topK)
	if err != nil {
		return nil, err
	}
	opts := []retriever.Option{retriever.WithTopK(topK)}
	if filter := qdrantRetrieveFilter(sourceIDs); filter != nil {
		opts = append(opts, retrieverQdrant.WithFilter(filter))
	}
	docs, err := r.Retrieve(ctx, query, opts...)
	if err != nil {
		return nil, fmt.Errorf("Qdrant 检索失败: %w", err)
	}
	for _, doc := range docs {
		flattenQdrantMetadata(doc)
	}
	return docs, nil
}

func (s *qdrantVectorStore) exists(ctx context.Context, collection string) (bool, error) {
	existsFn := s.collectionExists
	if existsFn == nil {
		existsFn = s.client.CollectionExists
	}
	return existsFn(ctx, collection)
}

func (s *qdrantVectorStore) listUserCollections(ctx context.Context, userID uint) ([]string, error) {
	listFn := s.listCollections
	if listFn == nil {
		listFn = s.client.ListCollections
	}
	collections, err := listFn(ctx)
	if err != nil {
		return nil, fmt.Errorf("列出 Qdrant Collection 失败: %w", err)
	}
	var matched []string
	for _, collection := range collections {
		if isUserCollection(userID, collection) {
			matched = append(matched, collection)
		}
	}
	return matched, nil
}

// DeleteBySourceID 删除该用户所有 Embedding 版本 Collection 中的指定 source。
func (s *qdrantVectorStore) DeleteBySourceID(ctx context.Context, userID uint, sourceID uint) error {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	collections, err := s.listUserCollections(ctx, userID)
	if err != nil {
		return err
	}
	filter := qdrantSourceFilter(userID, sourceID)
	for _, collection := range collections {
		exists, err := s.exists(ctx, collection)
		if err != nil {
			return fmt.Errorf("检查 Qdrant Collection 失败: %w", err)
		}
		if !exists {
			continue
		}
		deleteFn := s.deletePoints
		if deleteFn == nil {
			deleteFn = func(ctx context.Context, req *qdrant.DeletePoints) error {
				_, err := s.client.Delete(ctx, req)
				return err
			}
		}
		if err := deleteFn(ctx, &qdrant.DeletePoints{
			CollectionName: collection,
			Points:         qdrant.NewPointsSelectorFilter(filter), Wait: qdrant.PtrOf(true),
		}); err != nil {
			return fmt.Errorf("删除 Qdrant 文档失败: %w", err)
		}
	}
	return nil
}

func (s *qdrantVectorStore) clearUserCache(userID uint) {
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

func (s *qdrantVectorStore) DropUserCollection(ctx context.Context, userID uint) error {
	unlock := acquireUserLock(ctx, userID, s.LockUser)
	defer unlock()
	collections, err := s.listUserCollections(ctx, userID)
	if err != nil {
		return err
	}
	dropFn := s.deleteCollection
	if dropFn == nil {
		dropFn = func(ctx context.Context, collection string) error {
			return s.client.DeleteCollection(ctx, collection)
		}
	}
	for _, collection := range collections {
		if err := dropFn(ctx, collection); err != nil {
			return fmt.Errorf("删除 Qdrant Collection 失败: %w", err)
		}
	}
	s.clearUserCache(userID)
	return nil
}

func qdrantRetrieveFilter(sourceIDs []uint) *qdrant.Filter {
	if len(sourceIDs) == 0 {
		return nil
	}
	values := make([]int64, len(sourceIDs))
	for i, id := range sourceIDs {
		values[i] = int64(id)
	}
	return &qdrant.Filter{Must: []*qdrant.Condition{
		qdrant.NewMatchInts("metadata.source_id", values...),
	}}
}

func qdrantSourceFilter(userID uint, sourceID uint) *qdrant.Filter {
	return &qdrant.Filter{Must: []*qdrant.Condition{
		qdrant.NewMatchInt("metadata.source_id", int64(sourceID)),
		qdrant.NewMatchInt("metadata.user_id", int64(userID)),
	}}
}
