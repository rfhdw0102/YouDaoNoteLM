package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"mime/multipart"
	"os"
	"regexp"
	"strings"
	"testing"

	"YoudaoNoteLm/internal/service/external/asr"
	"YoudaoNoteLm/pkg/cache"
)

// AC-OSS-03 doAudioTranscribe 临时 wav 用完即删 验收测试
// 契约：转换产物上传到 tmp/asr/<32hex>_16k.wav，拿到转换路径后立即注册 defer 删除；
// 转写成功/ASR 失败/获取 ASR 失败/缓存更新失败都要删临时 wav；转换失败回退原文件时不删原文件；删除失败仅记 Warn。

var _ AudioPreviewStore = (*cache.AudioPreviewCache)(nil)

type oss03FakePreviewStore struct {
	previews       map[string]*cache.AudioPreview
	updateErr      error
	saveErr        error
	updateCalls    int
	deletedPreview []string
}

func newOSS03FakePreviewStore(seeds ...*cache.AudioPreview) *oss03FakePreviewStore {
	s := &oss03FakePreviewStore{previews: make(map[string]*cache.AudioPreview)}
	for _, p := range seeds {
		cp := *p
		s.previews[p.PreviewID] = &cp
	}
	return s
}

func (s *oss03FakePreviewStore) Save(ctx context.Context, preview *cache.AudioPreview) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	cp := *preview
	s.previews[preview.PreviewID] = &cp
	return nil
}

