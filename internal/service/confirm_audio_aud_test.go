package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"mime/multipart"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/rag"
	"YoudaoNoteLm/internal/repository"
	"YoudaoNoteLm/internal/service/external/storage"
	"YoudaoNoteLm/pkg/cache"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

// AC-AUD-01 / AC-AUD-02 ConfirmAudio 原子认领与失败回滚 验收测试
// 契约：按 previewID 的 Redis 租约锁（SET NX + 随机 token + TTL 5 分钟，Lua token 比对释放）
// 是唯一互斥判据；并发确认最多一个进入执行，其余 409 且零副作用；confirmed 再确认 409；
// pending/processing 400；失败回滚 ready 可重试；入库失败回滚刚建 source（向量/parent_blocks/
// 摘要缓存/source 软删）但不删 MinIO 原文件；重试成功后仅留一条活跃 source 与一个原文件对象。

// ===== fake: AudioPreviewStore + AudioConfirmLockStore =====

type audFakePreviewStore struct {
	mu         sync.Mutex
	previews   map[string]*cache.AudioPreview
	locks      map[string]string
	lockSeq    int
	getErr     error
	acquireErr error
	releaseErr error
	updateErr  error

	acquireCalls  int
	acquiredToken []string
	releaseCalls  int
	releasedToken []string
	updateCalls   int
	statusUpdates []string
}

func newAudFakePreviewStore() *audFakePreviewStore {
	return &audFakePreviewStore{
		previews: make(map[string]*cache.AudioPreview),
		locks:    make(map[string]string),
	}
}

func (s *audFakePreviewStore) seed(preview *cache.AudioPreview) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *preview
	s.previews[preview.PreviewID] = &cp
}

func (s *audFakePreviewStore) preseedLock(previewID, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.locks[previewID] = token
}

func (s *audFakePreviewStore) Save(ctx context.Context, preview *cache.AudioPreview) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *preview
	s.previews[preview.PreviewID] = &cp
	return nil
}

func (s *audFakePreviewStore) Get(ctx context.Context, previewID string) (*cache.AudioPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.getErr != nil {
		return nil, s.getErr
	}
	p, ok := s.previews[previewID]
	if !ok {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}

func (s *audFakePreviewStore) UpdateStatus(ctx context.Context, previewID string, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updateCalls++
	if s.updateErr != nil {
		return s.updateErr
	}
	s.statusUpdates = append(s.statusUpdates, previewID+":"+status)
	p, ok := s.previews[previewID]
	if !ok {
		return stderrors.New("preview not found")
	}
	p.Status = status
	return nil
}

func (s *audFakePreviewStore) Delete(ctx context.Context, previewID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.previews, previewID)
	return nil
}

func (s *audFakePreviewStore) Exists(ctx context.Context, previewID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.previews[previewID]
	return ok, nil
}

// AcquireConfirmLock 模拟 Redis SET NX：仅当 key 不存在时写入唯一 token。
func (s *audFakePreviewStore) AcquireConfirmLock(ctx context.Context, previewID string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acquireCalls++
	if s.acquireErr != nil {
		return "", false, s.acquireErr
	}
	if _, held := s.locks[previewID]; held {
		return "", false, nil
	}
	s.lockSeq++
	token := fmt.Sprintf("aud-token-%d", s.lockSeq)
	s.locks[previewID] = token
	s.acquiredToken = append(s.acquiredToken, token)
	return token, true, nil
}

// ReleaseConfirmLock 模拟 Lua token 比对删除：token 不匹配不删除、不报错。
func (s *audFakePreviewStore) ReleaseConfirmLock(ctx context.Context, previewID string, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseCalls++
	s.releasedToken = append(s.releasedToken, token)
	if s.releaseErr != nil {
		return s.releaseErr
	}
	if cur, held := s.locks[previewID]; held && cur == token {
		delete(s.locks, previewID)
	}
	return nil
}

func (s *audFakePreviewStore) statusOf(previewID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.previews[previewID]
	if !ok {
		return ""
	}
	return p.Status
}

func (s *audFakePreviewStore) lockHeld(previewID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok, ok := s.locks[previewID]
	return tok, ok
}

func (s *audFakePreviewStore) updateSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.statusUpdates...)
}

func (s *audFakePreviewStore) counts() (acquire, release, update int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.acquireCalls, s.releaseCalls, s.updateCalls
}

func (s *audFakePreviewStore) lastAcquiredToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.acquiredToken) == 0 {
		return ""
	}
	return s.acquiredToken[len(s.acquiredToken)-1]
}

// ===== fake: SourceRepository =====

type audFakeSourceRepo struct {
	repository.SourceRepository

	mu        sync.Mutex
	nextID    uint
	sources   map[uint]*entity.Source
	createErr error
	deleteErr error

	createCalls int
	createErrAt int // 第 N 次 Create 失败（<=0 表示不按次数注入）
	deleteCalls []uint
	countCalls  []string
	updateCalls []uint
}

func newAudFakeSourceRepo() *audFakeSourceRepo {
	return &audFakeSourceRepo{
		nextID:  100,
		sources: make(map[uint]*entity.Source),
	}
}

