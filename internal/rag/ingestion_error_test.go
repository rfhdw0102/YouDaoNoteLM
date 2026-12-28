package rag

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/cloudwego/eino/schema"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
)

type acErrSourceRepo struct {
	repository.SourceRepository
	source  *entity.Source
	updates []acErrStatusUpdate
}

type acErrStatusUpdate struct {
	status string
	msg    string
}

func (r *acErrSourceRepo) FindByID(id uint) (*entity.Source, error) {
	if r.source == nil || r.source.ID != id {
		return nil, nil
	}
	return r.source, nil
}

func (r *acErrSourceRepo) UpdateStatus(id uint, status string, msg string) error {
	r.updates = append(r.updates, acErrStatusUpdate{status: status, msg: msg})
	return nil
}

func (r *acErrSourceRepo) SetVectorized(id uint) error { return nil }

type acErrParentRepo struct {
	repository.ParentBlockRepository
}

func (r *acErrParentRepo) BatchCreate(blocks []entity.ParentBlock) error {
	for i := range blocks {
		blocks[i].ID = uint(i + 1)
	}
	return nil
}

type acErrVectorStore struct {
	VectorStore
	ingestErr error
}

func (v *acErrVectorStore) LockUserContext(ctx context.Context, _ uint) (context.Context, func()) {
	return ctx, func() {}
}

func (v *acErrVectorStore) Ingest(_ context.Context, _ uint, _ []*schema.Document, _ embedding.Embedder, _ EmbeddingSpec) error {
	return v.ingestErr
}

func acErrOverdueError() error {
	return errors.New("写入向量库失败: 写入 Qdrant 失败 (batch 0-2): [batchUpsert] embedding failed, error, status code: 400, status: 400 Bad Request, message: Access denied, please make sure your account is in good standing. For details, see: https://help.aliyun.com/zh/model-studio/error-code#overdue-payment")
}

func acErrNewIngestionService(t *testing.T, ingestErr error) (IngestionService, *acErrSourceRepo) {
	t.Helper()
	sourceRepo := &acErrSourceRepo{source: &entity.Source{
		BaseEntity:      entity.BaseEntity{ID: 1},
		UserID:          42,
		NotebookID:      7,
		Name:            "测试资料",
		Type:            "note",
		Status:          "ready",
		MarkdownContent: "# 标题\n\n这是一段用于入库测试的中文正文内容。",
	}}
	provider := func(context.Context, uint) (EmbeddingSpec, error) {
		return EmbeddingSpec{Identity: "ac-err-test", Dimension: 3}, nil
	}
	return NewIngestionService(sourceRepo, &acErrParentRepo{}, provider, &acErrVectorStore{ingestErr: ingestErr}), sourceRepo
}

func acErrLastFailedUpdate(t *testing.T, repo *acErrSourceRepo) acErrStatusUpdate {
	t.Helper()
	for i := len(repo.updates) - 1; i >= 0; i-- {
		if repo.updates[i].status == "failed" {
			return repo.updates[i]
		}
	}
	t.Fatalf("no failed status update captured: %#v", repo.updates)
	return acErrStatusUpdate{}
}

func acErrAssertNoRawUpstream(t *testing.T, message string) {
	t.Helper()
	for _, forbidden := range []string{"https://", "Access denied", "[batchUpsert]", "overdue-payment", "status code:", "help.aliyun.com", "10.0.0.1", "dial tcp", "connection refused"} {
		if strings.Contains(message, forbidden) {
			t.Fatalf("persisted message %q contains forbidden token %q", message, forbidden)
		}
	}
}

func TestAC_ERR_04_IngestFailurePersistsClassifiedChineseMessage(t *testing.T) {
	// AC-ERR-04
	svc, repo := acErrNewIngestionService(t, acErrOverdueError())
	if err := svc.IngestSingle(context.Background(), 1); err == nil {
		t.Fatal("expected ingestion to fail")
	}
	update := acErrLastFailedUpdate(t, repo)
	if !strings.Contains(update.msg, "欠费") && !strings.Contains(update.msg, "额度") {
		t.Fatalf("persisted message = %q, want quota guidance", update.msg)
	}
	acErrAssertNoRawUpstream(t, update.msg)
}

func TestAC_ERR_04_IngestUnknownFailurePersistsSafeFallback(t *testing.T) {
	// AC-ERR-04
	svc, repo := acErrNewIngestionService(t, fmt.Errorf("写入向量库失败: %w", errors.New("dial tcp 10.0.0.1:6379: connection refused")))
	if err := svc.IngestSingle(context.Background(), 1); err == nil {
		t.Fatal("expected ingestion to fail")
	}
	update := acErrLastFailedUpdate(t, repo)
	if !strings.Contains(update.msg, "文档入库失败") || !strings.Contains(update.msg, "请稍后重试") {
		t.Fatalf("persisted message = %q, want document-ingestion fallback", update.msg)
	}
	acErrAssertNoRawUpstream(t, update.msg)
}

func TestAC_ERR_04_IngestSuccessClearsPreviousErrorMessage(t *testing.T) {
	// AC-ERR-04
	svc, repo := acErrNewIngestionService(t, nil)
	if err := svc.IngestSingle(context.Background(), 1); err != nil {
		t.Fatalf("IngestSingle: %v", err)
	}
	if len(repo.updates) < 2 {
		t.Fatalf("expected processing and ready updates, got %#v", repo.updates)
	}
	for _, update := range repo.updates {
		if update.msg != "" {
			t.Fatalf("success path persisted non-empty error message: %#v", repo.updates)
		}
	}
	if repo.updates[len(repo.updates)-1].status != "ready" {
		t.Fatalf("last update = %#v, want ready", repo.updates[len(repo.updates)-1])
	}
}
