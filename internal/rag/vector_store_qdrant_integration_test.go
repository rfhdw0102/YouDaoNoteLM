//go:build integration

package rag

import (
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/schema"
	qdrant "github.com/qdrant/go-client/qdrant"
)

// 真实 Qdrant 集成测试需要显式启用：
//
//	QDRANT_INTEGRATION_TEST=1 QDRANT_TEST_HOST=127.0.0.1 QDRANT_TEST_PORT=6334 \
//	  go test -tags integration -run TestQdrantIntegration -count=1 ./internal/rag
//
// 默认 `go test ./...` 不会编译/运行本文件。

func qdrantIntegrationConfig(t *testing.T) VectorStoreConfig {
	t.Helper()
	if os.Getenv("QDRANT_INTEGRATION_TEST") != "1" {
		t.Skip("QDRANT_INTEGRATION_TEST 未设置为 1；跳过真实 Qdrant 集成测试")
	}
	host := os.Getenv("QDRANT_TEST_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	portStr := os.Getenv("QDRANT_TEST_PORT")
	if portStr == "" {
		portStr = "6334"
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		t.Fatalf("invalid QDRANT_TEST_PORT %q", portStr)
	}
	return VectorStoreConfig{
		QdrantHost:   host,
		QdrantPort:   port,
		QdrantAPIKey: os.Getenv("QDRANT_TEST_API_KEY"),
		QdrantUseTLS: strings.EqualFold(os.Getenv("QDRANT_TEST_USE_TLS"), "true"),
	}
}

// deterministicEmbedder 为每个文本生成确定性向量：
// 维度固定；以字符 bigram 哈希到固定桶，保证相同文本同向量、不同主题可区分。
type deterministicEmbedder struct {
	dim   int
	calls int
	mu    sync.Mutex
}

func (e *deterministicEmbedder) EmbedStrings(_ context.Context, texts []string, _ ...embedding.Option) ([][]float64, error) {
	e.mu.Lock()
	e.calls += len(texts)
	e.mu.Unlock()
	out := make([][]float64, len(texts))
	for i, text := range texts {
		out[i] = deterministicVector(text, e.dim)
	}
	return out, nil
}

func deterministicVector(text string, dim int) []float64 {
	vec := make([]float64, dim)
	runes := []rune(strings.ToLower(text))
	if len(runes) == 0 {
		vec[0] = 1
		return vec
	}
	for i := 0; i < len(runes); i++ {
		var b byte = byte(runes[i])
		vec[int(b)%dim] += 1
		if i+1 < len(runes) {
			h := int(runes[i])*31 + int(runes[i+1])
			if h < 0 {
				h = -h
			}
			vec[h%dim] += 0.5
		}
	}
	var norm float64
	for _, v := range vec {
		norm += v * v
	}
	if norm == 0 {
		vec[0] = 1
		return vec
	}
	norm = math.Sqrt(norm)
	for i := range vec {
		vec[i] /= norm
	}
	return vec
}

// uniqueIntegrationID 生成互不冲突的用户 ID，避免与既有数据或重跑残留交叉。
func uniqueIntegrationID(base uint) uint {
	return base + uint(time.Now().UnixNano()%1_000_000)*10
}

func newIntegrationStore(t *testing.T) (*qdrantVectorStore, *qdrant.Client, func()) {
	t.Helper()
	cfg := qdrantIntegrationConfig(t)
	vs, err := NewVectorStore(cfg)
	if err != nil {
		t.Fatalf("NewVectorStore: %v", err)
	}
	store := vs.(*qdrantVectorStore)
	client, err := qdrant.NewClient(&qdrant.Config{
		Host: cfg.QdrantHost, Port: cfg.QdrantPort, APIKey: cfg.QdrantAPIKey, UseTLS: cfg.QdrantUseTLS,
		SkipCompatibilityCheck: true,
	})
	if err != nil {
		t.Fatalf("qdrant.NewClient: %v", err)
	}
	cleanup := func() {
		_ = client.Close()
	}
	return store, client, cleanup
}

func TestQdrantIntegrationLifecycle(t *testing.T) {
	store, client, cleanup := newIntegrationStore(t)
	defer cleanup()

	userID := uniqueIntegrationID(420000)
	emb := &deterministicEmbedder{dim: 16}
	spec := EmbeddingSpec{Embedder: emb, Identity: "integration/model-v1", Dimension: 16}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	t.Run("ensure_collection_and_versioning", func(t *testing.T) {
		if err := store.EnsureCollection(ctx, userID, emb, spec); err != nil {
			t.Fatalf("EnsureCollection: %v", err)
		}
		collection := userCollectionName(userID, spec)
		exists, err := client.CollectionExists(ctx, collection)
		if err != nil || !exists {
			t.Fatalf("expected collection %s to exist: exists=%v err=%v", collection, exists, err)
		}
		spec2 := EmbeddingSpec{Embedder: emb, Identity: "integration/model-v2", Dimension: 16}
		if err := store.EnsureCollection(ctx, userID, emb, spec2); err != nil {
			t.Fatalf("EnsureCollection v2: %v", err)
		}
		if userCollectionName(userID, spec) == userCollectionName(userID, spec2) {
			t.Fatal("different embedding identity must create versioned collection")
		}
	})

	// 2. 批量 upsert（> vectorStoreBatchSize 触发多批）+ 整数 metadata
	sourceA := userID + 1
	sourceB := userID + 2
	var docs []*schema.Document
	for i := 0; i < 25; i++ {
		sourceID := sourceA
		if i >= 13 {
			sourceID = sourceB
		}
		content := fmt.Sprintf("alpha-doc-%d zebra topic for source %d", i, sourceID)
		if i == 0 {
			content = "quantum entanglement carburetor unique phrase omega"
		}
		docs = append(docs, &schema.Document{
			Content: content,
			MetaData: map[string]any{
				"source_id":       uint(sourceID),
				"parent_block_id": uint(i),
				"child_index":     i,
				"chapter_path":    []any{"章", "节"},
				"heading":         "H",
				"user_id":         userID,
			},
		})
	}
	t.Run("batch_upsert_and_integer_metadata", func(t *testing.T) {
		if err := store.Store(ctx, userID, docs, emb, spec); err != nil {
			t.Fatalf("Store: %v", err)
		}
		collection := userCollectionName(userID, spec)
		n, err := client.Count(ctx, &qdrant.CountPoints{CollectionName: collection, Exact: qdrant.PtrOf(true)})
		if err != nil || n != 25 {
			t.Fatalf("expected 25 points, got %d err=%v", n, err)
		}
		points, err := client.Get(ctx, &qdrant.GetPoints{
			CollectionName: collection,
			Ids:            []*qdrant.PointId{qdrant.NewIDUUID(docs[0].ID)},
			WithPayload:    qdrant.NewWithPayload(true),
		})
		if err != nil || len(points) != 1 {
			t.Fatalf("Get point: len=%d err=%v", len(points), err)
		}
		fields := points[0].Payload["metadata"].GetStructValue().Fields
		if fields["source_id"].GetIntegerValue() != int64(sourceA) || fields["source_id"].GetDoubleValue() != 0 {
			t.Fatalf("source_id not IntegerValue: %v", fields["source_id"])
		}
		if fields["user_id"].GetIntegerValue() != int64(userID) {
			t.Fatalf("user_id not IntegerValue: %v", fields["user_id"])
		}
		if _, ok := docs[0].MetaData["user_id"].(int64); !ok {
			t.Fatalf("metadata not normalized: %T", docs[0].MetaData["user_id"])
		}
	})

	t.Run("dense_retrieve_and_source_filter", func(t *testing.T) {
		// 无过滤检索应能命中 quantum 文档并展平 metadata
		got, err := store.Retrieve(ctx, userID, "quantum entanglement carburetor", emb, spec, 5, nil)
		if err != nil {
			t.Fatalf("Retrieve: %v", err)
		}
		if len(got) == 0 {
			t.Fatal("expected retrieve results")
		}
		var found bool
		for _, d := range got {
			if d.ID == docs[0].ID {
				found = true
			}
			if _, ok := d.MetaData["source_id"]; !ok {
				t.Fatalf("metadata not flattened: %#v", d.MetaData)
			}
		}
		// quantum 文档属于 sourceA；允许 topK 范围内其它文档覆盖，但必须命中
		if !found {
			t.Fatalf("expected quantum doc %s in top results", docs[0].ID)
		}
		// 过滤 sourceB：不得返回 sourceA 文档
		gotB, err := store.Retrieve(ctx, userID, "quantum entanglement carburetor", emb, spec, 25, []uint{sourceB})
		if err != nil {
			t.Fatalf("Retrieve source filter: %v", err)
		}
		if len(gotB) == 0 {
			t.Fatal("expected sourceB retrieve results")
		}
		for _, d := range gotB {
			if sid, ok := numericUint(d.MetaData["source_id"]); !ok || sid != sourceB {
				t.Fatalf("source filter leaked doc: source_id=%v", d.MetaData["source_id"])
			}
		}
	})

	t.Run("delete_by_source", func(t *testing.T) {
		if err := store.DeleteBySourceID(ctx, userID, sourceA); err != nil {
			t.Fatalf("DeleteBySourceID: %v", err)
		}
		collection := userCollectionName(userID, spec)
		n, err := client.Count(ctx, &qdrant.CountPoints{CollectionName: collection, Exact: qdrant.PtrOf(true)})
		if err != nil {
			t.Fatal(err)
		}
		if n != 12 {
			t.Fatalf("expected 12 points for sourceB after deleting sourceA, got %d", n)
		}
		got, err := store.Retrieve(ctx, userID, "quantum entanglement carburetor", emb, spec, 25, []uint{sourceA})
		if err != nil {
			t.Fatalf("Retrieve after delete: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("deleted source still returned %d docs", len(got))
		}
	})

	t.Run("drop_user_collection_across_versions", func(t *testing.T) {
		spec2 := EmbeddingSpec{Embedder: emb, Identity: "integration/model-v2", Dimension: 16}
		if err := store.EnsureCollection(ctx, userID, emb, spec2); err != nil {
			t.Fatalf("EnsureCollection v2: %v", err)
		}
		// 另一个用户集合必须保留
		otherUser := userID + 100000
		if err := store.Store(ctx, otherUser, []*schema.Document{{
			Content: "other user doc", MetaData: map[string]any{"source_id": uint(9), "parent_block_id": uint(1), "child_index": 1},
		}}, emb, spec); err != nil {
			t.Fatalf("store other user: %v", err)
		}
		defer func() { _ = store.DropUserCollection(context.Background(), otherUser) }()

		if err := store.DropUserCollection(ctx, userID); err != nil {
			t.Fatalf("DropUserCollection: %v", err)
		}
		colls, err := client.ListCollections(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range colls {
			if isUserCollection(userID, c) {
				t.Fatalf("user collection not dropped: %s", c)
			}
		}
		if exists, err := client.CollectionExists(ctx, userCollectionName(otherUser, spec)); err != nil || !exists {
			t.Fatalf("other user's collection must survive: exists=%v err=%v", exists, err)
		}
	})

	t.Run("cache_and_concurrency_lock", func(t *testing.T) {
		user2 := uniqueIntegrationID(430000)
		emb2 := &deterministicEmbedder{dim: 16}
		specA := EmbeddingSpec{Embedder: emb2, Identity: "model-a", Dimension: 16}
		specB := EmbeddingSpec{Embedder: emb2, Identity: "model-b", Dimension: 16}

		idxA, err := store.getIndexer(ctx, user2, emb2, specA)
		if err != nil {
			t.Fatal(err)
		}
		idxA2, _ := store.getIndexer(ctx, user2, emb2, specA)
		if idxA != idxA2 {
			t.Fatal("indexer cache should reuse same component for same key")
		}
		_, err = store.getIndexer(ctx, user2, emb2, specB)
		if err != nil {
			t.Fatal(err)
		}
		store.mu.Lock()
		user2Indexers := 0
		for k := range store.indexers {
			if k.userID == user2 {
				user2Indexers++
			}
		}
		store.mu.Unlock()
		if user2Indexers != 1 {
			t.Fatalf("expected only current component cached, got %d", user2Indexers)
		}

		// 维度缺省时通过真实 Embedder 输出探测并缓存
		probe := &deterministicEmbedder{dim: 16}
		resolved, err := store.resolveSpec(ctx, user2, probe, EmbeddingSpec{Identity: "model-probe"})
		if err != nil || resolved.Dimension != 16 {
			t.Fatalf("resolveSpec: %+v err=%v", resolved, err)
		}
		before := probe.calls
		if _, err := store.resolveSpec(ctx, user2, probe, EmbeddingSpec{Identity: "model-probe"}); err != nil {
			t.Fatal(err)
		}
		if probe.calls != before {
			t.Fatal("resolved dimension should be cached without a second probe")
		}

		// 同用户互斥：Ingest 持锁时 Drop 必须阻塞
		if err := store.EnsureCollection(ctx, user2, emb2, specA); err != nil {
			t.Fatal(err)
		}
		unlock := store.LockUser(user2)
		dropDone := make(chan error, 1)
		go func() { dropDone <- store.DropUserCollection(ctx, user2) }()
		select {
		case err := <-dropDone:
			t.Fatalf("DropUserCollection completed while user lock held: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		unlock()
		select {
		case err := <-dropDone:
			if err != nil {
				t.Fatalf("DropUserCollection after unlock: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("DropUserCollection did not proceed after unlock")
		}

		// 不同用户互不阻塞
		lockA := store.LockUser(user2)
		done := make(chan struct{})
		go func() {
			l := store.LockUser(user2 + 7)
			l()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("different user was blocked by global lock")
		}
		lockA()
	})
}