func (r *audFakeSourceRepo) Create(source *entity.Source) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.createCalls++
	if r.createErr != nil && (r.createErrAt <= 0 || r.createCalls == r.createErrAt) {
		return r.createErr
	}
	r.nextID++
	source.ID = r.nextID
	cp := *source
	r.sources[source.ID] = &cp
	return nil
}

func (r *audFakeSourceRepo) FindByID(id uint) (*entity.Source, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.sources[id]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (r *audFakeSourceRepo) Delete(id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleteCalls = append(r.deleteCalls, id)
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.sources, id)
	return nil
}

func (r *audFakeSourceRepo) CountActiveByFilePath(filePath string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.countCalls = append(r.countCalls, filePath)
	var n int64
	for _, rec := range r.sources {
		if rec.FilePath == filePath {
			n++
		}
	}
	return n, nil
}

func (r *audFakeSourceRepo) UpdateSummary(id uint, summary string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updateCalls = append(r.updateCalls, id)
	if rec, ok := r.sources[id]; ok {
		rec.Summary = summary
	}
	return nil
}

func (r *audFakeSourceRepo) activeSourcesByPath(filePath string) []*entity.Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*entity.Source
	for _, rec := range r.sources {
		if rec.FilePath == filePath {
			cp := *rec
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *audFakeSourceRepo) activeCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sources)
}

func (r *audFakeSourceRepo) createCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.createCalls
}

func (r *audFakeSourceRepo) deleteSnapshot() []uint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint(nil), r.deleteCalls...)
}

func (r *audFakeSourceRepo) countSnapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.countCalls...)
}

func (r *audFakeSourceRepo) setCreateErr(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.createErr = err
}

// ===== fake: MarkdownStructurer =====

type audStructuredCall struct {
	userID  uint
	content string
	meta    StructureMeta
}

type audFakeStructurer struct {
	mu         sync.Mutex
	calls      []audStructuredCall
	result     StructureResult
	err        error
	resultFunc func(content string) StructureResult
	onCall     func()
}

func (s *audFakeStructurer) Structure(ctx context.Context, userID uint, content string, meta StructureMeta) (StructureResult, error) {
	s.mu.Lock()
	s.calls = append(s.calls, audStructuredCall{userID: userID, content: content, meta: meta})
	err := s.err
	res := s.result
	fn := s.resultFunc
	onCall := s.onCall
	s.mu.Unlock()
	if onCall != nil {
		onCall()
	}
	if err != nil {
		return StructureResult{}, err
	}
	if fn != nil {
		return fn(content), nil
	}
	return res, nil
}

func (s *audFakeStructurer) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func (s *audFakeStructurer) firstCall() (audStructuredCall, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) == 0 {
		return audStructuredCall{}, false
	}
	return s.calls[0], true
}

func (s *audFakeStructurer) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

// ===== fake: ConfigService（generateAndSaveSummary 后台 goroutine 调用 GetUserLLMConfig） =====

type audFakeConfigSvc struct {
	ConfigService
	mu        sync.Mutex
	llmConfig *entity.UserLLMConfig
	llmErr    error
}

func (c *audFakeConfigSvc) GetUserLLMConfig(userID uint) (*entity.UserLLMConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.llmConfig, c.llmErr
}

// ===== fake: rag.IngestionService（在 ossFakeIngestion 基础上增加可阻塞/故障注入） =====

type audFakeIngestion struct {
	rag.IngestionService

	mu         sync.Mutex
	ingestErr  error
	ingestErrs map[int]error // 第 N 次 IngestSingle 返回该错误
	ingestSeq  int
	ingestIDs  []uint

	entered   chan uint
	release   chan struct{}
	blockOnce sync.Once

	deleteCalls []string
	deleteErr   error
}

func (f *audFakeIngestion) IngestSingle(ctx context.Context, sourceID uint) error {
	f.mu.Lock()
	f.ingestSeq++
	seq := f.ingestSeq
	f.ingestIDs = append(f.ingestIDs, sourceID)
	var err error
	if f.ingestErrs != nil {
		err = f.ingestErrs[seq]
	}
	if err == nil {
		err = f.ingestErr
	}
	entered := f.entered
	release := f.release
	f.mu.Unlock()

	if entered != nil {
		f.blockOnce.Do(func() {
			entered <- sourceID
			if release != nil {
				<-release
			}
		})
	}
	return err
}

func (f *audFakeIngestion) DeleteSource(ctx context.Context, userID uint, sourceID uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls = append(f.deleteCalls, fmt.Sprintf("%d:%d", userID, sourceID))
	return f.deleteErr
}

func (f *audFakeIngestion) ingestSnapshot() []uint {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uint(nil), f.ingestIDs...)
}

func (f *audFakeIngestion) deleteSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleteCalls...)
}

func (f *audFakeIngestion) setIngestErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ingestErr = err
}

// ===== fake: ParentBlockRepository / FileStorage（记录调用；不依赖 oss 文件内部字段） =====

type audFakeParentRepo struct {
	repository.ParentBlockRepository
	mu          sync.Mutex
	deleteCalls []uint
	deleteErr   error
}

