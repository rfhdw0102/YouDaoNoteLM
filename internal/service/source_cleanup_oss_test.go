package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"mime/multipart"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/rag"
	"YoudaoNoteLm/internal/repository"
	"YoudaoNoteLm/internal/service/external/storage"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

// AC-OSS-02 删除 source / 笔记本联动清理 MinIO 原文件 验收测试
// 契约：全部删除入口走统一清理（向量 → parent_blocks → 摘要缓存 → DB 软删 → 对象清理），
// 仅 FilePath 为 uploads/ 前缀且无其它活跃引用时才删除对象；单条失败仅记日志继续，DB 软删失败返回错误且不删对象。

// ===== 有序调用记录 =====

type ossRecorder struct {
	mu     sync.Mutex
	events []string
}

func (r *ossRecorder) add(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, fmt.Sprintf(format, args...))
}

func (r *ossRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.events...)
}

func ossCountExact(events []string, want string) int {
	n := 0
	for _, e := range events {
		if e == want {
			n++
		}
	}
	return n
}

func ossRequireOrder(t *testing.T, events []string, wants ...string) {
	t.Helper()
	pos := 0
	for _, want := range wants {
		found := -1
		for i := pos; i < len(events); i++ {
			if events[i] == want {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("事件顺序不符合：在已匹配位置 %d 之后未找到 %q；全部事件=%v", pos, want, events)
		}
		pos = found + 1
	}
}

func ossRequireEventsEqual(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("事件序列长度=%d，期望 %d\ngot:  %v\nwant: %v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("事件序列第 %d 项=%q，期望 %q\ngot:  %v\nwant: %v", i, got[i], want[i], got, want)
		}
	}
}

func ossBizCode(err error) (int, bool) {
	var be *bizerrors.BizError
	if stderrors.As(err, &be) {
		return be.Code, true
	}
	return 0, false
}

// ===== fake: SourceRepository =====

type ossFakeSourceRepo struct {
	repository.SourceRepository
	rec *ossRecorder

	mu      sync.Mutex
	records map[uint]*entity.Source

	findCalls int

	deleteErr           error
	deleteErrByID       map[uint]error
	batchErr            error
	deleteByNotebookErr error

	countErr        error
	failedErr       error
	listErr         error
	listErrByOffset map[int]error

	deleteFailedByNotebookCalls int
}

func newOSSFakeSourceRepo(rec *ossRecorder, sources ...*entity.Source) *ossFakeSourceRepo {
	r := &ossFakeSourceRepo{
		rec:             rec,
		records:         make(map[uint]*entity.Source),
		deleteErrByID:   make(map[uint]error),
		listErrByOffset: make(map[int]error),
	}
	for _, s := range sources {
		cp := *s
		r.records[s.ID] = &cp
	}
	return r
}

func (r *ossFakeSourceRepo) FindByID(id uint) (*entity.Source, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.findCalls++
	rec, ok := r.records[id]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (r *ossFakeSourceRepo) Delete(id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.Delete(%d)", id)
	if err, ok := r.deleteErrByID[id]; ok {
		return err
	}
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.records, id)
	return nil
}

func (r *ossFakeSourceRepo) BatchDelete(ids []uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.BatchDelete(%v)", ids)
	if r.batchErr != nil {
		return r.batchErr
	}
	for _, id := range ids {
		delete(r.records, id)
	}
	return nil
}

func (r *ossFakeSourceRepo) DeleteByNotebookID(notebookID uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.DeleteByNotebookID(%d)", notebookID)
	if r.deleteByNotebookErr != nil {
		return r.deleteByNotebookErr
	}
	for id, rec := range r.records {
		if rec.NotebookID == notebookID {
			delete(r.records, id)
		}
	}
	return nil
}

func (r *ossFakeSourceRepo) CountActiveByFilePath(filePath string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.CountActiveByFilePath(%s)", filePath)
	if r.countErr != nil {
		return 0, r.countErr
	}
	var n int64
	for _, rec := range r.records {
		if rec.FilePath == filePath {
			n++
		}
	}
	return n, nil
}

func (r *ossFakeSourceRepo) FindFailedByNotebook(userID, notebookID uint) ([]*entity.Source, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.FindFailedByNotebook(%d,%d)", userID, notebookID)
	if r.failedErr != nil {
		return nil, r.failedErr
	}
	var out []*entity.Source
	for _, rec := range r.records {
		if rec.UserID == userID && rec.NotebookID == notebookID && rec.Status == "failed" {
			cp := *rec
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *ossFakeSourceRepo) DeleteFailedByNotebook(userID, notebookID uint) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.DeleteFailedByNotebook(%d,%d)", userID, notebookID)
	r.deleteFailedByNotebookCalls++
	return 0, nil
}

func (r *ossFakeSourceRepo) ListByNotebook(userID, notebookID uint, keyword string, offset, limit int) ([]*entity.Source, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("repo.ListByNotebook(user=%d,notebook=%d,keyword=%q,offset=%d,limit=%d)", userID, notebookID, keyword, offset, limit)
	if r.listErr != nil {
		return nil, 0, r.listErr
	}
	if err, ok := r.listErrByOffset[offset]; ok {
		return nil, 0, err
	}
	var matched []*entity.Source
	for _, rec := range r.records {
		if rec.UserID != userID || rec.NotebookID != notebookID {
			continue
		}
		if keyword != "" && !strings.Contains(rec.Name, keyword) {
			continue
		}
		cp := *rec
		matched = append(matched, &cp)
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].ID < matched[j].ID })
	total := int64(len(matched))
	if offset < 0 {
		offset = 0
	}
	if offset >= len(matched) {
		return []*entity.Source{}, total, nil
	}
	end := len(matched)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return matched[offset:end], total, nil
}

