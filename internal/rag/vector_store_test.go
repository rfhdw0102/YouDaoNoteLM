package rag

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/cloudwego/eino/components/indexer"
	"github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	qdrant "github.com/qdrant/go-client/qdrant"
)

type fakeIndexer struct {
	calls int
	docs  []*schema.Document
	err   error
}

func (f *fakeIndexer) Store(_ context.Context, docs []*schema.Document, _ ...indexer.Option) ([]string, error) {
	f.calls++
	f.docs = append(f.docs, docs...)
	return nil, f.err
}
func (f *fakeIndexer) GetType() string          { return "fake" }
func (f *fakeIndexer) IsCallbacksEnabled() bool { return false }

type fakeRetriever struct {
	docs  []*schema.Document
	err   error
	query string
}

func (f *fakeRetriever) Retrieve(_ context.Context, query string, _ ...retriever.Option) ([]*schema.Document, error) {
	f.query = query
	return f.docs, f.err
}
func (f *fakeRetriever) GetType() string          { return "fake" }
func (f *fakeRetriever) IsCallbacksEnabled() bool { return false }

func TestNewVectorStoreSelection(t *testing.T) {
	if _, err := NewVectorStore(context.Background(), VectorStoreConfig{Backend: "unknown"}); err == nil {
		t.Fatal("expected unsupported backend error")
	}
	if _, err := NewVectorStore(context.Background(), VectorStoreConfig{Backend: VectorStoreQdrant}); err == nil {
		t.Fatal("expected invalid Qdrant config error")
	}
	if _, err := NewVectorStore(context.Background(), VectorStoreConfig{}); err == nil {
		t.Fatal("empty backend must default to Milvus and reject empty address")
	}
	store, err := NewVectorStore(context.Background(), VectorStoreConfig{
		Backend: VectorStoreQdrant, QdrantHost: "localhost", QdrantPort: 6334,
	})
	if err != nil {
		t.Fatalf("create lazy Qdrant client: %v", err)
	}
	if _, ok := store.(*qdrantVectorStore); !ok {
		t.Fatalf("expected Qdrant store, got %T", store)
	}
}

func TestPrepareDocumentsQdrantIDAndMetadata(t *testing.T) {
	docs := []*schema.Document{{Content: "a", MetaData: map[string]any{
		"source_id": uint(3), "parent_block_id": uint(9), "child_index": 2,
		"chapter_path": []any{"章", "节"},
	}}}
	if err := prepareDocuments(7, docs, true); err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(docs[0].ID); err != nil {
		t.Fatalf("invalid UUID %q: %v", docs[0].ID, err)
	}
	if docs[0].MetaData["user_id"] != float64(7) || docs[0].MetaData["source_id"] != float64(3) {
		t.Fatalf("unexpected metadata: %#v", docs[0].MetaData)
	}
	firstID := docs[0].ID
	other := []*schema.Document{{MetaData: map[string]any{"source_id": uint(3), "parent_block_id": uint(9), "child_index": 2}}}
	if err := prepareDocuments(7, other, true); err != nil || other[0].ID != firstID {
		t.Fatalf("IDs must be deterministic: %q %q %v", firstID, other[0].ID, err)
	}
	if err := prepareDocuments(7, []*schema.Document{{ID: "not-a-uuid"}}, true); err == nil {
		t.Fatal("expected invalid explicit UUID error")
	}
	if err := prepareDocuments(7, []*schema.Document{{MetaData: map[string]any{"bad": make(chan int)}}}, true); err == nil {
		t.Fatal("expected unsupported metadata error before official component conversion")
	}
}

func TestPrepareDocumentsMilvusID(t *testing.T) {
	doc := &schema.Document{MetaData: map[string]any{"source_id": uint(3), "parent_block_id": uint(9), "child_index": 2}}
	if err := prepareDocuments(7, []*schema.Document{doc}, false); err != nil {
		t.Fatal(err)
	}
	if doc.ID != "7_3_9_2" {
		t.Fatalf("legacy Milvus ID changed: %q", doc.ID)
	}
}

func TestQdrantStoreUsesOfficialInterfaceAndBatches(t *testing.T) {
	idx := &fakeIndexer{}
	store := &qdrantVectorStore{indexers: map[uint]indexer.Indexer{7: idx}}
	docs := make([]*schema.Document, 21)
	for i := range docs {
		docs[i] = &schema.Document{Content: fmt.Sprint(i), MetaData: map[string]any{"source_id": uint(3)}}
	}
	if err := store.Store(context.Background(), 7, docs, nil, 3); err != nil {
		t.Fatal(err)
	}
	if idx.calls != 3 || len(idx.docs) != 21 {
		t.Fatalf("expected 3 batches / 21 docs, got %d / %d", idx.calls, len(idx.docs))
	}
	if err := store.Store(context.Background(), 7, nil, nil, 3); err == nil {
		t.Fatal("expected empty input error")
	}
}