func (r *audFakeParentRepo) DeleteBySourceID(sourceID uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deleteCalls = append(r.deleteCalls, sourceID)
	return r.deleteErr
}

func (r *audFakeParentRepo) deleteSnapshot() []uint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint(nil), r.deleteCalls...)
}

type audFakeStorage struct {
	mu        sync.Mutex
	deleted   []string
	deleteErr error
}

func (f *audFakeStorage) Upload(file *multipart.FileHeader) (string, error) { return "", nil }

func (f *audFakeStorage) UploadBytes(objectName string, data []byte, contentType string) error {
	return nil
}

func (f *audFakeStorage) Download(filePath string) ([]byte, error) { return nil, nil }

func (f *audFakeStorage) Delete(filePath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, filePath)
	return f.deleteErr
}

func (f *audFakeStorage) GetPresignedURL(filePath string, expiry time.Duration) (string, error) {
	return "", nil
}

func (f *audFakeStorage) deletedSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleted...)
}

// ===== 语法完整性断言 =====

var (
	_ AudioPreviewStore                = (*audFakePreviewStore)(nil)
	_ AudioConfirmLockStore            = (*audFakePreviewStore)(nil)
	_ repository.SourceRepository      = (*audFakeSourceRepo)(nil)
	_ rag.IngestionService             = (*audFakeIngestion)(nil)
	_ repository.ParentBlockRepository = (*audFakeParentRepo)(nil)
	_ storage.FileStorage              = (*audFakeStorage)(nil)
)

// ===== fixture =====

const (
	audUserID     uint = 1
	audOtherUser  uint = 2
	audNotebookID uint = 11
	audPreviewID       = "aud-preview-001"
	audFilePath        = "uploads/1700000000300-audclips01.mp3"
)

func audPreview(status string) *cache.AudioPreview {
	return &cache.AudioPreview{
		PreviewID:       audPreviewID,
		UserID:          audUserID,
		NotebookID:      audNotebookID,
		FileName:        "meeting-recording.mp3",
		FilePath:        audFilePath,
		FileSize:        2048,
		TranscribedText: "原始转写文本",
		Status:          status,
		ExpiresAt:       time.Now().Add(time.Hour).Unix(),
	}
}

type audFixture struct {
	store      *audFakePreviewStore
	repo       *audFakeSourceRepo
	ing        *audFakeIngestion
	parent     *audFakeParentRepo
	storage    *audFakeStorage
	structurer *audFakeStructurer
	cfg        *audFakeConfigSvc
	svc        ImporterService
}

func newAudFixture(preview *cache.AudioPreview) *audFixture {
	f := &audFixture{
		store:      newAudFakePreviewStore(),
		repo:       newAudFakeSourceRepo(),
		ing:        &audFakeIngestion{},
		parent:     &audFakeParentRepo{},
		storage:    &audFakeStorage{},
		structurer: &audFakeStructurer{result: StructureResult{ActuallyCalled: false}},
		cfg:        &audFakeConfigSvc{llmErr: stderrors.New("llm not configured in test")},
	}
	if preview != nil {
		f.store.seed(preview)
	}
	f.svc = NewImporterService(f.cfg, nil, f.storage, f.repo, nil, f.store, f.ing, f.structurer, nil, f.parent)
	return f
}

func audRequireBizError(t *testing.T, err error, wantCode int, wantMsg string) *bizerrors.BizError {
	t.Helper()
	if err == nil {
		t.Fatalf("期望业务错误 code=%d msg=%q，实际 err=nil", wantCode, wantMsg)
	}
	var be *bizerrors.BizError
	if !stderrors.As(err, &be) {
		t.Fatalf("期望 *bizerrors.BizError code=%d，实际类型 %T err=%v", wantCode, err, err)
	}
	if be.Code != wantCode {
		t.Fatalf("错误码=%d，期望 %d；message=%q", be.Code, wantCode, be.Message)
	}
	if wantMsg != "" && be.Message != wantMsg {
		t.Fatalf("对外 message=%q，期望精确等于 %q", be.Message, wantMsg)
	}
	return be
}

// ===== AC-AUD-01 认领互斥 =====

