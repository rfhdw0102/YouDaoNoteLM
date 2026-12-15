package rag

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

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

func testEmbeddingSpec() EmbeddingSpec {
	return EmbeddingSpec{Identity: "provider/model/key-hash", Dimension: 3}
}

func testQdrantStore() *qdrantVectorStore {
	return &qdrantVectorStore{
		indexers:   make(map[componentCacheKey]indexer.Indexer),
		retrievers: make(map[componentCacheKey]retriever.Retriever),
		userLocks:  make(map[uint]*sync.Mutex),
	}
}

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
	if _, err := NewVectorStore(context.Background(), VectorStoreConfig{
		Backend: VectorStoreQdrant, QdrantHost: "qdrant.example.invalid", QdrantPort: 6334, QdrantAPIKey: "fictional",
	}); err == nil {
		t.Fatal("remote API key without TLS must fail fast at factory boundary")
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

func TestPrepareDocumentsQdrantIDAndIntegerPayload(t *testing.T) {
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
	for key, want := range map[string]int64{"user_id": 7, "source_id": 3, "parent_block_id": 9, "child_index": 2} {
		if got, ok := docs[0].MetaData[key].(int64); !ok || got != want {
			t.Fatalf("%s should remain int64, got %T(%v)", key, docs[0].MetaData[key], docs[0].MetaData[key])
		}
	}
	// 核对真正送入官方 Indexer 的 payload 类型，而不只检查适配器 map。
	payload := qdrant.NewValueMap(map[string]any{"metadata": docs[0].MetaData})
	fields := payload["metadata"].GetStructValue().Fields
	for key, want := range map[string]int64{"user_id": 7, "source_id": 3, "parent_block_id": 9, "child_index": 2} {
		if got := fields[key].GetIntegerValue(); got != want || fields[key].GetDoubleValue() != 0 {
			t.Fatalf("payload %s is not IntegerValue %d: %v", key, want, fields[key])
		}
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
	if err := prepareDocuments(7, []*schema.Document{{MetaData: map[string]any{"source_id": 1.5}}}, true); err == nil {
		t.Fatal("expected fractional source ID error")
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
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	store := testQdrantStore()
	store.indexers[key] = idx
	store.visiblePointCount = func(_ context.Context, _ string, ids []*qdrant.PointId) (int, error) { return len(ids), nil }
	docs := make([]*schema.Document, 21)
	for i := range docs {
		docs[i] = &schema.Document{Content: fmt.Sprint(i), MetaData: map[string]any{"source_id": uint(3)}}
	}
	if err := store.Store(context.Background(), 7, docs, nil, spec); err != nil {
		t.Fatal(err)
	}
	if idx.calls != 3 || len(idx.docs) != 21 {
		t.Fatalf("expected 3 batches / 21 docs, got %d / %d", idx.calls, len(idx.docs))
	}
	if err := store.Store(context.Background(), 7, nil, nil, spec); err == nil {
		t.Fatal("expected empty input error")
	}
}

func TestQdrantStoreRequiresVisiblePoints(t *testing.T) {
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	store := testQdrantStore()
	store.indexers[key] = &fakeIndexer{}
	store.visiblePointCount = func(context.Context, string, []*qdrant.PointId) (int, error) { return 0, nil }
	err := store.Store(context.Background(), 7, []*schema.Document{{Content: "a"}}, nil, spec)
	if err == nil {
		t.Fatal("source must not be marked ready when points are not visible")
	}
	want := errors.New("visibility failed")
	store.visiblePointCount = func(context.Context, string, []*qdrant.PointId) (int, error) { return 0, want }
	if err := store.Store(context.Background(), 7, []*schema.Document{{Content: "a"}}, nil, spec); !errors.Is(err, want) {
		t.Fatalf("expected visibility error, got %v", err)
	}
}

func TestQdrantStoreAndRetrieveFailurePaths(t *testing.T) {
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	want := errors.New("backend failed")
	store := testQdrantStore()
	store.indexers[key] = &fakeIndexer{err: want}
	store.visiblePointCount = func(_ context.Context, _ string, ids []*qdrant.PointId) (int, error) { return len(ids), nil }
	if err := store.Store(context.Background(), 7, []*schema.Document{{Content: "a"}}, nil, spec); !errors.Is(err, want) {
		t.Fatalf("expected wrapped store failure, got %v", err)
	}
	r := &fakeRetriever{err: want}
	store.retrievers[key] = r
	if _, err := store.Retrieve(context.Background(), 7, "q", nil, spec, 5, nil); !errors.Is(err, want) {
		t.Fatalf("expected wrapped retrieve failure, got %v", err)
	}
}

func TestQdrantRetrieveFlattensMetadata(t *testing.T) {
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	r := &fakeRetriever{docs: []*schema.Document{{ID: uuid.NewString(), Content: "answer", MetaData: map[string]any{
		"metadata": map[string]any{"source_id": int64(3), "parent_block_id": int64(9)},
	}}}}
	store := testQdrantStore()
	store.retrievers[key] = r
	docs, err := store.Retrieve(context.Background(), 7, "q", nil, spec, 5, []uint{3})
	if err != nil {
		t.Fatal(err)
	}
	if docs[0].MetaData["source_id"] != int64(3) || r.query != "q" {
		t.Fatalf("metadata not flattened: %#v", docs[0].MetaData)
	}
}

func TestQdrantComponentCacheIncludesEmbeddingIdentityAndDimension(t *testing.T) {
	store := testQdrantStore()
	specs := []EmbeddingSpec{
		{Identity: "model-a", Dimension: 3},
		{Identity: "model-b", Dimension: 3},
		{Identity: "model-a", Dimension: 4},
	}
	indexers := make([]*fakeIndexer, len(specs))
	retrievers := make([]*fakeRetriever, len(specs))
	for i, spec := range specs {
		key, err := newComponentCacheKey(7, spec)
		if err != nil {
			t.Fatal(err)
		}
		indexers[i] = &fakeIndexer{}
		retrievers[i] = &fakeRetriever{}
		store.indexers[key] = indexers[i]
		store.retrievers[key] = retrievers[i]
	}
	for i, spec := range specs {
		idx, err := store.getIndexer(context.Background(), 7, nil, spec)
		if err != nil || idx != indexers[i] {
			t.Fatalf("indexer cache mismatch for %+v: %v", spec, err)
		}
		r, err := store.getRetriever(context.Background(), 7, nil, spec, 5)
		if err != nil || r != retrievers[i] {
			t.Fatalf("retriever cache mismatch for %+v: %v", spec, err)
		}
	}
	if _, err := store.getIndexer(context.Background(), 7, nil, EmbeddingSpec{Dimension: 3}); err == nil {
		t.Fatal("expected missing identity error")
	}
}

func TestQdrantPerUserLockDoesNotHoldGlobalMapLock(t *testing.T) {
	store := testQdrantStore()
	unlock := store.lockUser(7)
	defer unlock()
	done := make(chan struct{})
	go func() {
		unlockOther := store.lockUser(8)
		unlockOther()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("different user blocked by global mutex")
	}
}

func TestQdrantDeleteSourceAndUser(t *testing.T) {
	var deleteReq *qdrant.DeletePoints
	var dropped string
	store := testQdrantStore()
	store.deletePoints = func(_ context.Context, req *qdrant.DeletePoints) error {
		deleteReq = req
		return nil
	}
	store.collectionExists = func(context.Context, string) (bool, error) { return true, nil }
	store.deleteCollection = func(_ context.Context, collection string) error {
		dropped = collection
		return nil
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
	if dropped != "user_7_chunks" {
		t.Fatalf("unexpected dropped collection: %q", dropped)
	}
}

func TestQdrantDeleteMissingCollectionIsIdempotentAndClearsCache(t *testing.T) {
	store := testQdrantStore()
	store.indexers[componentCacheKey{userID: 7, identity: "a", dim: 3}] = &fakeIndexer{}
	store.retrievers[componentCacheKey{userID: 7, identity: "a", dim: 3}] = &fakeRetriever{}
	store.collectionExists = func(context.Context, string) (bool, error) { return false, nil }
	store.deletePoints = func(context.Context, *qdrant.DeletePoints) error {
		t.Fatal("must not delete points from a missing collection")
		return nil
	}
	if err := store.DeleteBySourceID(context.Background(), 7, 3); err != nil {
		t.Fatal(err)
	}
	if err := store.DropUserCollection(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if len(store.indexers) != 0 || len(store.retrievers) != 0 {
		t.Fatalf("missing collection must clear caches: %#v %#v", store.indexers, store.retrievers)
	}
}

func TestQdrantDeleteFailure(t *testing.T) {
	want := errors.New("delete failed")
	store := testQdrantStore()
	store.collectionExists = func(context.Context, string) (bool, error) { return true, nil }
	store.deletePoints = func(context.Context, *qdrant.DeletePoints) error { return want }
	store.deleteCollection = func(context.Context, string) error { return want }
	if err := store.DeleteBySourceID(context.Background(), 7, 3); !errors.Is(err, want) {
		t.Fatalf("expected source delete failure, got %v", err)
	}
	if err := store.DropUserCollection(context.Background(), 7); !errors.Is(err, want) {
		t.Fatalf("expected user delete failure, got %v", err)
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

func TestUnavailableVectorStoreAndRetrieverReturnErrors(t *testing.T) {
	want := errors.New("vector store unavailable")
	store := NewUnavailableVectorStore(want)
	if err := store.EnsureCollection(context.Background(), 7, nil, testEmbeddingSpec()); !errors.Is(err, want) {
		t.Fatalf("expected unavailable error, got %v", err)
	}
	if _, err := NewUnavailableRetriever(want).Retrieve(context.Background(), &RetrieveRequest{}); !errors.Is(err, want) {
		t.Fatalf("expected unavailable retrieval error, got %v", err)
	}
}