func TestQdrantStoreFailurePaths(t *testing.T) {
	want := errors.New("upsert failed")
	idx := &fakeIndexer{err: want}
	store := &qdrantVectorStore{indexers: map[uint]indexer.Indexer{7: idx}}
	err := store.Store(context.Background(), 7, []*schema.Document{{Content: "a"}}, nil, 3)
	if !errors.Is(err, want) {
		t.Fatalf("expected wrapped store failure, got %v", err)
	}
	r := &fakeRetriever{err: want}
	store.retrievers = map[uint]retriever.Retriever{7: r}
	if _, err := store.Retrieve(context.Background(), 7, "q", nil, 5, nil); !errors.Is(err, want) {
		t.Fatalf("expected wrapped retrieve failure, got %v", err)
	}
}

func TestQdrantRetrieveFlattensMetadata(t *testing.T) {
	r := &fakeRetriever{docs: []*schema.Document{{ID: uuid.NewString(), Content: "answer", MetaData: map[string]any{
		"metadata": map[string]any{"source_id": float64(3), "parent_block_id": float64(9)},
	}}}}
	store := &qdrantVectorStore{retrievers: map[uint]retriever.Retriever{7: r}}
	docs, err := store.Retrieve(context.Background(), 7, "q", nil, 5, []uint{3})
	if err != nil {
		t.Fatal(err)
	}
	if docs[0].MetaData["source_id"] != float64(3) || r.query != "q" {
		t.Fatalf("metadata not flattened: %#v", docs[0].MetaData)
	}
}

func TestQdrantDeleteSourceAndUser(t *testing.T) {
	var deleteReq *qdrant.DeletePoints
	var dropped string
	store := &qdrantVectorStore{
		indexers: map[uint]indexer.Indexer{7: &fakeIndexer{}},
		deletePoints: func(_ context.Context, req *qdrant.DeletePoints) error {
			deleteReq = req
			return nil
		},
		collectionExists: func(context.Context, string) (bool, error) { return true, nil },
		deleteCollection: func(_ context.Context, collection string) error {
			dropped = collection
			return nil
		},
	}
	if err := store.DeleteBySourceID(context.Background(), 7, 3); err != nil {
		t.Fatal(err)
	}
	if deleteReq.CollectionName != "user_7_chunks" || len(deleteReq.Points.GetFilter().Must) != 2 {
		t.Fatalf("unexpected delete request: %#v", deleteReq)
	}
	if err := store.DropUserCollection(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if dropped != "user_7_chunks" || len(store.indexers) != 0 {
		t.Fatalf("collection not dropped/cache not cleared: %q %#v", dropped, store.indexers)
	}
}

func TestQdrantDeleteFailure(t *testing.T) {
	want := errors.New("delete failed")
	store := &qdrantVectorStore{
		collectionExists: func(context.Context, string) (bool, error) { return true, nil },
		deletePoints:     func(context.Context, *qdrant.DeletePoints) error { return want },
		deleteCollection: func(context.Context, string) error { return want },
	}
	if err := store.DeleteBySourceID(context.Background(), 7, 3); !errors.Is(err, want) {
		t.Fatalf("expected source delete failure, got %v", err)
	}
	if err := store.DropUserCollection(context.Background(), 7); !errors.Is(err, want) {
		t.Fatalf("expected user delete failure, got %v", err)
	}
}

func TestQdrantDropMissingCollectionIsIdempotent(t *testing.T) {
	store := &qdrantVectorStore{collectionExists: func(context.Context, string) (bool, error) { return false, nil }}
	if err := store.DropUserCollection(context.Background(), 7); err != nil {
		t.Fatalf("missing collection should be a no-op: %v", err)
	}
}

func TestQdrantFilterUsesNestedSourceIDs(t *testing.T) {
	filter := qdrantRetrieveFilter([]uint{3, 4})
	if len(filter.Must) != 1 || filter.Must[0].GetField().Key != "metadata.source_id" {
		t.Fatalf("unexpected filter: %#v", filter)
	}
	if got := filter.Must[0].GetField().GetMatch().GetIntegers().Integers; len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Fatalf("unexpected source IDs: %v", got)
	}
	if qdrantRetrieveFilter(nil) != nil {
		t.Fatal("empty source IDs must not add a filter")
	}
}