func TestAud01_ConcurrentConfirmOnlyOneEntersExecution(t *testing.T) {
	// # AC-AUD-01
	f := newAudFixture(audPreview("ready"))
	f.ing.entered = make(chan uint, 1)
	f.ing.release = make(chan struct{})

	type result struct {
		src *entity.Source
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})

	go func() {
		<-start
		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		results <- result{src, err}
	}()
	go func() {
		<-start
		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		results <- result{src, err}
	}()
	close(start)

	// 等先入者进入 IngestSingle 阻塞，确保后到者必然撞锁。
	select {
	case <-f.ing.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("首个确认请求未进入 IngestSingle，无法构造并发撞锁场景")
	}

	// 先入者仍阻塞时，第二个请求应已完成并返回（撞锁 409 或（实现无锁时）成功）。
	var got []result
	select {
	case r := <-results:
		got = append(got, r)
	case <-time.After(3 * time.Second):
		close(f.ing.release)
		t.Fatal("先入者阻塞期间第二个确认请求未返回（可能也在等待锁/入库）")
	}
	close(f.ing.release)

	for len(got) < 2 {
		select {
		case r := <-results:
			got = append(got, r)
		case <-time.After(5 * time.Second):
			t.Fatalf("等待并发确认结果超时（已收到 %d 个）", len(got))
		}
	}

	var success, conflict int
	var conflictErr *bizerrors.BizError
	for _, r := range got {
		if r.err == nil {
			success++
			if r.src == nil {
				t.Fatal("成功请求应返回 source")
			}
			continue
		}
		var be *bizerrors.BizError
		if stderrors.As(r.err, &be) && be.Code == bizerrors.CodeConflict {
			conflict++
			conflictErr = be
			continue
		}
		t.Fatalf("并发确认返回了非预期错误：%v", r.err)
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("并发两个确认请求应恰好 1 成功 1 冲突，实际 success=%d conflict=%d", success, conflict)
	}
	if conflictErr.Message != "该音频正在确认导入中，请稍后重试" {
		t.Fatalf("撞锁 409 message=%q，期望 %q", conflictErr.Message, "该音频正在确认导入中，请稍后重试")
	}

	if n := f.structurer.callCount(); n != 1 {
		t.Fatalf("LLM 结构化应只调用 1 次，实际 %d", n)
	}
	if n := f.repo.createCount(); n != 1 {
		t.Fatalf("sourceRepo.Create 应只调用 1 次，实际 %d", n)
	}
	if ids := f.ing.ingestSnapshot(); len(ids) != 1 {
		t.Fatalf("IngestSingle 应只调用 1 次，实际 %v", ids)
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("确认结束后锁应释放，实际仍持有 token=%q", tok)
	}
	// 锁释放后应可再次 Acquire 成功（证明释放的是持锁者的 token 而非误删）。
	if _, ok, err := f.store.AcquireConfirmLock(context.Background(), audPreviewID); err != nil || !ok {
		t.Fatalf("结束后应可重新抢锁，ok=%v err=%v", ok, err)
	}
	_ = f.store.ReleaseConfirmLock(context.Background(), audPreviewID, f.store.lastAcquiredToken())
}

func TestAud01_LockHeldReturnsConflictZeroSideEffects(t *testing.T) {
	// # AC-AUD-01
	f := newAudFixture(audPreview("ready"))
	f.store.preseedLock(audPreviewID, "other-holder-token")

	src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if src != nil {
		t.Fatalf("锁被占有时不应返回 source，实际 %+v", src)
	}
	audRequireBizError(t, err, bizerrors.CodeConflict, "该音频正在确认导入中，请稍后重试")

	if n := f.structurer.callCount(); n != 0 {
		t.Fatalf("撞锁拒绝路径不应调用 LLM，实际 %d 次", n)
	}
	if n := f.repo.createCount(); n != 0 {
		t.Fatalf("撞锁拒绝路径不应 Create source，实际 %d 次", n)
	}
	if ids := f.ing.ingestSnapshot(); len(ids) != 0 {
		t.Fatalf("撞锁拒绝路径不应 IngestSingle，实际 %v", ids)
	}
	acq, rel, upd := f.store.counts()
	if acq != 1 {
		t.Fatalf("应尝试抢锁 1 次，实际 %d", acq)
	}
	if rel != 0 {
		t.Fatalf("抢锁失败不得释放他人锁，实际 ReleaseConfirmLock %d 次", rel)
	}
	if upd != 0 {
		t.Fatalf("撞锁拒绝路径不得 UpdateStatus，实际 %d 次；updates=%v", upd, f.store.updateSnapshot())
	}
	if tok, held := f.store.lockHeld(audPreviewID); !held || tok != "other-holder-token" {
		t.Fatalf("预先持有的锁不得被误删，实际 held=%v token=%q", held, tok)
	}
}

func TestAud01_ConfirmedReconfirmReturnsConflictAndReleasesLock(t *testing.T) {
	// # AC-AUD-01
	f := newAudFixture(audPreview("confirmed"))

	src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if src != nil {
		t.Fatalf("已确认预览不应再返回 source，实际 %+v", src)
	}
	audRequireBizError(t, err, bizerrors.CodeConflict, "该音频已被确认过")

	if n := f.structurer.callCount(); n != 0 {
		t.Fatalf("已确认再确认不应调用 LLM，实际 %d 次", n)
	}
	if n := f.repo.createCount(); n != 0 {
		t.Fatalf("已确认再确认不应 Create source，实际 %d 次", n)
	}
	if ids := f.ing.ingestSnapshot(); len(ids) != 0 {
		t.Fatalf("已确认再确认不应 IngestSingle，实际 %v", ids)
	}
	if got := f.store.statusOf(audPreviewID); got != "confirmed" {
		t.Fatalf("confirmed 终态不得被修改，实际状态=%q", got)
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("拒绝路径结束后锁应释放，实际仍持有 token=%q", tok)
	}
	acq, rel, _ := f.store.counts()
	if acq != 1 || rel != 1 {
		t.Fatalf("应抢锁 1 次并释放 1 次，实际 acquire=%d release=%d", acq, rel)
	}
}