func (s *oss03FakePreviewStore) Get(ctx context.Context, previewID string) (*cache.AudioPreview, error) {
	p, ok := s.previews[previewID]
	if !ok {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}

func (s *oss03FakePreviewStore) UpdateStatus(ctx context.Context, previewID string, status string) error {
	s.updateCalls++
	if s.updateErr != nil {
		return s.updateErr
	}
	p, ok := s.previews[previewID]
	if !ok {
		return stderrors.New("preview not found")
	}
	p.Status = status
	return nil
}

func (s *oss03FakePreviewStore) Delete(ctx context.Context, previewID string) error {
	s.deletedPreview = append(s.deletedPreview, previewID)
	delete(s.previews, previewID)
	return nil
}

func (s *oss03FakePreviewStore) Exists(ctx context.Context, previewID string) (bool, error) {
	_, ok := s.previews[previewID]
	return ok, nil
}

func (s *oss03FakePreviewStore) statusOf(previewID string) string {
	p, ok := s.previews[previewID]
	if !ok {
		return ""
	}
	return p.Status
}

func (s *oss03FakePreviewStore) textOf(previewID string) string {
	p, ok := s.previews[previewID]
	if !ok {
		return ""
	}
	return p.TranscribedText
}

func (s *oss03FakePreviewStore) drop(previewID string) {
	delete(s.previews, previewID)
}

type oss03FakeASR struct {
	rec           *ossRecorder
	text          string
	err           error
	calls         []string
	onTranscribe  func(filePath string)
}

func (a *oss03FakeASR) Transcribe(filePath string) (string, error) {
	a.calls = append(a.calls, filePath)
	if a.rec != nil {
		a.rec.add("asr.Transcribe(%s)", filePath)
	}
	if a.onTranscribe != nil {
		a.onTranscribe(filePath)
	}
	if a.err != nil {
		return "", a.err
	}
	return a.text, nil
}

type oss03FakeConfigSvc struct {
	ConfigService
	asrSvc asr.ASRService
	err    error
	calls  int
}

func (c *oss03FakeConfigSvc) GetASRService(userID uint) (asr.ASRService, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return c.asrSvc, nil
}

type oss03Fixture struct {
	rec       *ossRecorder
	store     *oss03FakePreviewStore
	fs        *ossFakeStorage
	cfg       *oss03FakeConfigSvc
	asrFake   *oss03FakeASR
	imp       *importerService
	previewID string
	origPath  string
}

func newOSS03Fixture(t *testing.T) *oss03Fixture {
	t.Helper()
	rec := &ossRecorder{}
	store := newOSS03FakePreviewStore()
	fs := &ossFakeStorage{rec: rec, deleteErrByPath: map[string]error{}}
	asrFake := &oss03FakeASR{rec: rec, text: "转写后的文本"}
	cfg := &oss03FakeConfigSvc{asrSvc: asrFake}

	svc := NewImporterService(cfg, nil, fs, nil, nil, store, nil, nil, nil)
	imp, ok := svc.(*importerService)
	if !ok {
		t.Fatalf("NewImporterService 应返回 *importerService，实际 %T", svc)
	}

	const previewID = "preview-oss-03"
	const origPath = "uploads/1700000000200-abcdef12.mp3"
	store.previews[previewID] = &cache.AudioPreview{
		PreviewID:  previewID,
		UserID:     ossUserID,
		NotebookID: ossNotebookID,
		FileName:   "recording.mp3",
		FilePath:   origPath,
		FileSize:   1024,
		Status:     "pending",
	}
	return &oss03Fixture{
		rec:       rec,
		store:     store,
		fs:        fs,
		cfg:       cfg,
		asrFake:   asrFake,
		imp:       imp,
		previewID: previewID,
		origPath:  origPath,
	}
}

var oss03TempKeyPattern = regexp.MustCompile(`^tmp/asr/[0-9a-f]{32}_16k\.wav$`)

const oss03TempKey = "tmp/asr/0123456789abcdef0123456789abcdef_16k.wav"

func (f *oss03Fixture) run(convertFn func(filePath, ext string) (string, error)) {
	f.imp.convertAudioFn = convertFn
	f.imp.doAudioTranscribe(f.previewID, ossUserID, &multipart.FileHeader{Filename: "recording.mp3"}, f.origPath, ".mp3")
}

func TestOss03_TranscribeSuccessDeletesTempWavKeepsOriginal(t *testing.T) {
	// # AC-OSS-03
	f := newOSS03Fixture(t)
	var gotPath, gotExt string
	f.run(func(filePath, ext string) (string, error) {
		gotPath, gotExt = filePath, ext
		return oss03TempKey, nil
	})

	if !oss03TempKeyPattern.MatchString(oss03TempKey) {
		t.Fatalf("测试临时 key 应以 tmp/asr/ 开头并匹配 32hex_16k.wav，实际=%q", oss03TempKey)
	}
	if gotPath != f.origPath || gotExt != ".mp3" {
		t.Fatalf("转换函数应以原路径/扩展名调用，实际 path=%q ext=%q", gotPath, gotExt)
	}
	if len(f.asrFake.calls) != 1 || f.asrFake.calls[0] != oss03TempKey {
		t.Fatalf("ASR 应使用转换后的临时 wav 路径转写，实际 calls=%v", f.asrFake.calls)
	}
	if got := f.store.statusOf(f.previewID); got != "ready" {
		t.Fatalf("转写成功后 preview 状态应为 ready，实际=%q", got)
	}
	if got := f.store.textOf(f.previewID); got != "转写后的文本" {
		t.Fatalf("转写成功后应写入 TranscribedText，实际=%q", got)
	}
	deleted := f.fs.deletedPaths()
	if len(deleted) != 1 || deleted[0] != oss03TempKey {
		t.Fatalf("storage.Delete 调用序列应恰为 [%s]，实际=%v", oss03TempKey, deleted)
	}
	for _, p := range deleted {
		if p == f.origPath {
			t.Fatalf("绝不应删除原始上传文件 %q", f.origPath)
		}
	}
	ossRequireOrder(t, f.rec.snapshot(),
		fmt.Sprintf("asr.Transcribe(%s)", oss03TempKey),
		fmt.Sprintf("storage.Delete(%s)", oss03TempKey),
	)
}

func TestOss03_TranscribeFailureStillDeletesTempWav(t *testing.T) {
	// # AC-OSS-03
	f := newOSS03Fixture(t)
	f.asrFake.err = stderrors.New("asr provider error")
	f.run(func(filePath, ext string) (string, error) { return oss03TempKey, nil })

	if got := f.store.statusOf(f.previewID); got != "failed" {
		t.Fatalf("ASR 失败后 preview 状态应为 failed，实际=%q", got)
	}
	deleted := f.fs.deletedPaths()
	if len(deleted) != 1 || deleted[0] != oss03TempKey {
		t.Fatalf("ASR 失败后仍应删除临时 wav 恰 1 次，实际=%v", deleted)
	}
	if deleted[0] == f.origPath {
		t.Fatalf("ASR 失败也不应删除原文件 %q", f.origPath)
	}
}

func TestOss03_GetASRServiceFailureStillDeletesTempWav(t *testing.T) {
	// # AC-OSS-03
	f := newOSS03Fixture(t)
	f.cfg.err = stderrors.New("asr not configured")
	f.run(func(filePath, ext string) (string, error) { return oss03TempKey, nil })

	if f.cfg.calls != 1 {
		t.Fatalf("应调用 GetASRService 1 次，实际 %d 次", f.cfg.calls)
	}
	if got := f.store.statusOf(f.previewID); got != "failed" {
		t.Fatalf("获取 ASR 服务失败后 preview 状态应为 failed，实际=%q", got)
	}
	deleted := f.fs.deletedPaths()
	if len(deleted) != 1 || deleted[0] != oss03TempKey {
		t.Fatalf("获取 ASR 服务失败后临时 wav 仍应被删 1 次，实际=%v", deleted)
	}
}

func TestOss03_UpdatePreviewCacheFailureStillDeletesTempWav(t *testing.T) {
	// # AC-OSS-03
	t.Run("preview_missing_after_transcribe", func(t *testing.T) {
		f := newOSS03Fixture(t)
		f.asrFake.onTranscribe = func(string) { f.store.drop(f.previewID) }
		f.run(func(filePath, ext string) (string, error) { return oss03TempKey, nil })

		if got := f.store.statusOf(f.previewID); got != "" {
			t.Fatalf("preview 已被移除，状态应不存在，实际=%q", got)
		}
		deleted := f.fs.deletedPaths()
		if len(deleted) != 1 || deleted[0] != oss03TempKey {
			t.Fatalf("转写完成后更新缓存失败仍应删除临时 wav 1 次，实际=%v", deleted)
		}
	})

	t.Run("save_ready_error", func(t *testing.T) {
		f := newOSS03Fixture(t)
		f.asrFake.onTranscribe = func(string) { f.store.saveErr = stderrors.New("redis down") }
		f.run(func(filePath, ext string) (string, error) { return oss03TempKey, nil })

		deleted := f.fs.deletedPaths()
		if len(deleted) != 1 || deleted[0] != oss03TempKey {
			t.Fatalf("保存转写结果失败仍应删除临时 wav 1 次，实际=%v", deleted)
		}
	})
}

func TestOss03_ConvertFailureUsesOriginalAndDeletesNothing(t *testing.T) {
	// # AC-OSS-03
	f := newOSS03Fixture(t)
	f.run(func(filePath, ext string) (string, error) {
		return "", stderrors.New("ffmpeg not found")
	})

	if len(f.asrFake.calls) != 1 || f.asrFake.calls[0] != f.origPath {
		t.Fatalf("转换失败应回退用原文件路径调用 ASR，实际 calls=%v", f.asrFake.calls)
	}
	if got := f.store.statusOf(f.previewID); got != "ready" {
		t.Fatalf("回退原文件转写成功后状态应为 ready，实际=%q", got)
	}
	if deleted := f.fs.deletedPaths(); len(deleted) != 0 {
		t.Fatalf("转换失败未生成 wav 时不应有任何 storage.Delete 调用（原文件绝不删），实际=%v", deleted)
	}
}

func TestOss03_UpdateStatusProcessingFailureSkipsConvertAndDelete(t *testing.T) {
	// # AC-OSS-03
	f := newOSS03Fixture(t)
	f.store.updateErr = stderrors.New("redis unavailable")
	convertCalled := false
	f.run(func(filePath, ext string) (string, error) {
		convertCalled = true
		return oss03TempKey, nil
	})

	if convertCalled {
		t.Fatal("UpdateStatus(processing) 失败时不应调用转换函数")
	}
	if len(f.asrFake.calls) != 0 {
		t.Fatalf("UpdateStatus(processing) 失败时不应调用 ASR，实际 calls=%v", f.asrFake.calls)
	}
	if deleted := f.fs.deletedPaths(); len(deleted) != 0 {
		t.Fatalf("UpdateStatus(processing) 失败时不应调用 storage.Delete，实际=%v", deleted)
	}
}

func TestOss03_StorageDeleteErrorDoesNotBreakReadyPreview(t *testing.T) {
	// # AC-OSS-03
	f := newOSS03Fixture(t)
	f.fs.deleteErr = stderrors.New("minio delete failed")
	f.run(func(filePath, ext string) (string, error) { return oss03TempKey, nil })

	if got := f.store.statusOf(f.previewID); got != "ready" {
		t.Fatalf("storage.Delete 返回错误不应影响 preview 变为 ready，实际状态=%q", got)
	}
	if got := f.store.textOf(f.previewID); got != "转写后的文本" {
		t.Fatalf("storage.Delete 返回错误不应影响 TranscribedText 写入，实际=%q", got)
	}
	deleted := f.fs.deletedPaths()
	if len(deleted) != 1 || deleted[0] != oss03TempKey {
		t.Fatalf("应尝试删除临时 wav 1 次，实际=%v", deleted)
	}
}

func TestOss03_ConvertAudioWithFFMPEGUsesTempASRObjectKey(t *testing.T) {
	// # AC-OSS-03
	data, err := os.ReadFile("importer_service.go")
	if err != nil {
		t.Fatalf("读取 importer_service.go 失败: %v", err)
	}
	src := string(data)
	if !strings.Contains(src, "GenerateTempASRObjectKey") {
		t.Fatal("convertAudioWithFFMPEG 应使用 storage.GenerateTempASRObjectKey 生成 tmp/asr/<32hex>_16k.wav 上传 key")
	}
	if !strings.Contains(src, "convertAudioFn") {
		t.Fatal("importerService 应提供可注入的 convertAudioFn 字段供测试替换转换函数")
	}
	if !strings.Contains(src, "AudioPreviewStore") {
		t.Fatal("importer 应声明 AudioPreviewStore 接口作为 previewCache 类型")
	}
}
