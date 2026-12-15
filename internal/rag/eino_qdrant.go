package rag

import (
	"context"
	"fmt"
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
	mu               sync.Mutex
	client           *qdrant.Client
	deletePoints     func(context.Context, *qdrant.DeletePoints) error
	deleteCollection func(context.Context, string) error
	collectionExists func(context.Context, string) (bool, error)
	indexers         map[uint]indexer.Indexer
	retrievers       map[uint]retriever.Retriever
}

func newQdrantVectorStore(cfg VectorStoreConfig) (*qdrantVectorStore, error) {
	if cfg.QdrantHost == "" || cfg.QdrantPort <= 0 {
		return nil, fmt.Errorf("Qdrant host/port 不能为空")
	}
	client, err := qdrant.NewClient(&qdrant.Config{
		Host: cfg.QdrantHost, Port: cfg.QdrantPort, APIKey: cfg.QdrantAPIKey,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Qdrant 客户端失败: %w", err)
	}
	return &qdrantVectorStore{
		client: client, indexers: make(map[uint]indexer.Indexer), retrievers: make(map[uint]retriever.Retriever),
	}, nil
}

func (s *qdrantVectorStore) getIndexer(ctx context.Context, userID uint, emb embedding.Embedder, vectorDim int) (indexer.Indexer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if idx, ok := s.indexers[userID]; ok {
		return idx, nil
	}
	idx, err := indexerQdrant.NewIndexer(ctx, &indexerQdrant.Config{
		Client: s.client, Collection: userCollectionName(userID), VectorDim: vectorDim,
		Distance: qdrant.Distance_Cosine, BatchSize: vectorStoreBatchSize, Embedding: emb,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Qdrant Indexer 失败: %w", err)
	}
	s.indexers[userID] = idx
	return idx, nil
}

func (s *qdrantVectorStore) EnsureCollection(ctx context.Context, userID uint, emb embedding.Embedder, vectorDim int) error {
	_, err := s.getIndexer(ctx, userID, emb, vectorDim)
	return err
}

func (s *qdrantVectorStore) Store(ctx context.Context, userID uint, docs []*schema.Document, emb embedding.Embedder, vectorDim int) error {
	if len(docs) == 0 {
		return fmt.Errorf("没有可写入的文档")
	}
	if err := prepareDocuments(userID, docs, true); err != nil {
		return err
	}
	idx, err := s.getIndexer(ctx, userID, emb, vectorDim)
	if err != nil {
		return err
	}
	for i := 0; i < len(docs); i += vectorStoreBatchSize {
		end := min(i+vectorStoreBatchSize, len(docs))
		if _, err := idx.Store(ctx, docs[i:end]); err != nil {
			return fmt.Errorf("写入 Qdrant 失败 (batch %d-%d): %w", i, end, err)
		}
	}
	return nil
}

func (s *qdrantVectorStore) getRetriever(ctx context.Context, userID uint, emb embedding.Embedder, topK int) (retriever.Retriever, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.retrievers[userID]; ok {
		return r, nil
	}
	r, err := retrieverQdrant.NewRetriever(ctx, &retrieverQdrant.Config{
		Client: s.client, Collection: userCollectionName(userID), Embedding: emb, TopK: topK,
	})
	if err != nil {
		return nil, fmt.Errorf("创建 Qdrant Retriever 失败: %w", err)
	}
	s.retrievers[userID] = r
	return r, nil
}

func (s *qdrantVectorStore) Retrieve(ctx context.Context, userID uint, query string, emb embedding.Embedder, topK int, sourceIDs []uint) ([]*schema.Document, error) {
	r, err := s.getRetriever(ctx, userID, emb, topK)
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

// DeleteBySourceID 按用户 Collection 与 source_id 删除，双条件避免误删。
func (s *qdrantVectorStore) DeleteBySourceID(ctx context.Context, userID uint, sourceID uint) error {
	filter := qdrantSourceFilter(userID, sourceID)
	deleteFn := s.deletePoints
	if deleteFn == nil {
		deleteFn = func(ctx context.Context, req *qdrant.DeletePoints) error {
			_, err := s.client.Delete(ctx, req)
			return err
		}
	}
	if err := deleteFn(ctx, &qdrant.DeletePoints{
		CollectionName: userCollectionName(userID),
		Points:         qdrant.NewPointsSelectorFilter(filter), Wait: qdrant.PtrOf(true),
	}); err != nil {
		return fmt.Errorf("删除 Qdrant 文档失败: %w", err)
	}
	return nil
}

func (s *qdrantVectorStore) DropUserCollection(ctx context.Context, userID uint) error {
	collection := userCollectionName(userID)
	existsFn := s.collectionExists
	if existsFn == nil {
		existsFn = s.client.CollectionExists
	}
	exists, err := existsFn(ctx, collection)
	if err != nil {
		return fmt.Errorf("检查 Qdrant Collection 失败: %w", err)
	}
	if !exists {
		return nil
	}
	dropFn := s.deleteCollection
	if dropFn == nil {
		dropFn = func(ctx context.Context, collection string) error {
			return s.client.DeleteCollection(ctx, collection)
		}
	}
	if err := dropFn(ctx, collection); err != nil {
		return fmt.Errorf("删除 Qdrant Collection 失败: %w", err)
	}
	s.mu.Lock()
	delete(s.indexers, userID)
	delete(s.retrievers, userID)
	s.mu.Unlock()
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