func (r *ossFakeSourceRepo) activeIDs() []uint {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]uint, 0, len(r.records))
	for id := range r.records {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// ===== fake: ParentBlockRepository =====

type ossFakeParentRepo struct {
	repository.ParentBlockRepository
	rec *ossRecorder

	mu                sync.Mutex
	deleteErr         error
	deleteErrBySource map[uint]error
}

func (r *ossFakeParentRepo) DeleteBySourceID(sourceID uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.add("parent.DeleteBySourceID(%d)", sourceID)
	if err, ok := r.deleteErrBySource[sourceID]; ok {
		return err
	}
	return r.deleteErr
}

// ===== fake: FileStorage =====

type ossFakeStorage struct {
	rec *ossRecorder

	mu              sync.Mutex
	deleted         []string
	deleteErr       error
	deleteErrByPath map[string]error
}

func (f *ossFakeStorage) Upload(file *multipart.FileHeader) (string, error) { return "", nil }

func (f *ossFakeStorage) UploadBytes(objectName string, data []byte, contentType string) error {
	return nil
}

func (f *ossFakeStorage) Download(filePath string) ([]byte, error) { return nil, nil }

func (f *ossFakeStorage) Delete(filePath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, filePath)
	f.rec.add("storage.Delete(%s)", filePath)
	if err, ok := f.deleteErrByPath[filePath]; ok {
		return err
	}
	return f.deleteErr
}

func (f *ossFakeStorage) GetPresignedURL(filePath string, expiry time.Duration) (string, error) {
	return "", nil
}

func (f *ossFakeStorage) deletedPaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleted...)
}

// ===== fake: rag.IngestionService =====

type ossFakeIngestion struct {
	rec *ossRecorder

	mu                sync.Mutex
	deleteErr         error
	deleteErrBySource map[uint]error
	deletes           []string
}

func (f *ossFakeIngestion) Ingest(ctx context.Context, sourceIDs []uint) error { return nil }

func (f *ossFakeIngestion) IngestSingle(ctx context.Context, sourceID uint) error { return nil }

func (f *ossFakeIngestion) DeleteSource(ctx context.Context, userID uint, sourceID uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, fmt.Sprintf("%d:%d", userID, sourceID))
	f.rec.add("DeleteSource(user=%d,source=%d)", userID, sourceID)
	if err, ok := f.deleteErrBySource[sourceID]; ok {
		return err
	}
	return f.deleteErr
}

func (f *ossFakeIngestion) DropUserCollection(ctx context.Context, userID uint) error { return nil }

func (f *ossFakeIngestion) deletedTargets() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deletes...)
}

// ===== fake: NotebookRepository / ConversationRepository / MessageRepository =====

type ossFakeNotebookRepo struct {
	repository.NotebookRepository
	rec *ossRecorder

	mu        sync.Mutex
	notebooks map[uint]*entity.Notebook
	findErr   error
	deleteErr error
	deleted   []uint
}

func (r *ossFakeNotebookRepo) FindByID(id uint) (*entity.Notebook, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.findErr != nil {
		return nil, r.findErr
	}
	nb, ok := r.notebooks[id]
	if !ok {
		return nil, nil
	}
	cp := *nb
	return &cp, nil
}

func (r *ossFakeNotebookRepo) Delete(id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleted = append(r.deleted, id)
	r.rec.add("notebook.Delete(%d)", id)
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.notebooks, id)
	return nil
}

type ossFakeConversationRepo struct {
	repository.ConversationRepository
	rec *ossRecorder
}

func (r *ossFakeConversationRepo) FindByNotebookID(notebookID uint) ([]*entity.Conversation, error) {
	r.rec.add("conversation.FindByNotebookID(%d)", notebookID)
	return nil, nil
}

func (r *ossFakeConversationRepo) DeleteByNotebookID(notebookID uint) error {
	r.rec.add("conversation.DeleteByNotebookID(%d)", notebookID)
	return nil
}

type ossFakeMessageRepo struct {
	repository.MessageRepository
	rec *ossRecorder
}

func (r *ossFakeMessageRepo) DeleteByConversationID(conversationID uint) error {
	r.rec.add("message.DeleteByConversationID(%d)", conversationID)
	return nil
}

// ===== 语法完整性断言 =====

var (
	_ storage.FileStorage         = (*ossFakeStorage)(nil)
	_ rag.IngestionService        = (*ossFakeIngestion)(nil)
	_ repository.SourceRepository = (*ossFakeSourceRepo)(nil)
)

// ===== 测试辅助 =====

const (
	ossUserID     uint = 1
	ossOtherUser  uint = 2
	ossNotebookID uint = 11
)

func ossSource(id, userID, notebookID uint, filePath string) *entity.Source {
	return &entity.Source{
		BaseEntity: entity.BaseEntity{ID: id},
		UserID:     userID,
		NotebookID: notebookID,
		Name:       fmt.Sprintf("source-%d", id),
		Type:       "file",
		FilePath:   filePath,
		Status:     "ready",
		Vectorized: false,
	}
}