func TestAud01_PendingAndProcessingReturnBadRequestAndReleaseLock(t *testing.T) {
	// # AC-AUD-01
	for _, status := range []string{"pending", "processing"} {
		t.Run(status, func(t *testing.T) {
			f := newAudFixture(audPreview(status))

			src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
			if src != nil {
				t.Fatalf("status=%s 不应返回 source，实际 %+v", status, src)
			}
			audRequireBizError(t, err, bizerrors.CodeBadRequest, "音频转写尚未完成，请稍后再试")

			if n := f.structurer.callCount(); n != 0 {
				t.Fatalf("status=%s 不应调用 LLM，实际 %d 次", status, n)
			}
			if n := f.repo.createCount(); n != 0 {
				t.Fatalf("status=%s 不应 Create source，实际 %d 次", status, n)
			}
			if ids := f.ing.ingestSnapshot(); len(ids) != 0 {
				t.Fatalf("status=%s 不应 IngestSingle，实际 %v", status, ids)
			}
			if got := f.store.statusOf(audPreviewID); got != status {
				t.Fatalf("status=%s 不应被改写，实际=%q", status, got)
			}
			if tok, held := f.store.lockHeld(audPreviewID); held {
				t.Fatalf("status=%s 拒绝路径结束后锁应释放，实际 token=%q", status, tok)
			}
		})
	}
}

func TestAud01_PreconditionFailuresKeepSemanticsZeroSideEffects(t *testing.T) {
	// # AC-AUD-01
	t.Run("failed_sanitized_error_msg", func(t *testing.T) {
		p := audPreview("failed")
		p.ErrorMsg = "asr provider timeout"
		f := newAudFixture(p)

		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		if src != nil {
			t.Fatalf("failed 状态不应返回 source，实际 %+v", src)
		}
		be := audRequireBizError(t, err, bizerrors.CodeASTranscriptionFailed, "")
		if be.Message != bizerrors.SanitizeUserMessage("asr provider timeout") {
			t.Fatalf("failed message 应为清洗后 ErrorMsg，实际=%q", be.Message)
		}
		if be.Message == "" || strings.Contains(be.Message, "asr provider") {
			t.Fatalf("failed message 应非空且不含原始技术文案，实际=%q", be.Message)
		}
		acq, _, upd := f.store.counts()
		if acq != 0 || upd != 0 {
			t.Fatalf("failed 路径不应抢锁/改状态，实际 acquire=%d update=%d", acq, upd)
		}
		if f.structurer.callCount() != 0 || f.repo.createCount() != 0 || len(f.ing.ingestSnapshot()) != 0 {
			t.Fatal("failed 路径应零副作用")
		}
	})

	t.Run("failed_default_message", func(t *testing.T) {
		p := audPreview("failed")
		p.ErrorMsg = ""
		f := newAudFixture(p)

		_, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		audRequireBizError(t, err, bizerrors.CodeASTranscriptionFailed, "音频转写失败，请稍后重试")
		acq, _, _ := f.store.counts()
		if acq != 0 {
			t.Fatalf("failed 路径不应抢锁，实际 %d", acq)
		}
	})

	t.Run("expired", func(t *testing.T) {
		p := audPreview("ready")
		p.ExpiresAt = time.Now().Add(-time.Minute).Unix()
		f := newAudFixture(p)

		_, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		audRequireBizError(t, err, bizerrors.CodePreviewExpired, "")
		acq, _, _ := f.store.counts()
		if acq != 0 {
			t.Fatalf("超期路径不应抢锁，实际 %d", acq)
		}
		if f.structurer.callCount() != 0 || f.repo.createCount() != 0 {
			t.Fatal("超期路径应零副作用")
		}
	})

	t.Run("not_owner", func(t *testing.T) {
		f := newAudFixture(audPreview("ready"))

		_, err := f.svc.ConfirmAudio(audOtherUser, audPreviewID, nil)
		audRequireBizError(t, err, bizerrors.CodeForbidden, "")
		acq, _, _ := f.store.counts()
		if acq != 0 {
			t.Fatalf("非本人路径不应抢锁，实际 %d", acq)
		}
		if f.structurer.callCount() != 0 || f.repo.createCount() != 0 {
			t.Fatal("非本人路径应零副作用")
		}
	})

	t.Run("not_found_nil_preview", func(t *testing.T) {
		f := newAudFixture(nil)

		_, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		audRequireBizError(t, err, bizerrors.CodeNotFound, "")
		acq, _, _ := f.store.counts()
		if acq != 0 {
			t.Fatalf("不存在路径不应抢锁，实际 %d", acq)
		}
	})

	t.Run("not_found_get_error", func(t *testing.T) {
		f := newAudFixture(nil)
		f.store.getErr = stderrors.New("redis dial tcp 10.0.0.5:6379: i/o timeout")

		_, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		audRequireBizError(t, err, bizerrors.CodeNotFound, "")
		acq, _, _ := f.store.counts()
		if acq != 0 {
			t.Fatalf("Get 出错路径不应抢锁，实际 %d", acq)
		}
	})
}

