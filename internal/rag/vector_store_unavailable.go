package rag

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/schema"
)

// unavailableVectorStore 让非 RAG 功能继续启动，RAG 操作返回明确错误。
type unavailableVectorStore struct{ err error }

// NewUnavailableVectorStore 在向量库初始化失败时创建可降级适配器。
func NewUnavailableVectorStore(err error) VectorStore {
	if err == nil {
		err = fmt.Errorf("向量库不可用")
	}
	return &unavailableVectorStore{err: err}
}

type unavailableRetriever struct{ err error }

func (r *unavailableRetriever) Retrieve(context.Context, *RetrieveRequest) ([]*RetrieveResult, error) {
	return nil, r.err
}

// NewUnavailableRetriever 避免检索组件初始化失败终止整个应用。
func NewUnavailableRetriever(err error) RAGRetriever {
	if err == nil {
		err = fmt.Errorf("向量检索不可用")
	}
	return &unavailableRetriever{err: err}
}

func (s *unavailableVectorStore) LockUser(uint) func() { return func() {} }
func (s *unavailableVectorStore) LockUserContext(ctx context.Context, _ uint) (context.Context, func()) {
	return ctx, func() {}
}

func (s *unavailableVectorStore) EnsureCollection(context.Context, uint, embedding.Embedder, EmbeddingSpec) error {
	return s.err
}
func (s *unavailableVectorStore) Ingest(context.Context, uint, []*schema.Document, embedding.Embedder, EmbeddingSpec) error {
	return s.err
}
func (s *unavailableVectorStore) Store(context.Context, uint, []*schema.Document, embedding.Embedder, EmbeddingSpec) error {
	return s.err
}
func (s *unavailableVectorStore) Retrieve(context.Context, uint, string, embedding.Embedder, EmbeddingSpec, int, []uint) ([]*schema.Document, error) {
	return nil, s.err
}
func (s *unavailableVectorStore) DeleteBySourceID(context.Context, uint, uint) error {
	return s.err
}
func (s *unavailableVectorStore) DropUserCollection(context.Context, uint) error {
	return s.err
}