type ossFixture struct {
	rec         *ossRecorder
	repo        *ossFakeSourceRepo
	parent      *ossFakeParentRepo
	fs          *ossFakeStorage
	ing         *ossFakeIngestion
	nbRepo      *ossFakeNotebookRepo
	convRepo    *ossFakeConversationRepo
	msgRepo     *ossFakeMessageRepo
	svc         SourceService
	notebookSvc NotebookService
}

func newOSSSourceFixture(sources ...*entity.Source) *ossFixture {
	rec := &ossRecorder{}
	f := &ossFixture{
		rec:      rec,
		repo:     newOSSFakeSourceRepo(rec, sources...),
		parent:   &ossFakeParentRepo{rec: rec, deleteErrBySource: map[uint]error{}},
		fs:       &ossFakeStorage{rec: rec, deleteErrByPath: map[string]error{}},
		ing:      &ossFakeIngestion{rec: rec, deleteErrBySource: map[uint]error{}},
		nbRepo:   &ossFakeNotebookRepo{rec: rec, notebooks: map[uint]*entity.Notebook{}},
		convRepo: &ossFakeConversationRepo{rec: rec},
		msgRepo:  &ossFakeMessageRepo{rec: rec},
	}
	f.svc = NewSourceService(f.repo, f.fs, f.ing, nil, f.parent)
	f.notebookSvc = NewNotebookService(f.nbRepo, f.repo, f.convRepo, f.msgRepo, f.ing, nil, nil, f.parent, f.fs)
	return f
}

// ===== AC-OSS-02：DeleteForUser 单删 =====

func TestOss02_DeleteForUserCleanupOrder(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000000-abcdef12.pdf"
	f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, fp))

	if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
		t.Fatalf("DeleteForUser 应成功，实际 err=%v", err)
	}
	ossRequireEventsEqual(t, f.rec.snapshot(), []string{
		"DeleteSource(user=1,source=10)",
		"parent.DeleteBySourceID(10)",
		"repo.Delete(10)",
		"repo.CountActiveByFilePath(" + fp + ")",
		"storage.Delete(" + fp + ")",
	})
	if got := f.repo.activeIDs(); len(got) != 0 {
		t.Fatalf("DB 记录应被软删移除，剩余=%v", got)
	}
	if got := f.fs.deletedPaths(); len(got) != 1 || got[0] != fp {
		t.Fatalf("应删除对象 %q 恰 1 次，实际=%v", fp, got)
	}
}

func TestOss02_DeleteForUserCallsDeleteSourceEvenWhenNotVectorized(t *testing.T) {
	// # AC-OSS-02
	src := ossSource(10, ossUserID, ossNotebookID, "uploads/1700000000000-abcdef12.pdf")
	src.Vectorized = false
	f := newOSSSourceFixture(src)

	if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
		t.Fatalf("DeleteForUser 应成功，实际 err=%v", err)
	}
	if got := f.ing.deletedTargets(); len(got) != 1 || got[0] != "1:10" {
		t.Fatalf("Vectorized=false 时仍应无条件调用 DeleteSource(1,10) 1 次，实际=%v", got)
	}
}

func TestOss02_DeleteForUserKeepsObjectWhenOtherActiveReferenceExists(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000000-shared01.pdf"
	f := newOSSSourceFixture(
		ossSource(10, ossUserID, ossNotebookID, fp),
		ossSource(20, ossUserID, ossNotebookID, fp),
	)

	if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
		t.Fatalf("DeleteForUser 应成功，实际 err=%v", err)
	}
	events := f.rec.snapshot()
	if n := ossCountExact(events, "repo.CountActiveByFilePath("+fp+")"); n != 1 {
		t.Fatalf("应查询 CountActiveByFilePath 1 次，实际 %d 次；events=%v", n, events)
	}
	if got := f.fs.deletedPaths(); len(got) != 0 {
		t.Fatalf("仍有活跃引用时不应删除对象，实际=%v", got)
	}
	if got := f.repo.activeIDs(); len(got) != 1 || got[0] != 20 {
		t.Fatalf("仅应软删 source 10，剩余记录=%v", got)
	}
}

func TestOss02_DeleteForUserSkipsNonUploadsPaths(t *testing.T) {
	// # AC-OSS-02
	cases := []struct {
		name string
		path string
	}{
		{name: "empty_path", path: ""},
		{name: "avatar_path", path: "avatars/1.png"},
		{name: "tmp_path", path: "tmp/asr/0123456789abcdef0123456789abcdef_16k.wav"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, tc.path))
			if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
				t.Fatalf("DeleteForUser 应成功，实际 err=%v", err)
			}
			events := f.rec.snapshot()
			for _, e := range events {
				if strings.HasPrefix(e, "repo.CountActiveByFilePath(") {
					t.Fatalf("非 uploads/ 路径不应查询引用计数，events=%v", events)
				}
				if strings.HasPrefix(e, "storage.Delete(") {
					t.Fatalf("非 uploads/ 路径不应删除对象，events=%v", events)
				}
			}
			if got := f.repo.activeIDs(); len(got) != 0 {
				t.Fatalf("DB 记录应被软删，剩余=%v", got)
			}
		})
	}
}