func TestAud01_StaleConfirmingWithoutLockResumesAndSucceeds(t *testing.T) {
	// # AC-AUD-01
	f := newAudFixture(audPreview("confirming"))

	src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if err != nil {
		t.Fatalf("陈旧 confirming（无锁）应可继续确认成功，实际 err=%v", err)
	}
	if src == nil {
		t.Fatal("应返回创建的 source")
	}
	if got := f.store.statusOf(audPreviewID); got != "confirmed" {
		t.Fatalf("成功后状态应为 confirmed，实际=%q", got)
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("成功后锁应释放，实际 token=%q", tok)
	}
	if n := f.repo.createCount(); n != 1 {
		t.Fatalf("应 Create 1 次，实际 %d", n)
	}
}

func TestAud01_LockReleasedOnAllExitPaths(t *testing.T) {
	// # AC-AUD-01
	failingIngest := stderrors.New("qdrant timeout 10.0.0.8:6333 secret")

	cases := []struct {
		name  string
		setup func(f *audFixture)
	}{
		{
			name:  "success",
			setup: func(f *audFixture) {},
		},
		{
			name: "confirmed_conflict",
			setup: func(f *audFixture) {
				f.store.seed(audPreview("confirmed"))
			},
		},
		{
			name: "pending_bad_request",
			setup: func(f *audFixture) {
				f.store.seed(audPreview("pending"))
			},
		},
		{
			name: "create_source_failure",
			setup: func(f *audFixture) {
				f.repo.setCreateErr(stderrors.New("sql: duplicate key secret_host"))
			},
		},
		{
			name: "ingest_failure",
			setup: func(f *audFixture) {
				f.ing.setIngestErr(failingIngest)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAudFixture(audPreview("ready"))
			tc.setup(f)

			_, _ = f.svc.ConfirmAudio(audUserID, audPreviewID, nil)

			if tok, held := f.store.lockHeld(audPreviewID); held {
				t.Fatalf("退出路径 %s 结束后锁应释放，实际仍持有 token=%q", tc.name, tok)
			}
			if _, ok, err := f.store.AcquireConfirmLock(context.Background(), audPreviewID); err != nil || !ok {
				t.Fatalf("路径 %s 结束后应可重新抢锁，ok=%v err=%v", tc.name, ok, err)
			}
		})
	}
}

func TestAud01_GetAudioPreviewStatusReturnsConfirmingVerbatim(t *testing.T) {
	// # AC-AUD-01
	f := newAudFixture(audPreview("confirming"))

	got, err := f.svc.GetAudioPreviewStatus(audUserID, audPreviewID)
	if err != nil {
		t.Fatalf("GetAudioPreviewStatus 应成功，实际 err=%v", err)
	}
	statusData, ok := got.(*cache.AudioPreview)
	if !ok {
		t.Fatalf("GetAudioPreviewStatus 应返回 *cache.AudioPreview，实际 %T", got)
	}
	if statusData.Status != "confirming" {
		t.Fatalf("应原样返回 confirming，实际=%q", statusData.Status)
	}
}

// ===== AC-AUD-02 失败回滚 =====

func TestAud02_CreateSourceFailureRollsBackToReadyAndRetrySucceeds(t *testing.T) {
	// # AC-AUD-02
	const rawErr = "sql: duplicate key secret_host table source"
	f := newAudFixture(audPreview("ready"))
	f.repo.setCreateErr(stderrors.New(rawErr))

	src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if src != nil {
		t.Fatalf("建 source 失败不应返回 source，实际 %+v", src)
	}
	be := audRequireBizError(t, err, bizerrors.CodeInternalServiceError, "创建来源失败，请稍后重试")
	if strings.Contains(be.Message, "sql") || strings.Contains(be.Message, "secret_host") {
		t.Fatalf("对外文案不得拼接原始错误文本，实际=%q", be.Message)
	}

	if got := f.store.statusOf(audPreviewID); got != "ready" {
		t.Fatalf("建 source 失败后 preview 应回滚 ready，实际=%q", got)
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("建 source 失败后锁应释放，实际 token=%q", tok)
	}
	if ids := f.ing.ingestSnapshot(); len(ids) != 0 {
		t.Fatalf("建 source 失败不应 IngestSingle，实际 %v", ids)
	}
	if got := f.ing.deleteSnapshot(); len(got) != 0 {
		t.Fatalf("建 source 失败不应 DeleteSource，实际 %v", got)
	}
	if got := f.parent.deleteSnapshot(); len(got) != 0 {
		t.Fatalf("建 source 失败不应 DeleteBySourceID，实际 %v", got)
	}
	if got := f.storage.deletedSnapshot(); len(got) != 0 {
		t.Fatalf("建 source 失败不应 storage.Delete，实际 %v", got)
	}
	if got := f.repo.deleteSnapshot(); len(got) != 0 {
		t.Fatalf("建 source 失败不应 sourceRepo.Delete，实际 %v", got)
	}
	if got := f.repo.countSnapshot(); len(got) != 0 {
		t.Fatalf("建 source 失败不应 CountActiveByFilePath，实际 %v", got)
	}

	// 恢复 Create 后重试：同一 preview 应成功且仅 1 条活跃 source。
	f.repo.setCreateErr(nil)
	retrySrc, retryErr := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if retryErr != nil {
		t.Fatalf("恢复后重试确认应成功，实际 err=%v", retryErr)
	}
	if retrySrc == nil {
		t.Fatal("重试应返回 source")
	}
	if got := f.store.statusOf(audPreviewID); got != "confirmed" {
		t.Fatalf("重试成功后状态应为 confirmed，实际=%q", got)
	}
	active := f.repo.activeSourcesByPath(audFilePath)
	if len(active) != 1 {
		t.Fatalf("重试成功后同 FilePath 活跃 source 应恰 1 条，实际 %d 条", len(active))
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("重试成功后锁应释放，实际 token=%q", tok)
	}
}

