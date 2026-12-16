package rag

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/embedding"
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

type fakeEmbedder struct {
	dimension int
	calls     int
	err       error
}

func (f *fakeEmbedder) EmbedStrings(context.Context, []string, ...embedding.Option) ([][]float64, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	vector := make([]float64, f.dimension)
	return [][]float64{vector}, nil
}

func testEmbeddingSpec() EmbeddingSpec {
	return EmbeddingSpec{Identity: "provider/model/key-hash", Dimension: 3}
}

func testQdrantStore() *qdrantVectorStore {
	return &qdrantVectorStore{
		indexers:   make(map[componentCacheKey]indexer.Indexer),
		retrievers: make(map[componentCacheKey]retriever.Retriever),
		userLocks:  make(map[uint]*sync.Mutex),
		dimensions: make(map[embeddingIdentityKey]int),
	}
}

func TestNewVectorStoreRequiresValidQdrantConfig(t *testing.T) {
	if _, err := NewVectorStore(VectorStoreConfig{}); err == nil {
		t.Fatal("expected invalid Qdrant config error when host/port missing")
	}
	if _, err := NewVectorStore(VectorStoreConfig{QdrantHost: "localhost"}); err == nil {
		t.Fatal("expected invalid Qdrant config error when port missing")
	}
	if _, err := NewVectorStore(VectorStoreConfig{
		QdrantHost: "qdrant.example.invalid", QdrantPort: 6334, QdrantAPIKey: "fictional",
	}); err == nil {
		t.Fatal("remote API key without TLS must fail fast at factory boundary")
	}
	store, err := NewVectorStore(VectorStoreConfig{QdrantHost: "localhost", QdrantPort: 6334})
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
	if err := prepareDocuments(7, docs); err != nil {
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
	if err := prepareDocuments(7, other); err != nil || other[0].ID != firstID {
		t.Fatalf("IDs must be deterministic: %q %q %v", firstID, other[0].ID, err)
	}
	if err := prepareDocuments(7, []*schema.Document{{ID: "not-a-uuid"}}); err == nil {
		t.Fatal("expected invalid explicit UUID error")
	}
	if err := prepareDocuments(7, []*schema.Document{{MetaData: map[string]any{"bad": make(chan int)}}}); err == nil {
		t.Fatal("expected unsupported metadata error before official component conversion")
	}
	if err := prepareDocuments(7, []*schema.Document{{MetaData: map[string]any{"source_id": 1.5}}}); err == nil {
		t.Fatal("expected fractional source ID error")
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

func TestQdrantRetrieveFlattensProtobufPayloadValues(t *testing.T) {
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	// 官方 eino Qdrant Retriever 实际把 payload metadata 以 map[string]*qdrant.Value 放入 MetaData。
	r := &fakeRetriever{docs: []*schema.Document{{ID: uuid.NewString(), Content: "answer", MetaData: map[string]any{
		"metadata": map[string]*qdrant.Value{
			"source_id":       qdrant.NewValueInt(3),
			"parent_block_id": qdrant.NewValueInt(9),
			"heading":         qdrant.NewValueString("H"),
			"chapter_path": qdrant.NewValueList(&qdrant.ListValue{Values: []*qdrant.Value{
				qdrant.NewValueString("章"), qdrant.NewValueString("节"),
			}}),
		},
	}}}}
	store := testQdrantStore()
	store.retrievers[key] = r
	docs, err := store.Retrieve(context.Background(), 7, "q", nil, spec, 5, []uint{3})
	if err != nil {
		t.Fatal(err)
	}
	meta := docs[0].MetaData
	if got, ok := meta["source_id"].(int64); !ok || got != 3 {
		t.Fatalf("source_id should be flattened int64(3), got %T(%v)", meta["source_id"], meta["source_id"])
	}
	if got, ok := meta["parent_block_id"].(int64); !ok || got != 9 {
		t.Fatalf("parent_block_id should be flattened int64(9), got %T(%v)", meta["parent_block_id"], meta["parent_block_id"])
	}
	if meta["heading"] != "H" {
		t.Fatalf("heading should be flattened, got %v", meta["heading"])
	}
	if path, ok := meta["chapter_path"].([]any); !ok || len(path) != 2 || path[0] != "章" {
		t.Fatalf("chapter_path should be flattened []any, got %T(%v)", meta["chapter_path"], meta["chapter_path"])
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
	unlock := store.LockUser(7)
	defer unlock()
	done := make(chan struct{})
	go func() {
		unlockOther := store.LockUser(8)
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
	store.listCollections = func(context.Context) ([]string, error) {
		return []string{userCollectionName(7, testEmbeddingSpec())}, nil
	}
	store.deleteCollection = func(_ context.Context, collection string) error {
		dropped = collection
		return nil
	}
	if err := store.DeleteBySourceID(context.Background(), 7, 3); err != nil {
		t.Fatal(err)
	}
	collection := userCollectionName(7, testEmbeddingSpec())
	if deleteReq.CollectionName != collection || len(deleteReq.Points.GetFilter().Must) != 2 {
		t.Fatalf("unexpected delete request: %#v", deleteReq)
	}
	if err := store.DropUserCollection(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if dropped != collection {
		t.Fatalf("unexpected dropped collection: %q", dropped)
	}
}

func TestQdrantDeleteMissingCollectionIsIdempotentAndClearsCache(t *testing.T) {
	store := testQdrantStore()
	store.indexers[componentCacheKey{userID: 7, identity: "a", dim: 3}] = &fakeIndexer{}
	store.retrievers[componentCacheKey{userID: 7, identity: "a", dim: 3}] = &fakeRetriever{}
	store.collectionExists = func(context.Context, string) (bool, error) { return false, nil }
	store.listCollections = func(context.Context) ([]string, error) { return nil, nil }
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
	store.listCollections = func(context.Context) ([]string, error) {
		return []string{userCollectionName(7, testEmbeddingSpec())}, nil
	}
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

func TestCollectionVersionIsolatedByEmbeddingIdentityAndDimension(t *testing.T) {
	first := EmbeddingSpec{Identity: "model-a", Dimension: 3}
	modelChanged := EmbeddingSpec{Identity: "model-b", Dimension: 3}
	dimensionChanged := EmbeddingSpec{Identity: "model-a", Dimension: 4}
	if userCollectionName(7, first) == userCollectionName(7, modelChanged) || userCollectionName(7, first) == userCollectionName(7, dimensionChanged) {
		t.Fatal("different vector spaces must use different collections")
	}
	if !isUserCollection(7, userCollectionPrefix(7)) || !isUserCollection(7, userCollectionName(7, first)) || isUserCollection(8, userCollectionName(7, first)) {
		t.Fatal("user collection ownership matching is incorrect")
	}
	for _, invalid := range []string{
		"user_7_chunks_archive", "user_7_chunks_x", "user_77_chunks_0123456789ab_3",
		"user_7_chunks_0123456789ab_0", "user_7_chunks_0123456789aZ_3", "user_8_chunks_0123456789ab_3",
	} {
		if isUserCollection(7, invalid) {
			t.Fatalf("must not treat %q as user 7 version collection", invalid)
		}
	}
}

func TestQdrantDropAndSourceDeleteCoverAllCollectionVersions(t *testing.T) {
	first := EmbeddingSpec{Identity: "model-a", Dimension: 3}
	second := EmbeddingSpec{Identity: "model-b", Dimension: 4}
	collections := []string{userCollectionPrefix(7), userCollectionName(7, first), userCollectionName(7, second), userCollectionName(8, first),
		"user_7_chunks_archive", "user_7_chunks_x"}
	var deletedPoints, dropped []string
	store := testQdrantStore()
	store.listCollections = func(context.Context) ([]string, error) { return collections, nil }
	store.collectionExists = func(context.Context, string) (bool, error) { return true, nil }
	store.deletePoints = func(_ context.Context, req *qdrant.DeletePoints) error {
		deletedPoints = append(deletedPoints, req.CollectionName)
		return nil
	}
	store.deleteCollection = func(_ context.Context, collection string) error {
		dropped = append(dropped, collection)
		return nil
	}
	if err := store.DeleteBySourceID(context.Background(), 7, 3); err != nil {
		t.Fatal(err)
	}
	if err := store.DropUserCollection(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if len(deletedPoints) != 3 || len(dropped) != 3 {
		t.Fatalf("expected all 3 user versions, got points=%v dropped=%v", deletedPoints, dropped)
	}
	for _, name := range append(deletedPoints, dropped...) {
		if name == "user_7_chunks_archive" || name == "user_7_chunks_x" || name == userCollectionName(8, first) {
			t.Fatalf("unrelated collection touched: %q", name)
		}
	}
}

func TestQdrantNilDimensionResolvedFromEmbedderAndCached(t *testing.T) {
	store := testQdrantStore()
	emb := &fakeEmbedder{dimension: 5}
	spec := EmbeddingSpec{Identity: "model-a"}
	resolved, err := store.resolveSpec(context.Background(), 7, emb, spec)
	if err != nil || resolved.Dimension != 5 {
		t.Fatalf("expected actual dimension 5, got %+v %v", resolved, err)
	}
	if _, err := store.resolveSpec(context.Background(), 7, nil, spec); err != nil {
		t.Fatalf("resolved dimension should be cached: %v", err)
	}
	if emb.calls != 1 {
		t.Fatalf("expected one probe, got %d", emb.calls)
	}
}

func TestQdrantEvictsOldComponentsAfterRepeatedConfigChanges(t *testing.T) {
	store := testQdrantStore()
	for i := 0; i < 5; i++ {
		key := componentCacheKey{userID: 7, identity: fmt.Sprint(i), dim: 3}
		store.indexers[key] = &fakeIndexer{}
		store.retrievers[key] = &fakeRetriever{}
		store.dimensions[embeddingIdentityKey{userID: 7, identity: fmt.Sprint(i)}] = 3
		store.mu.Lock()
		store.evictUserComponents(7)
		store.indexers[key] = &fakeIndexer{}
		store.retrievers[key] = &fakeRetriever{}
		store.mu.Unlock()
		if len(store.indexers) != 1 || len(store.retrievers) != 1 {
			t.Fatalf("old components accumulated: %d %d", len(store.indexers), len(store.retrievers))
		}
		store.mu.Lock()
		for key := range store.dimensions {
			if key.userID == 7 && key.identity != fmt.Sprint(i) {
				delete(store.dimensions, key)
			}
		}
		store.mu.Unlock()
		if len(store.dimensions) != 1 {
			t.Fatalf("old dimensions accumulated: %d", len(store.dimensions))
		}
	}
}

func TestQdrantIngestAndDropAreSerializedAcrossFullCriticalSection(t *testing.T) {
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	started := make(chan struct{})
	release := make(chan struct{})
	idx := &blockingIndexer{started: started, release: release}
	store := testQdrantStore()
	store.indexers[key] = idx
	store.visiblePointCount = func(_ context.Context, _ string, ids []*qdrant.PointId) (int, error) { return len(ids), nil }
	store.listCollections = func(context.Context) ([]string, error) { return []string{userCollectionName(7, spec)}, nil }
	store.deleteCollection = func(context.Context, string) error { return nil }
	ingestDone := make(chan error, 1)
	go func() {
		ingestDone <- store.Ingest(context.Background(), 7, []*schema.Document{{Content: "a"}}, nil, spec)
	}()
	<-started
	dropDone := make(chan error, 1)
	go func() { dropDone <- store.DropUserCollection(context.Background(), 7) }()
	select {
	case err := <-dropDone:
		t.Fatalf("drop completed during ingest: %v", err)
	default:
	}
	close(release)
	if err := <-ingestDone; err != nil {
		t.Fatal(err)
	}
	if err := <-dropDone; err != nil {
		t.Fatal(err)
	}
}

func TestQdrantIngestReusesFullIngestionUserLock(t *testing.T) {
	spec := testEmbeddingSpec()
	key, _ := newComponentCacheKey(7, spec)
	store := testQdrantStore()
	store.indexers[key] = &fakeIndexer{}
	store.visiblePointCount = func(_ context.Context, _ string, ids []*qdrant.PointId) (int, error) { return len(ids), nil }
	ctx, unlock := store.LockUserContext(context.Background(), 7)
	defer unlock()
	done := make(chan error, 1)
	go func() { done <- store.Ingest(ctx, 7, []*schema.Document{{Content: "a"}}, nil, spec) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Ingest deadlocked on the full-ingestion user lock")
	}
}

type blockingIndexer struct {
	started chan struct{}
	release chan struct{}
}

func (f *blockingIndexer) Store(context.Context, []*schema.Document, ...indexer.Option) ([]string, error) {
	close(f.started)
	<-f.release
	return nil, nil
}
func (f *blockingIndexer) GetType() string          { return "blocking" }
func (f *blockingIndexer) IsCallbacksEnabled() bool { return false }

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