func TestOss02_DeleteForUserFailureTolerance(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000000-abcdef12.pdf"

	t.Run("delete_source_error_continues", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, fp))
		f.ing.deleteErr = stderrors.New("qdrant down")
		if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
			t.Fatalf("向量删除失败不应阻塞删除，实际 err=%v", err)
		}
		ossRequireOrder(t, f.rec.snapshot(),
			"DeleteSource(user=1,source=10)",
			"parent.DeleteBySourceID(10)",
			"repo.Delete(10)",
			"repo.CountActiveByFilePath("+fp+")",
			"storage.Delete("+fp+")",
		)
	})

	t.Run("parent_error_continues", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, fp))
		f.parent.deleteErr = stderrors.New("parent delete failed")
		if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
			t.Fatalf("父块删除失败不应阻塞删除，实际 err=%v", err)
		}
		ossRequireOrder(t, f.rec.snapshot(),
			"DeleteSource(user=1,source=10)",
			"parent.DeleteBySourceID(10)",
			"repo.Delete(10)",
			"repo.CountActiveByFilePath("+fp+")",
			"storage.Delete("+fp+")",
		)
	})

	t.Run("storage_delete_error_still_succeeds", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, fp))
		f.fs.deleteErr = stderrors.New("minio down")
		if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
			t.Fatalf("对象删除失败接口仍应返回成功，实际 err=%v", err)
		}
		ossRequireOrder(t, f.rec.snapshot(),
			"repo.Delete(10)",
			"repo.CountActiveByFilePath("+fp+")",
			"storage.Delete("+fp+")",
		)
	})

	t.Run("count_error_skips_storage_delete", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, fp))
		f.repo.countErr = stderrors.New("count query failed")
		if err := f.svc.DeleteForUser(ossUserID, 10); err != nil {
			t.Fatalf("引用计数查询失败接口仍应返回成功，实际 err=%v", err)
		}
		if got := f.fs.deletedPaths(); len(got) != 0 {
			t.Fatalf("引用计数查询失败时不应删除对象，实际=%v", got)
		}
		if n := ossCountExact(f.rec.snapshot(), "repo.CountActiveByFilePath("+fp+")"); n != 1 {
			t.Fatalf("应尝试查询引用计数 1 次，实际 %d 次", n)
		}
	})

	t.Run("db_delete_error_returns_and_skips_objects", func(t *testing.T) {
		dbErr := stderrors.New("db delete failed")
		f := newOSSSourceFixture(ossSource(10, ossUserID, ossNotebookID, fp))
		f.repo.deleteErr = dbErr
		err := f.svc.DeleteForUser(ossUserID, 10)
		if !stderrors.Is(err, dbErr) {
			t.Fatalf("DB 软删失败应返回该错误，实际 err=%v", err)
		}
		events := f.rec.snapshot()
		if n := ossCountExact(events, "repo.CountActiveByFilePath("+fp+")"); n != 0 {
			t.Fatalf("DB 软删失败后不应查询引用计数，实际 %d 次", n)
		}
		if got := f.fs.deletedPaths(); len(got) != 0 {
			t.Fatalf("DB 软删失败后不应删除对象，实际=%v", got)
		}
	})
}

func TestOss02_DeleteForUserNotFoundAndForbiddenZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000000-abcdef12.pdf"
	f := newOSSSourceFixture(ossSource(10, ossOtherUser, ossNotebookID, fp))

	err := f.svc.DeleteForUser(ossUserID, 10)
	if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeForbidden {
		t.Fatalf("非本人删除应返回 403，实际 err=%v", err)
	}
	if events := f.rec.snapshot(); len(events) != 0 {
		t.Fatalf("403 不应有任何删除副作用，实际 events=%v", events)
	}

	err = f.svc.DeleteForUser(ossUserID, 999)
	if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeNotFound {
		t.Fatalf("删除不存在 source 应返回 404，实际 err=%v", err)
	}
	if events := f.rec.snapshot(); len(events) != 0 {
		t.Fatalf("404 不应有任何删除副作用，实际 events=%v", events)
	}
	if got := f.repo.activeIDs(); len(got) != 1 || got[0] != 10 {
		t.Fatalf("失败路径不应改动任何记录，剩余=%v", got)
	}
}

// ===== AC-OSS-02：BatchDeleteForUser =====