func TestAud02_IngestFailureRollsBackSourceKeepsOriginalFile(t *testing.T) {
	// # AC-AUD-02
	const rawErr = "qdrant timeout 10.0.0.8:6333 secret"
	f := newAudFixture(audPreview("ready"))
	f.ing.setIngestErr(stderrors.New(rawErr))

	src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if src != nil {
		t.Fatalf("入库失败不应返回 source，实际 %+v", src)
	}
	be := audRequireBizError(t, err, bizerrors.CodeInternalServiceError, "入库失败，请稍后重试")
	if strings.Contains(be.Message, "10.0.0.8") || strings.Contains(be.Message, "qdrant") || strings.Contains(be.Message, "secret") {
		t.Fatalf("对外文案不得拼接原始错误/敏感原文，实际=%q", be.Message)
	}

	// 回滚刚创建的 source：无条件 DeleteSource、parent 软删、source 行软删；不删 MinIO 原文件。
	ingested := f.ing.ingestSnapshot()
	if len(ingested) != 1 {
		t.Fatalf("应调用 IngestSingle 恰 1 次，实际=%v", ingested)
	}
	createdID := ingested[0]
	if got := f.ing.deleteSnapshot(); len(got) != 1 || got[0] != fmt.Sprintf("%d:%d", audUserID, createdID) {
		t.Fatalf("应无条件调用 DeleteSource(%d,%d) 恰 1 次，实际=%v", audUserID, createdID, got)
	}
	if got := f.parent.deleteSnapshot(); len(got) != 1 || got[0] != createdID {
		t.Fatalf("应调用 parent.DeleteBySourceID(%d) 恰 1 次，实际=%v", createdID, got)
	}
	if got := f.repo.deleteSnapshot(); len(got) != 1 || got[0] != createdID {
		t.Fatalf("应调用 sourceRepo.Delete(%d) 恰 1 次，实际=%v", createdID, got)
	}
	if n := f.repo.activeCount(); n != 0 {
		t.Fatalf("回滚后不应残留活跃 source，实际 %d 条", n)
	}
	if got := f.storage.deletedSnapshot(); len(got) != 0 {
		t.Fatalf("入库失败回滚绝不应删除 MinIO 原文件，实际 storage.Delete=%v", got)
	}
	if got := f.repo.countSnapshot(); len(got) != 0 {
		t.Fatalf("入库失败回滚不应调用 CountActiveByFilePath（storage 为 nil 跳过对象清理），实际=%v", got)
	}
	if got := f.store.statusOf(audPreviewID); got != "ready" {
		t.Fatalf("入库失败后 preview 应回滚 ready，实际=%q", got)
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("入库失败后锁应释放，实际 token=%q", tok)
	}
}

func TestAud02_RetryAfterIngestFailureSucceedsSingleSourceSingleObject(t *testing.T) {
	// # AC-AUD-02
	f := newAudFixture(audPreview("ready"))
	f.ing.ingestErrs = map[int]error{1: stderrors.New("qdrant timeout 10.0.0.8:6333 secret")}

	firstSrc, firstErr := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if firstSrc != nil {
		t.Fatalf("首次入库失败不应返回 source，实际 %+v", firstSrc)
	}
	audRequireBizError(t, firstErr, bizerrors.CodeInternalServiceError, "入库失败，请稍后重试")

	retrySrc, retryErr := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
	if retryErr != nil {
		t.Fatalf("入库失败后重试应成功，实际 err=%v", retryErr)
	}
	if retrySrc == nil {
		t.Fatal("重试应返回 source")
	}
	if got := f.store.statusOf(audPreviewID); got != "confirmed" {
		t.Fatalf("重试成功后状态应为 confirmed，实际=%q", got)
	}
	active := f.repo.activeSourcesByPath(audFilePath)
	if len(active) != 1 {
		t.Fatalf("重试成功后同 FilePath 活跃 source 应恰 1 条，实际 %d 条", len(active))
	}
	if active[0].FilePath != audFilePath {
		t.Fatalf("活跃 source 的 FilePath 应与 preview.FilePath 一致，实际=%q", active[0].FilePath)
	}
	if !retrySrc.Vectorized {
		t.Fatal("重试成功入库后 source.Vectorized 应为 true")
	}
	if got := f.storage.deletedSnapshot(); len(got) != 0 {
		t.Fatalf("全程不应删除 MinIO 原文件对象（重试仍需同一原文件），实际 storage.Delete=%v", got)
	}
	if got := f.repo.countSnapshot(); len(got) != 0 {
		t.Fatalf("回滚/重试全程不应调用 CountActiveByFilePath，实际=%v", got)
	}
	if tok, held := f.store.lockHeld(audPreviewID); held {
		t.Fatalf("重试成功后锁应释放，实际 token=%q", tok)
	}
}

