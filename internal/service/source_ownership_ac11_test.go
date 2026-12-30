package service

import (
	"context"
	stderrors "errors"
	"mime/multipart"
	"testing"
	"time"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

// AC-11 知识源归属校验验收测试
// 契约：按 ID 的读取/改名/删除/下载/批量删除/重新导入必须校验资源属于当前用户；
// 越权返回 BizError.Code == 403 且无任何读写副作用；不存在返回 BizError.Code == 404。

// sourceOwnerAPI 锁定 AC-11 要求的 SourceService 新增归属校验方法签名。
type sourceOwnerAPI interface {
	GetByIDForUser(userID, id uint) (*entity.Source, error)
	RenameForUser(userID, id uint, name string) error
	DeleteForUser(userID, id uint) error
	BatchDeleteForUser(userID uint, ids []uint) error
	GetContentForUser(userID, id uint) (string, error)
	GetOriginalContentForUser(userID, id uint) (content string, contentType string, err error)
	GetDownloadURLForUser(userID, id uint) (string, error)
	ReimportSelectedForUser(userID uint, sourceIDs []uint) (int, error)
}

type ac11SourceRepo struct {
	repository.SourceRepository
	records      map[uint]*entity.Source
	findErr      error
	updateCalls  int
	lastUpdated  *entity.Source
	deleteCalls  int
	batchCalls   int
	lastBatchIDs []uint
	deletedIDs   map[uint]bool
}

func newAC11SourceRepo(records ...*entity.Source) *ac11SourceRepo {
	r := &ac11SourceRepo{records: make(map[uint]*entity.Source), deletedIDs: make(map[uint]bool)}
	for _, rec := range records {
		cp := *rec
		r.records[rec.ID] = &cp
	}
	return r
}

func (r *ac11SourceRepo) resetCounters() {
	r.updateCalls = 0
	r.lastUpdated = nil
	r.deleteCalls = 0
	r.batchCalls = 0
	r.lastBatchIDs = nil
	r.deletedIDs = map[uint]bool{}
	r.findErr = nil
}

func (r *ac11SourceRepo) FindByID(id uint) (*entity.Source, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	rec, ok := r.records[id]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (r *ac11SourceRepo) FindByIDs(ids []uint) ([]*entity.Source, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	out := make([]*entity.Source, 0, len(ids))
	for _, id := range ids {
		if rec, ok := r.records[id]; ok {
			cp := *rec
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *ac11SourceRepo) Update(source *entity.Source) error {
	r.updateCalls++
	cp := *source
	r.lastUpdated = &cp
	r.records[source.ID] = &cp
	return nil
}

func (r *ac11SourceRepo) Delete(id uint) error {
	r.deleteCalls++
	r.deletedIDs[id] = true
	delete(r.records, id)
	return nil
}

func (r *ac11SourceRepo) BatchDelete(ids []uint) error {
	r.batchCalls++
	r.lastBatchIDs = append([]uint(nil), ids...)
	for _, id := range ids {
		r.deletedIDs[id] = true
		delete(r.records, id)
	}
	return nil
}

func (r *ac11SourceRepo) CountActiveByFilePath(filePath string) (int64, error) {
	var n int64
	for _, rec := range r.records {
		if rec.FilePath == filePath {
			n++
		}
	}
	return n, nil
}

func (r *ac11SourceRepo) FindFailedByNotebook(userID, notebookID uint) ([]*entity.Source, error) {
	out := make([]*entity.Source, 0)
	for _, rec := range r.records {
		if rec.UserID == userID && rec.NotebookID == notebookID && rec.Status == "failed" {
			cp := *rec
			out = append(out, &cp)
		}
	}
	return out, nil
}

type ac11FakeFileStorage struct {
	presignCalls int
	lastPath     string
}

func (f *ac11FakeFileStorage) Upload(file *multipart.FileHeader) (string, error) {
	return "", nil
}

func (f *ac11FakeFileStorage) UploadBytes(objectName string, data []byte, contentType string) error {
	return nil
}

func (f *ac11FakeFileStorage) Download(filePath string) ([]byte, error) {
	return nil, nil
}

func (f *ac11FakeFileStorage) Delete(filePath string) error {
	return nil
}

func (f *ac11FakeFileStorage) GetPresignedURL(filePath string, expiry time.Duration) (string, error) {
	f.presignCalls++
	f.lastPath = filePath
	return "https://minio.example/presigned/" + filePath + "?sig=fake", nil
}

type ac11FakeIngestion struct {
	ingestCalls       int
	ingestIDs         []uint
	ingestSingleCalls int
	deleteSourceCalls int
	dropCalls         int
	onIngest          func(ids []uint)
}

func (f *ac11FakeIngestion) Ingest(ctx context.Context, sourceIDs []uint) error {
	f.ingestCalls++
	f.ingestIDs = append([]uint(nil), sourceIDs...)
	if f.onIngest != nil {
		f.onIngest(sourceIDs)
	}
	return nil
}

func (f *ac11FakeIngestion) IngestSingle(ctx context.Context, sourceID uint) error {
	f.ingestSingleCalls++
	return nil
}

func (f *ac11FakeIngestion) DeleteSource(ctx context.Context, userID uint, sourceID uint) error {
	f.deleteSourceCalls++
	return nil
}

func (f *ac11FakeIngestion) DropUserCollection(ctx context.Context, userID uint) error {
	f.dropCalls++
	return nil
}

func ac11SourceBizCode(err error) (int, bool) {
	var be *bizerrors.BizError
	if stderrors.As(err, &be) {
		return be.Code, true
	}
	return 0, false
}

func ac11RequireSourceOwnerAPI(t *testing.T, repo repository.SourceRepository, fs *ac11FakeFileStorage, ing *ac11FakeIngestion) sourceOwnerAPI {
	t.Helper()
	svc := NewSourceService(repo, fs, ing, nil)
	api, ok := any(svc).(sourceOwnerAPI)
	if !ok {
		t.Fatalf("AC-11 接口未实现：SourceService 缺少 *ForUser 归属校验方法")
	}
	return api
}

func ac11Source(id, userID uint, typ string) *entity.Source {
	return &entity.Source{
		BaseEntity:      entity.BaseEntity{ID: id},
		UserID:          userID,
		NotebookID:      1,
		Name:            "original-source",
		Type:            typ,
		OriginalURL:     "https://example.com/article",
		FilePath:        "uploads/source-file.md",
		MimeType:        "text/markdown",
		MarkdownContent: "secret markdown content",
		Status:          "ready",
		Vectorized:      false,
	}
}

const (
	ac11OwnerID uint = 11
	ac11OtherID uint = 22
	ac11SrcID   uint = 701
)

func TestAC11_SourceReadRejectsOtherOwner(t *testing.T) {
	// # AC-11
	repo := newAC11SourceRepo(ac11Source(ac11SrcID, ac11OwnerID, "url"))
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	t.Run("GetByID", func(t *testing.T) {
		src, err := api.GetByIDForUser(ac11OtherID, ac11SrcID)
		code, ok := ac11SourceBizCode(err)
		if !ok || code != bizerrors.CodeForbidden {
			t.Fatalf("越权读取 source 应返回 403，实际 src=%v err=%v", src, err)
		}
		if src != nil {
			t.Fatalf("越权读取 source 不应返回数据，实际返回 %+v", src)
		}
		if len(repo.records) != 1 {
			t.Fatalf("越权读取不应修改存储记录")
		}
	})

	t.Run("GetContent", func(t *testing.T) {
		content, err := api.GetContentForUser(ac11OtherID, ac11SrcID)
		code, ok := ac11SourceBizCode(err)
		if !ok || code != bizerrors.CodeForbidden {
			t.Fatalf("越权读取 source 内容应返回 403，实际 err=%v", err)
		}
		if content != "" {
			t.Fatalf("越权读取 source 内容不应返回内容，实际=%q", content)
		}
	})

	t.Run("GetOriginalContent", func(t *testing.T) {
		content, contentType, err := api.GetOriginalContentForUser(ac11OtherID, ac11SrcID)
		code, ok := ac11SourceBizCode(err)
		if !ok || code != bizerrors.CodeForbidden {
			t.Fatalf("越权读取 source 原内容应返回 403，实际 err=%v", err)
		}
		if content != "" || contentType != "" {
			t.Fatalf("越权读取 source 原内容不应返回内容，实际 content=%q contentType=%q", content, contentType)
		}
	})

	t.Run("GetDownloadURL", func(t *testing.T) {
		url, err := api.GetDownloadURLForUser(ac11OtherID, ac11SrcID)
		code, ok := ac11SourceBizCode(err)
		if !ok || code != bizerrors.CodeForbidden {
			t.Fatalf("越权获取下载链接应返回 403，实际 err=%v", err)
		}
		if url != "" {
			t.Fatalf("越权获取下载链接不应返回 URL，实际=%q", url)
		}
		if fs.presignCalls != 0 {
			t.Fatalf("越权获取下载链接不应调用预签名，实际调用 %d 次", fs.presignCalls)
		}
	})
}

func TestAC11_SourceReadNotFound(t *testing.T) {
	// # AC-11
	repo := newAC11SourceRepo()
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	if src, err := api.GetByIDForUser(ac11OwnerID, 9999); func() bool { c, ok := ac11SourceBizCode(err); return !ok || c != bizerrors.CodeNotFound }() {
		t.Fatalf("GetByID 不存在应为 404，实际 src=%v err=%v", src, err)
	}
	if content, err := api.GetContentForUser(ac11OwnerID, 9999); func() bool { c, ok := ac11SourceBizCode(err); return !ok || c != bizerrors.CodeNotFound }() {
		t.Fatalf("GetContent 不存在应为 404，实际 content=%q err=%v", content, err)
	}
	if content, ct, err := api.GetOriginalContentForUser(ac11OwnerID, 9999); func() bool { c, ok := ac11SourceBizCode(err); return !ok || c != bizerrors.CodeNotFound }() {
		t.Fatalf("GetOriginalContent 不存在应为 404，实际 content=%q ct=%q err=%v", content, ct, err)
	}
	if url, err := api.GetDownloadURLForUser(ac11OwnerID, 9999); func() bool { c, ok := ac11SourceBizCode(err); return !ok || c != bizerrors.CodeNotFound }() {
		t.Fatalf("GetDownloadURL 不存在应为 404，实际 url=%q err=%v", url, err)
	}
	if fs.presignCalls != 0 {
		t.Fatalf("不存在资源不应调用预签名，实际调用 %d 次", fs.presignCalls)
	}
}

func TestAC11_SourceReadByOwner(t *testing.T) {
	// # AC-11
	repo := newAC11SourceRepo(ac11Source(ac11SrcID, ac11OwnerID, "url"))
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	src, err := api.GetByIDForUser(ac11OwnerID, ac11SrcID)
	if err != nil {
		t.Fatalf("本人 GetByID 应成功，实际 err=%v", err)
	}
	if src == nil || src.ID != ac11SrcID || src.UserID != ac11OwnerID {
		t.Fatalf("本人 GetByID 返回数据错误: %+v", src)
	}

	content, err := api.GetContentForUser(ac11OwnerID, ac11SrcID)
	if err != nil || content != "secret markdown content" {
		t.Fatalf("本人 GetContent 应返回 MarkdownContent，实际 content=%q err=%v", content, err)
	}

	origContent, contentType, err := api.GetOriginalContentForUser(ac11OwnerID, ac11SrcID)
	if err != nil || origContent != "https://example.com/article" || contentType != "url" {
		t.Fatalf("本人 GetOriginalContent(url) 应返回 OriginalURL 与 url，实际 content=%q type=%q err=%v", origContent, contentType, err)
	}

	url, err := api.GetDownloadURLForUser(ac11OwnerID, ac11SrcID)
	if err != nil {
		t.Fatalf("本人 GetDownloadURL 应成功，实际 err=%v", err)
	}
	wantURL := "https://minio.example/presigned/uploads/source-file.md?sig=fake"
	if url != wantURL {
		t.Fatalf("本人 GetDownloadURL 应返回预签名 URL %q，实际=%q", wantURL, url)
	}
	if fs.presignCalls != 1 {
		t.Fatalf("本人 GetDownloadURL 应调用一次预签名，实际 %d 次", fs.presignCalls)
	}
	if fs.lastPath != "uploads/source-file.md" {
		t.Fatalf("预签名路径应为源文件路径，实际=%q", fs.lastPath)
	}
}

func TestAC11_SourceRenameRejectsOtherOwner(t *testing.T) {
	// # AC-11
	repo := newAC11SourceRepo(ac11Source(ac11SrcID, ac11OwnerID, "url"))
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	err := api.RenameForUser(ac11OtherID, ac11SrcID, "hacked-name")
	code, ok := ac11SourceBizCode(err)
	if !ok || code != bizerrors.CodeForbidden {
		t.Fatalf("越权改名应返回 403，实际 err=%v", err)
	}
	if repo.updateCalls != 0 {
		t.Fatalf("越权改名不应调用 repo.Update，实际 %d 次", repo.updateCalls)
	}
	if repo.records[ac11SrcID].Name != "original-source" {
		t.Fatalf("越权改名不应修改名称，实际=%q", repo.records[ac11SrcID].Name)
	}

	if err := api.RenameForUser(ac11OwnerID, 9999, "x"); func() bool { c, ok := ac11SourceBizCode(err); return !ok || c != bizerrors.CodeNotFound }() {
		t.Fatalf("改名不存在资源应为 404，实际 err=%v", err)
	}
	if repo.updateCalls != 0 {
		t.Fatalf("改名不存在资源不应调用 repo.Update，实际 %d 次", repo.updateCalls)
	}
}

func TestAC11_SourceRenameByOwner(t *testing.T) {
	// # AC-11
	repo := newAC11SourceRepo(ac11Source(ac11SrcID, ac11OwnerID, "url"))
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	if err := api.RenameForUser(ac11OwnerID, ac11SrcID, "renamed-by-owner"); err != nil {
		t.Fatalf("本人改名应成功，实际 err=%v", err)
	}
	if repo.updateCalls != 1 {
		t.Fatalf("本人改名应调用一次 repo.Update，实际 %d 次", repo.updateCalls)
	}
	if repo.records[ac11SrcID].Name != "renamed-by-owner" {
		t.Fatalf("本人改名未生效，实际 name=%q", repo.records[ac11SrcID].Name)
	}
}

func TestAC11_SourceDeleteRejectsOtherOwner(t *testing.T) {
	// # AC-11
	vec := ac11Source(ac11SrcID, ac11OwnerID, "url")
	vec.Vectorized = true
	repo := newAC11SourceRepo(vec)
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	err := api.DeleteForUser(ac11OtherID, ac11SrcID)
	code, ok := ac11SourceBizCode(err)
	if !ok || code != bizerrors.CodeForbidden {
		t.Fatalf("越权删除应返回 403，实际 err=%v", err)
	}
	if repo.deleteCalls != 0 {
		t.Fatalf("越权删除不应调用 repo.Delete，实际 %d 次", repo.deleteCalls)
	}
	if ing.deleteSourceCalls != 0 {
		t.Fatalf("越权删除不应调用向量删除 DeleteSource，实际 %d 次", ing.deleteSourceCalls)
	}
	if _, exists := repo.records[ac11SrcID]; !exists {
		t.Fatalf("越权删除后源记录仍应存在")
	}

	if err := api.DeleteForUser(ac11OwnerID, 9999); func() bool { c, ok := ac11SourceBizCode(err); return !ok || c != bizerrors.CodeNotFound }() {
		t.Fatalf("删除不存在资源应为 404，实际 err=%v", err)
	}
	if repo.deleteCalls != 0 || ing.deleteSourceCalls != 0 {
		t.Fatalf("删除不存在资源不应有副作用 delete=%d deleteSource=%d", repo.deleteCalls, ing.deleteSourceCalls)
	}
}

func TestAC11_SourceDeleteByOwner(t *testing.T) {
	// # AC-11
	vec := ac11Source(ac11SrcID, ac11OwnerID, "url")
	vec.Vectorized = true
	repo := newAC11SourceRepo(vec)
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	if err := api.DeleteForUser(ac11OwnerID, ac11SrcID); err != nil {
		t.Fatalf("本人删除应成功，实际 err=%v", err)
	}
	if repo.deleteCalls != 1 {
		t.Fatalf("本人删除应调用一次 repo.Delete，实际 %d 次", repo.deleteCalls)
	}
	if ing.deleteSourceCalls != 1 {
		t.Fatalf("本人删除已向量化源应调用一次 DeleteSource，实际 %d 次", ing.deleteSourceCalls)
	}
	if _, exists := repo.records[ac11SrcID]; exists {
		t.Fatalf("本人删除后源记录应被移除")
	}
}

func TestAC11_SourceBatchDeleteRejectsAnyOtherOwner(t *testing.T) {
	// # AC-11
	mine := ac11Source(1, ac11OwnerID, "url")
	mine.Vectorized = true
	theirs := ac11Source(2, ac11OtherID, "url")
	theirs.Vectorized = true
	repo := newAC11SourceRepo(mine, theirs)
	fs := &ac11FakeFileStorage{}
	ing := &ac11FakeIngestion{}
	api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

	err := api.BatchDeleteForUser(ac11OwnerID, []uint{1, 2})
	code, ok := ac11SourceBizCode(err)
	if !ok || code != bizerrors.CodeForbidden {
		t.Fatalf("批量删除含他人资源应返回 403，实际 err=%v", err)
	}
	if repo.batchCalls != 0 {
		t.Fatalf("越权批量删除不应调用 repo.BatchDelete，实际 %d 次", repo.batchCalls)
	}
	if repo.deleteCalls != 0 {
		t.Fatalf("越权批量删除不应调用 repo.Delete，实际 %d 次", repo.deleteCalls)
	}
	if ing.deleteSourceCalls != 0 {
		t.Fatalf("越权批量删除不应调用 DeleteSource，实际 %d 次", ing.deleteSourceCalls)
	}
	if len(repo.records) != 2 {
		t.Fatalf("越权批量删除不应删除任何记录，剩余 %d 条", len(repo.records))
	}
}

func TestAC11_SourceBatchDeleteByOwnerAndEmpty(t *testing.T) {
	// # AC-11
	t.Run("all_owned", func(t *testing.T) {
		repo := newAC11SourceRepo(
			ac11Source(1, ac11OwnerID, "url"),
			ac11Source(2, ac11OwnerID, "file"),
		)
		fs := &ac11FakeFileStorage{}
		ing := &ac11FakeIngestion{}
		api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

		if err := api.BatchDeleteForUser(ac11OwnerID, []uint{1, 2}); err != nil {
			t.Fatalf("本人批量删除应成功，实际 err=%v", err)
		}
		if repo.batchCalls != 1 {
			t.Fatalf("本人批量删除应调用一次 repo.BatchDelete，实际 %d 次", repo.batchCalls)
		}
		if len(repo.records) != 0 {
			t.Fatalf("本人批量删除后记录应被删除，剩余 %d 条", len(repo.records))
		}
	})

	t.Run("empty_ids", func(t *testing.T) {
		repo := newAC11SourceRepo(ac11Source(1, ac11OwnerID, "url"))
		fs := &ac11FakeFileStorage{}
		ing := &ac11FakeIngestion{}
		api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

		if err := api.BatchDeleteForUser(ac11OwnerID, []uint{}); err != nil {
			t.Fatalf("空列表批量删除应成功，实际 err=%v", err)
		}
		if repo.batchCalls != 0 || repo.deleteCalls != 0 || ing.deleteSourceCalls != 0 {
			t.Fatalf("空列表批量删除不应有副作用 batch=%d delete=%d deleteSource=%d", repo.batchCalls, repo.deleteCalls, ing.deleteSourceCalls)
		}
		if len(repo.records) != 1 {
			t.Fatalf("空列表批量删除不应删除记录")
		}
	})

	t.Run("all_missing", func(t *testing.T) {
		repo := newAC11SourceRepo()
		fs := &ac11FakeFileStorage{}
		ing := &ac11FakeIngestion{}
		api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

		err := api.BatchDeleteForUser(ac11OwnerID, []uint{901, 902})
		if err == nil {
			t.Fatalf("批量删除不存在的资源应返回错误")
		}
		if code, ok := ac11SourceBizCode(err); ok && code != bizerrors.CodeNotFound {
			t.Fatalf("批量删除不存在的资源应返回 404（可接受），实际 code=%d err=%v", code, err)
		}
		if repo.batchCalls != 0 || repo.deleteCalls != 0 || ing.deleteSourceCalls != 0 {
			t.Fatalf("批量删除不存在资源不应有副作用 batch=%d delete=%d deleteSource=%d", repo.batchCalls, repo.deleteCalls, ing.deleteSourceCalls)
		}
	})
}

func TestAC11_SourceReimportSelectedForUserChecksOwnership(t *testing.T) {
	// # AC-11
	t.Run("rejects_other_owner_before_ingest", func(t *testing.T) {
		repo := newAC11SourceRepo(
			ac11Source(1, ac11OwnerID, "url"),
			ac11Source(2, ac11OtherID, "url"),
		)
		fs := &ac11FakeFileStorage{}
		ing := &ac11FakeIngestion{}
		api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

		count, err := api.ReimportSelectedForUser(ac11OwnerID, []uint{1, 2})
		code, ok := ac11SourceBizCode(err)
		if !ok || code != bizerrors.CodeForbidden {
			t.Fatalf("重新导入含他人资源应返回 403，实际 count=%d err=%v", count, err)
		}
		if count != 0 {
			t.Fatalf("越权重新导入返回数量应为 0，实际=%d", count)
		}
		if ing.ingestCalls != 0 {
			t.Fatalf("越权重新导入不应调用 ingestionSvc.Ingest，实际调用 %d 次", ing.ingestCalls)
		}
	})

	t.Run("owner_ingests_unvectorized", func(t *testing.T) {
		repo := newAC11SourceRepo(
			ac11Source(1, ac11OwnerID, "url"),
			ac11Source(2, ac11OwnerID, "url"),
		)
		fs := &ac11FakeFileStorage{}
		ing := &ac11FakeIngestion{}
		ing.onIngest = func(ids []uint) {
			for _, id := range ids {
				if rec, ok := repo.records[id]; ok {
					rec.Vectorized = true
				}
			}
		}
		api := ac11RequireSourceOwnerAPI(t, repo, fs, ing)

		count, err := api.ReimportSelectedForUser(ac11OwnerID, []uint{1, 2})
		if err != nil {
			t.Fatalf("本人重新导入未向量化资源应成功，实际 err=%v", err)
		}
		if ing.ingestCalls != 1 {
			t.Fatalf("本人重新导入应调用一次 ingestionSvc.Ingest，实际 %d 次", ing.ingestCalls)
		}
		if len(ing.ingestIDs) != 2 || ing.ingestIDs[0] != 1 || ing.ingestIDs[1] != 2 {
			t.Fatalf("Ingest 传入源 ID 应为 [1 2]，实际=%v", ing.ingestIDs)
		}
		if count != 2 {
			t.Fatalf("本人重新导入成功数量应为 2，实际=%d", count)
		}
	})
}