func TestOss02_BatchDeleteForUserIndependentPaths(t *testing.T) {
	// # AC-OSS-02
	const fpA = "uploads/1700000000001-aaaaaaaa.pdf"
	const fpB = "uploads/1700000000002-bbbbbbbb.pdf"
	f := newOSSSourceFixture(
		ossSource(1, ossUserID, ossNotebookID, fpA),
		ossSource(2, ossUserID, ossNotebookID, fpB),
	)

	if err := f.svc.BatchDeleteForUser(ossUserID, []uint{1, 2}); err != nil {
		t.Fatalf("BatchDeleteForUser 应成功，实际 err=%v", err)
	}
	events := f.rec.snapshot()
	if n := ossCountExact(events, "repo.BatchDelete([1 2])"); n != 1 {
		t.Fatalf("repo.BatchDelete 应以原始 ids [1 2] 调用恰 1 次，实际 %d 次；events=%v", n, events)
	}
	if n := ossCountExact(events, "DeleteSource(user=1,source=1)"); n != 1 {
		t.Fatalf("source 1 应调用 DeleteSource 1 次，实际 %d", n)
	}
	if n := ossCountExact(events, "DeleteSource(user=1,source=2)"); n != 1 {
		t.Fatalf("source 2 应调用 DeleteSource 1 次，实际 %d", n)
	}
	if n := ossCountExact(events, "parent.DeleteBySourceID(1)"); n != 1 {
		t.Fatalf("source 1 应调用 parent.DeleteBySourceID 1 次，实际 %d", n)
	}
	if n := ossCountExact(events, "parent.DeleteBySourceID(2)"); n != 1 {
		t.Fatalf("source 2 应调用 parent.DeleteBySourceID 1 次，实际 %d", n)
	}
	ossRequireOrder(t, events,
		"DeleteSource(user=1,source=1)",
		"DeleteSource(user=1,source=2)",
		"repo.BatchDelete([1 2])",
		"repo.CountActiveByFilePath("+fpA+")",
		"storage.Delete("+fpA+")",
		"repo.CountActiveByFilePath("+fpB+")",
		"storage.Delete("+fpB+")",
	)
	if got := f.fs.deletedPaths(); len(got) != 2 || got[0] != fpA || got[1] != fpB {
		t.Fatalf("应按首次出现顺序各删 1 次 [%s %s]，实际=%v", fpA, fpB, got)
	}
	if got := f.repo.activeIDs(); len(got) != 0 {
		t.Fatalf("批删后 DB 记录应清空，剩余=%v", got)
	}
}

func TestOss02_BatchDeleteForUserSharedFilePathDeletesObjectOnce(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000003-cccccccc.pdf"
	f := newOSSSourceFixture(
		ossSource(1, ossUserID, ossNotebookID, fp),
		ossSource(2, ossUserID, ossNotebookID, fp),
	)

	if err := f.svc.BatchDeleteForUser(ossUserID, []uint{1, 2}); err != nil {
		t.Fatalf("BatchDeleteForUser 应成功，实际 err=%v", err)
	}
	events := f.rec.snapshot()
	if n := ossCountExact(events, "repo.BatchDelete([1 2])"); n != 1 {
		t.Fatalf("repo.BatchDelete 应恰 1 次，实际 %d 次", n)
	}
	if n := ossCountExact(events, "repo.CountActiveByFilePath("+fp+")"); n != 1 {
		t.Fatalf("共享路径应在全部软删后只查询 1 次（按 filePath 去重），实际 %d 次；events=%v", n, events)
	}
	if got := f.fs.deletedPaths(); len(got) != 1 || got[0] != fp {
		t.Fatalf("共享路径应在计数为 0 后只删 1 次，实际=%v", got)
	}
}

func TestOss02_BatchDeleteForUserKeepsPathStillReferenced(t *testing.T) {
	// # AC-OSS-02
	const fpReused = "uploads/1700000000004-dddddddd.pdf"
	const fpLonely = "uploads/1700000000005-eeeeeeee.pdf"
	f := newOSSSourceFixture(
		ossSource(1, ossUserID, ossNotebookID, fpReused),
		ossSource(2, ossUserID, ossNotebookID, fpLonely),
		ossSource(3, ossUserID, 99, fpReused),
	)

	if err := f.svc.BatchDeleteForUser(ossUserID, []uint{1, 2}); err != nil {
		t.Fatalf("BatchDeleteForUser 应成功，实际 err=%v", err)
	}
	if got := f.fs.deletedPaths(); len(got) != 1 || got[0] != fpLonely {
		t.Fatalf("批外仍引用的路径不应删除、无引用路径应删除，实际 deleted=%v", got)
	}
	if got := f.repo.activeIDs(); len(got) != 1 || got[0] != 3 {
		t.Fatalf("批外 source 3 应保留，剩余=%v", got)
	}
}

func TestOss02_BatchDeleteForUserEmptyIDsZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	f := newOSSSourceFixture(ossSource(1, ossUserID, ossNotebookID, "uploads/1700000000006-ffffffff.pdf"))

	if err := f.svc.BatchDeleteForUser(ossUserID, []uint{}); err != nil {
		t.Fatalf("空 ids 批量删除应返回 nil，实际 err=%v", err)
	}
	if events := f.rec.snapshot(); len(events) != 0 {
		t.Fatalf("空 ids 不应有任何副作用，实际 events=%v", events)
	}
	if got := f.repo.activeIDs(); len(got) != 1 {
		t.Fatalf("空 ids 不应删除记录，剩余=%v", got)
	}
}

func TestOss02_BatchDeleteForUserForbiddenAndNotFoundZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000007-12345678.pdf"

	t.Run("contains_other_owner", func(t *testing.T) {
		f := newOSSSourceFixture(
			ossSource(1, ossUserID, ossNotebookID, fp),
			ossSource(2, ossOtherUser, ossNotebookID, fp),
		)
		err := f.svc.BatchDeleteForUser(ossUserID, []uint{1, 2})
		if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeForbidden {
			t.Fatalf("含他人 source 应返回 403，实际 err=%v", err)
		}
		if events := f.rec.snapshot(); len(events) != 0 {
			t.Fatalf("403 不应有任何删除副作用（含 DeleteSource/parent/Delete/BatchDelete/Count/storage.Delete），实际 events=%v", events)
		}
		if got := f.repo.activeIDs(); len(got) != 2 {
			t.Fatalf("403 不应删除记录，剩余=%v", got)
		}
	})

	t.Run("all_missing", func(t *testing.T) {
		f := newOSSSourceFixture()
		err := f.svc.BatchDeleteForUser(ossUserID, []uint{901, 902})
		if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeNotFound {
			t.Fatalf("全部不存在应返回 404，实际 err=%v", err)
		}
		if events := f.rec.snapshot(); len(events) != 0 {
			t.Fatalf("404 不应有任何删除副作用，实际 events=%v", events)
		}
	})
}