func TestAud02_SuccessPathInvariants(t *testing.T) {
	// # AC-AUD-02
	t.Run("default_fields_and_transcribed_content", func(t *testing.T) {
		f := newAudFixture(audPreview("ready"))
		f.structurer.result = StructureResult{Content: "结构化后的内容", ActuallyCalled: true}

		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		if err != nil {
			t.Fatalf("确认应成功，实际 err=%v", err)
		}
		if src.UserID != audUserID || src.NotebookID != audNotebookID {
			t.Fatalf("source 归属字段不符：user=%d notebook=%d", src.UserID, src.NotebookID)
		}
		if src.Name != "meeting-recording.mp3" || src.FilePath != audFilePath {
			t.Fatalf("source 名称/路径不符：name=%q path=%q", src.Name, src.FilePath)
		}
		if src.FileSize != 2048 || src.Type != "audio" {
			t.Fatalf("source size/type 不符：size=%d type=%q", src.FileSize, src.Type)
		}
		if src.Status != "ready" || !src.Vectorized {
			t.Fatalf("source 状态/向量化不符：status=%q vectorized=%v", src.Status, src.Vectorized)
		}
		if src.MarkdownContent != "结构化后的内容" {
			t.Fatalf("structurer 实际调用且返回不同内容时应采用结构化结果，实际=%q", src.MarkdownContent)
		}
		if got := f.store.statusOf(audPreviewID); got != "confirmed" {
			t.Fatalf("成功后 preview 状态应为 confirmed，实际=%q", got)
		}
	})

	t.Run("edited_content_overrides_transcribed", func(t *testing.T) {
		f := newAudFixture(audPreview("ready"))
		edited := "用户编辑后的内容"

		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, &edited)
		if err != nil {
			t.Fatalf("确认应成功，实际 err=%v", err)
		}
		if src.MarkdownContent != edited {
			t.Fatalf("editedContent 非空时应使用编辑内容，实际=%q", src.MarkdownContent)
		}
		if n := f.structurer.callCount(); n != 1 {
			t.Fatalf("structurer 应调用 1 次，实际 %d", n)
		}
		if got, ok := f.structurer.firstCall(); !ok || got.content != edited || got.meta.SourceType != "audio" || got.meta.Title != "meeting-recording.mp3" {
			t.Fatalf("structurer 入参不符：%+v", got)
		}
	})

	t.Run("empty_edited_content_uses_transcribed", func(t *testing.T) {
		f := newAudFixture(audPreview("ready"))
		empty := ""

		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, &empty)
		if err != nil {
			t.Fatalf("确认应成功，实际 err=%v", err)
		}
		if src.MarkdownContent != "原始转写文本" {
			t.Fatalf("editedContent 为空时应使用 TranscribedText，实际=%q", src.MarkdownContent)
		}
	})

	t.Run("structurer_error_degrades_to_original_content", func(t *testing.T) {
		f := newAudFixture(audPreview("ready"))
		f.structurer.setErr(stderrors.New("llm provider 502 bad gateway"))

		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		if err != nil {
			t.Fatalf("LLM 结构化失败应降级成功，实际 err=%v", err)
		}
		if src.MarkdownContent != "原始转写文本" {
			t.Fatalf("结构化失败应使用原始转写内容，实际=%q", src.MarkdownContent)
		}
		if got := f.store.statusOf(audPreviewID); got != "confirmed" {
			t.Fatalf("成功后 preview 状态应为 confirmed，实际=%q", got)
		}
	})

	t.Run("ingestion_nil_succeeds_without_vectorize", func(t *testing.T) {
		f := newAudFixture(audPreview("ready"))
		f.svc = NewImporterService(f.cfg, nil, f.storage, f.repo, nil, f.store, nil, f.structurer, nil, f.parent)

		src, err := f.svc.ConfirmAudio(audUserID, audPreviewID, nil)
		if err != nil {
			t.Fatalf("ingestionSvc 为 nil 时确认应成功，实际 err=%v", err)
		}
		if src.Vectorized {
			t.Fatal("ingestionSvc 为 nil 时 Vectorized 应保持 false")
		}
		if got := f.store.statusOf(audPreviewID); got != "confirmed" {
			t.Fatalf("成功后 preview 状态应为 confirmed，实际=%q", got)
		}
		if got := f.ing.deleteSnapshot(); len(got) != 0 {
			t.Fatalf("ingestionSvc 为 nil 时不应调用 DeleteSource，实际=%v", got)
		}
	})
}

// AC-AUD-01 接口契约：*cache.AudioPreviewCache 必须满足确认锁接口（B 生产代码同样断言）。
var _ AudioConfirmLockStore = (*cache.AudioPreviewCache)(nil)