func TestOss02_BatchDeleteForUserBatchDeleteErrorSkipsObjects(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000008-87654321.pdf"
	batchErr := stderrors.New("batch delete failed")
	f := newOSSSourceFixture(ossSource(1, ossUserID, ossNotebookID, fp))
	f.repo.batchErr = batchErr

	err := f.svc.BatchDeleteForUser(ossUserID, []uint{1})
	if !stderrors.Is(err, batchErr) {
		t.Fatalf("repo.BatchDelete 失败应返回该错误，实际 err=%v", err)
	}
	if got := f.fs.deletedPaths(); len(got) != 0 {
		t.Fatalf("DB 批量软删失败后不应删除对象，实际=%v", got)
	}
	if n := ossCountExact(f.rec.snapshot(), "repo.CountActiveByFilePath("+fp+")"); n != 0 {
		t.Fatalf("DB 批量软删失败后不应查询引用计数，实际 %d 次", n)
	}
}

func TestOss02_LegacyBatchDeleteUsesUnifiedCleanup(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000009-aaaaaaaa.pdf"
	const fp2 = "uploads/1700000000010-bbbbbbbb.pdf"

	t.Run("dedup_shared_path", func(t *testing.T) {
		f := newOSSSourceFixture(
			ossSource(1, ossUserID, ossNotebookID, fp),
			ossSource(2, ossUserID, ossNotebookID, fp),
			ossSource(3, ossUserID, ossNotebookID, fp2),
		)
		if err := f.svc.BatchDelete([]uint{1, 2, 3}); err != nil {
			t.Fatalf("旧方法 BatchDelete 应成功，实际 err=%v", err)
		}
		if n := ossCountExact(f.rec.snapshot(), "repo.BatchDelete([1 2 3])"); n != 1 {
			t.Fatalf("repo.BatchDelete 应恰 1 次，实际 %d 次", n)
		}
		if got := f.fs.deletedPaths(); len(got) != 2 || got[0] != fp || got[1] != fp2 {
			t.Fatalf("旧方法 BatchDelete 应按去重路径各删 1 次 [%s %s]，实际=%v", fp, fp2, got)
		}
		if got := f.ing.deletedTargets(); len(got) != 3 {
			t.Fatalf("旧方法 BatchDelete 应对 3 条 source 均调用 DeleteSource，实际=%v", got)
		}
	})

	t.Run("empty_ids", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(1, ossUserID, ossNotebookID, fp))
		if err := f.svc.BatchDelete([]uint{}); err != nil {
			t.Fatalf("旧方法空 ids 应返回 nil，实际 err=%v", err)
		}
		if events := f.rec.snapshot(); len(events) != 0 {
			t.Fatalf("旧方法空 ids 不应有任何副作用，实际 events=%v", events)
		}
	})

	t.Run("all_missing", func(t *testing.T) {
		f := newOSSSourceFixture()
		if err := f.svc.BatchDelete([]uint{801, 802}); err != nil {
			t.Fatalf("旧方法批量删除不存在记录应返回 nil，实际 err=%v", err)
		}
		if events := f.rec.snapshot(); len(events) != 0 {
			t.Fatalf("旧方法批量删除不存在记录不应有任何副作用，实际 events=%v", events)
		}
	})
}

func TestOss02_LegacyDeleteUsesUnifiedCleanup(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000011-cccccccc.pdf"

	t.Run("cleanup_one", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(5, ossUserID, ossNotebookID, fp))
		if err := f.svc.Delete(5); err != nil {
			t.Fatalf("旧方法 Delete 应成功，实际 err=%v", err)
		}
		ossRequireEventsEqual(t, f.rec.snapshot(), []string{
			"DeleteSource(user=1,source=5)",
			"parent.DeleteBySourceID(5)",
			"repo.Delete(5)",
			"repo.CountActiveByFilePath(" + fp + ")",
			"storage.Delete(" + fp + ")",
		})
	})

	t.Run("not_found", func(t *testing.T) {
		f := newOSSSourceFixture()
		err := f.svc.Delete(404)
		if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeNotFound {
			t.Fatalf("旧方法 Delete 不存在记录应返回 404，实际 err=%v", err)
		}
		if events := f.rec.snapshot(); len(events) != 0 {
			t.Fatalf("旧方法 Delete 不存在记录不应有副作用，实际 events=%v", events)
		}
	})
}

// ===== AC-OSS-02：DeleteFailed =====

func TestOss02_DeleteFailedNoFailedSourcesZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	f := newOSSSourceFixture(
		ossSource(1, ossUserID, ossNotebookID, "uploads/1700000000012-aaaaaaaa.pdf"),
		ossSource(2, ossUserID, ossNotebookID, "uploads/1700000000013-bbbbbbbb.pdf"),
	)

	deleted, err := f.svc.DeleteFailed(ossUserID, ossNotebookID)
	if err != nil || deleted != 0 {
		t.Fatalf("无 failed source 应返回 (0, nil)，实际=(%d, %v)", deleted, err)
	}
	ossRequireEventsEqual(t, f.rec.snapshot(), []string{
		"repo.FindFailedByNotebook(1,11)",
	})
	if n := f.repo.deleteFailedByNotebookCalls; n != 0 {
		t.Fatalf("不应再调用 DeleteFailedByNotebook，实际 %d 次", n)
	}
	if got := f.repo.activeIDs(); len(got) != 2 {
		t.Fatalf("无 failed source 不应删除任何记录，剩余=%v", got)
	}
}

func TestOss02_DeleteFailedCleansEachFailedSourceAndReturnsCount(t *testing.T) {
	// # AC-OSS-02
	const fpA = "uploads/1700000000014-aaaaaaaa.pdf"
	const fpB = "uploads/1700000000015-bbbbbbbb.pdf"
	const fpC = "uploads/1700000000016-cccccccc.pdf"
	failed1 := ossSource(1, ossUserID, ossNotebookID, fpA)
	failed1.Status = "failed"
	failed2 := ossSource(2, ossUserID, ossNotebookID, fpB)
	failed2.Status = "failed"
	ready := ossSource(3, ossUserID, ossNotebookID, fpC)
	ready.Status = "ready"
	otherNotebook := ossSource(4, ossUserID, 99, "uploads/1700000000017-dddddddd.pdf")
	otherNotebook.Status = "failed"

	f := newOSSSourceFixture(failed1, failed2, ready, otherNotebook)

	deleted, err := f.svc.DeleteFailed(ossUserID, ossNotebookID)
	if err != nil || deleted != 2 {
		t.Fatalf("2 条 failed source 应返回 (2, nil)，实际=(%d, %v)", deleted, err)
	}
	ossRequireEventsEqual(t, f.rec.snapshot(), []string{
		"repo.FindFailedByNotebook(1,11)",
		"DeleteSource(user=1,source=1)",
		"parent.DeleteBySourceID(1)",
		"repo.Delete(1)",
		"repo.CountActiveByFilePath(" + fpA + ")",
		"storage.Delete(" + fpA + ")",
		"DeleteSource(user=1,source=2)",
		"parent.DeleteBySourceID(2)",
		"repo.Delete(2)",
		"repo.CountActiveByFilePath(" + fpB + ")",
		"storage.Delete(" + fpB + ")",
	})
	if got := f.fs.deletedPaths(); len(got) != 2 || got[0] != fpA || got[1] != fpB {
		t.Fatalf("两条 failed source 的对象应各删 1 次 [%s %s]，实际=%v", fpA, fpB, got)
	}
	if got := f.repo.activeIDs(); len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Fatalf("非 failed / 其它笔记本的 source 不应受影响，剩余=%v", got)
	}
	if n := f.repo.deleteFailedByNotebookCalls; n != 0 {
		t.Fatalf("不应再调用 DeleteFailedByNotebook，实际 %d 次", n)
	}
}

func TestOss02_DeleteFailedSharedFilePathDeletesObjectOnce(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000018-eeeeeeee.pdf"
	f1 := ossSource(1, ossUserID, ossNotebookID, fp)
	f1.Status = "failed"
	f2 := ossSource(2, ossUserID, ossNotebookID, fp)
	f2.Status = "failed"
	f := newOSSSourceFixture(f1, f2)

	deleted, err := f.svc.DeleteFailed(ossUserID, ossNotebookID)
	if err != nil || deleted != 2 {
		t.Fatalf("共享路径的 2 条 failed source 应返回 (2, nil)，实际=(%d, %v)", deleted, err)
	}
	events := f.rec.snapshot()
	if n := ossCountExact(events, "repo.CountActiveByFilePath("+fp+")"); n != 2 {
		t.Fatalf("逐条 CleanupOne 应各查询一次引用计数，实际 %d 次；events=%v", n, events)
	}
	if got := f.fs.deletedPaths(); len(got) != 1 || got[0] != fp {
		t.Fatalf("共享路径应在最后一条软删后只删 1 次，实际=%v", got)
	}
	if got := f.repo.activeIDs(); len(got) != 0 {
		t.Fatalf("两条 failed source 均应被软删，剩余=%v", got)
	}
}

func TestOss02_DeleteFailedFindErrorZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	findErr := stderrors.New("find failed sources error")
	f1 := ossSource(1, ossUserID, ossNotebookID, "uploads/1700000000019-ffffffff.pdf")
	f1.Status = "failed"
	f := newOSSSourceFixture(f1)
	f.repo.failedErr = findErr

	deleted, err := f.svc.DeleteFailed(ossUserID, ossNotebookID)
	if deleted != 0 || !stderrors.Is(err, findErr) {
		t.Fatalf("FindFailedByNotebook 失败应返回 (0, err)，实际=(%d, %v)", deleted, err)
	}
	ossRequireEventsEqual(t, f.rec.snapshot(), []string{
		"repo.FindFailedByNotebook(1,11)",
	})
	if got := f.repo.activeIDs(); len(got) != 1 {
		t.Fatalf("查询失败不应删除记录，剩余=%v", got)
	}
}

func TestOss02_DeleteFailedPartialDBFailureCountsOnlySuccess(t *testing.T) {
	// # AC-OSS-02
	const fpA = "uploads/1700000000020-aaaaaaaa.pdf"
	const fpB = "uploads/1700000000021-bbbbbbbb.pdf"
	f1 := ossSource(1, ossUserID, ossNotebookID, fpA)
	f1.Status = "failed"
	f2 := ossSource(2, ossUserID, ossNotebookID, fpB)
	f2.Status = "failed"
	f := newOSSSourceFixture(f1, f2)
	f.repo.deleteErrByID[1] = stderrors.New("db delete 1 failed")

	deleted, err := f.svc.DeleteFailed(ossUserID, ossNotebookID)
	if err != nil || deleted != 1 {
		t.Fatalf("一条 DB 软删失败时另一条成功应返回 (1, nil)，实际=(%d, %v)", deleted, err)
	}
	if got := f.fs.deletedPaths(); len(got) != 1 || got[0] != fpB {
		t.Fatalf("仅成功软删的 source 2 对象应被删除，实际=%v", got)
	}
	if got := f.repo.activeIDs(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("DB 软删失败的 source 1 应保留，剩余=%v", got)
	}
}

// ===== AC-OSS-02：DeleteByNoteAndNotebook =====

func TestOss02_DeleteByNoteAndNotebookFindsNoteAndCleans(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000022-aaaaaaaa.md"
	note := ossSource(10, ossUserID, ossNotebookID, fp)
	note.Name = "我的笔记"
	note.Type = "note"
	fileSameTitle := ossSource(11, ossUserID, ossNotebookID, "uploads/1700000000023-bbbbbbbb.pdf")
	fileSameTitle.Name = "我的笔记"
	fileSameTitle.Type = "file"
	f := newOSSSourceFixture(note, fileSameTitle)

	if err := f.svc.DeleteByNoteAndNotebook(ossUserID, ossNotebookID, "我的笔记"); err != nil {
		t.Fatalf("DeleteByNoteAndNotebook 应成功，实际 err=%v", err)
	}
	ossRequireEventsEqual(t, f.rec.snapshot(), []string{
		`repo.ListByNotebook(user=1,notebook=11,keyword="我的笔记",offset=0,limit=100)`,
		"DeleteSource(user=1,source=10)",
		"parent.DeleteBySourceID(10)",
		"repo.Delete(10)",
		"repo.CountActiveByFilePath(" + fp + ")",
		"storage.Delete(" + fp + ")",
	})
	if got := f.repo.activeIDs(); len(got) != 1 || got[0] != 11 {
		t.Fatalf("只应删除 note 类型 source 10，剩余=%v", got)
	}
}

func TestOss02_DeleteByNoteAndNotebookNotFoundZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	fileSameTitle := ossSource(11, ossUserID, ossNotebookID, "uploads/1700000000024-bbbbbbbb.pdf")
	fileSameTitle.Name = "我的笔记"
	fileSameTitle.Type = "file"
	f := newOSSSourceFixture(fileSameTitle)

	err := f.svc.DeleteByNoteAndNotebook(ossUserID, ossNotebookID, "我的笔记")
	if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeNotFound {
		t.Fatalf("找不到 note 类型 source 应返回 404，实际 err=%v", err)
	}
	for _, e := range f.rec.snapshot() {
		if strings.HasPrefix(e, "DeleteSource(") || strings.HasPrefix(e, "parent.DeleteBySourceID(") ||
			strings.HasPrefix(e, "repo.Delete(") || strings.HasPrefix(e, "repo.CountActiveByFilePath(") ||
			strings.HasPrefix(e, "storage.Delete(") {
			t.Fatalf("找不到笔记来源不应有删除副作用，实际 events=%v", f.rec.snapshot())
		}
	}
	if got := f.repo.activeIDs(); len(got) != 1 || got[0] != 11 {
		t.Fatalf("找不到笔记来源不应删除记录，剩余=%v", got)
	}

	t.Run("list_error", func(t *testing.T) {
		listErr := stderrors.New("list by notebook failed")
		f2 := newOSSSourceFixture(ossSource(12, ossUserID, ossNotebookID, "uploads/1700000000025-cccccccc.md"))
		f2.repo.listErr = listErr
		err := f2.svc.DeleteByNoteAndNotebook(ossUserID, ossNotebookID, "我的笔记")
		if !stderrors.Is(err, listErr) {
			t.Fatalf("ListByNotebook 失败应返回该错误，实际 err=%v", err)
		}
		if events := f2.rec.snapshot(); len(events) != 1 || !strings.HasPrefix(events[0], "repo.ListByNotebook(") {
			t.Fatalf("列表查询失败不应有删除副作用，实际 events=%v", events)
		}
	})
}

// ===== AC-OSS-02：静态断言 service 层无绕过统一清理的仓储直删 =====

func TestOss02_StaticNoDirectSourceRepoDeleteOutsideCleanup(t *testing.T) {
	// # AC-OSS-02
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取 internal/service 目录失败: %v", err)
	}
	forbidden := []string{
		"sourceRepo.Delete(",
		"sourceRepo.BatchDelete(",
		"sourceRepo.DeleteByNotebookID(",
		"sourceRepo.DeleteFailedByNotebook(",
	}
	scanned := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if name == "source_cleanup.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", name, err)
		}
		scanned++
		src := string(data)
		for _, pat := range forbidden {
			if strings.Contains(src, pat) {
				t.Errorf("%s 不应直接调用 %q（必须走 source_cleanup.go 统一清理）", name, pat)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("未扫描到任何 internal/service 非测试源码文件")
	}
}
