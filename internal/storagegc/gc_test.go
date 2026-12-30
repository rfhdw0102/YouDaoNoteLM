package storagegc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	objects      []Object
	listErr      error
	listCalls    int
	listPrefixes []string
	deleteCalls  []string // 记录每一次 DeleteObject 的 key（用于检查次数与顺序）
	deleteErrs   map[string][]error
}

func (f *fakeStore) ListObjects(ctx context.Context, prefix string) ([]Object, error) {
	f.listCalls++
	f.listPrefixes = append(f.listPrefixes, prefix)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]Object(nil), f.objects...), nil
}

func (f *fakeStore) DeleteObject(ctx context.Context, key string) error {
	f.deleteCalls = append(f.deleteCalls, key)
	if f.deleteErrs != nil {
		if errs, ok := f.deleteErrs[key]; ok && len(errs) > 0 {
			err := errs[0]
			f.deleteErrs[key] = errs[1:]
			return err
		}
	}
	return nil
}

type fakeRefs struct {
	paths map[string]struct{}
	err   error
	calls int
}

func (f *fakeRefs) ActiveFilePaths(ctx context.Context) (map[string]struct{}, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	cp := make(map[string]struct{}, len(f.paths))
	for k := range f.paths {
		cp[k] = struct{}{}
	}
	return cp, nil
}

func fixedNow() time.Time {
	return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
}

func refsOf(paths ...string) *fakeRefs {
	m := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		m[p] = struct{}{}
	}
	return &fakeRefs{paths: m}
}

func candidateKeys(sum Summary) []string {
	keys := make([]string, 0, len(sum.Candidates))
	for _, o := range sum.Candidates {
		keys = append(keys, o.Key)
	}
	return keys
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// AC-OSS-04 用例 1：活跃引用保留（即使早于宽限期也不进入候选，dry-run 与 execute 都不删除）
func TestRunActiveRefsKept_ACOSS04(t *testing.T) {
	now := fixedNow()
	old := now.Add(-72 * time.Hour)
	objects := []Object{
		{Key: "uploads/active_old.bin", Size: 100, LastModified: old},
		{Key: "uploads/orphan_old.bin", Size: 200, LastModified: old},
	}
	for _, mode := range []struct {
		name    string
		execute bool
	}{{"dry-run", false}, {"execute", true}} {
		t.Run(mode.name, func(t *testing.T) {
			store := &fakeStore{objects: objects}
			refs := refsOf("uploads/active_old.bin", "")
			sum, err := Run(context.Background(), store, refs, Options{Execute: mode.execute, Grace: 24 * time.Hour, Now: now})
			if err != nil {
				t.Fatalf("Run returned unexpected error: %v", err)
			}
			if got := candidateKeys(sum); !equalStrings(got, []string{"uploads/orphan_old.bin"}) {
				t.Fatalf("candidates = %v, want [uploads/orphan_old.bin]", got)
			}
			if sum.CandidateBytes != 200 {
				t.Fatalf("CandidateBytes = %d, want 200", sum.CandidateBytes)
			}
			for _, k := range store.deleteCalls {
				if k == "uploads/active_old.bin" {
					t.Fatalf("active referenced object was deleted: deleteCalls=%v", store.deleteCalls)
				}
			}
			if strings.Contains(sum.Output, "DELETED uploads/active_old.bin") {
				t.Fatalf("active object appears as deleted in output: %s", sum.Output)
			}
			if mode.execute {
				if !equalStrings(sum.Deleted, []string{"uploads/orphan_old.bin"}) {
					t.Fatalf("Deleted = %v, want [uploads/orphan_old.bin]", sum.Deleted)
				}
			} else if len(store.deleteCalls) != 0 || len(sum.Deleted) != 0 || len(sum.Failed) != 0 {
				t.Fatalf("dry-run must not delete: calls=%v deleted=%v failed=%v", store.deleteCalls, sum.Deleted, sum.Failed)
			}
		})
	}
}

// AC-OSS-04 用例 2：无引用且超宽限 → 进入 Candidates；dry-run 时 DeleteObject 0 次
func TestRunOrphanPastGraceCandidateDryRunNoDelete_ACOSS04(t *testing.T) {
	now := fixedNow()
	store := &fakeStore{objects: []Object{
		{Key: "uploads/orphan1.pdf", Size: 1234, LastModified: now.Add(-25 * time.Hour)},
		{Key: "uploads/orphan2.pdf", Size: 766, LastModified: now.Add(-48 * time.Hour)},
	}}
	sum, err := Run(context.Background(), store, refsOf(), Options{Execute: false, Grace: 24 * time.Hour, Now: now})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if len(sum.Candidates) != 2 || sum.CandidateBytes != 2000 {
		t.Fatalf("candidates=%d bytes=%d, want 2 / 2000", len(sum.Candidates), sum.CandidateBytes)
	}
	if len(store.deleteCalls) != 0 {
		t.Fatalf("dry-run DeleteObject calls = %v, want none", store.deleteCalls)
	}
	if len(sum.Deleted) != 0 || len(sum.Failed) != 0 {
		t.Fatalf("dry-run Deleted/Failed must be empty, got %v / %v", sum.Deleted, sum.Failed)
	}
	if !strings.Contains(sum.Output, "candidates=2") || !strings.Contains(sum.Output, "bytes=2000") {
		t.Fatalf("dry-run summary line missing counts/bytes: %s", sum.Output)
	}
}

// AC-OSS-04 用例 3：无引用但未超宽限（晚于 cutoff 或恰等于 cutoff）→ 保留；Grace==0 时 cutoff=now
func TestRunWithinGraceOrEqualCutoffKept_ACOSS04(t *testing.T) {
	now := fixedNow()
	grace := 24 * time.Hour
	cutoff := now.Add(-grace)
	store := &fakeStore{objects: []Object{
		{Key: "uploads/eq_cutoff.bin", Size: 10, LastModified: cutoff},
		{Key: "uploads/after_cutoff.bin", Size: 20, LastModified: cutoff.Add(time.Second)},
		{Key: "uploads/before_cutoff.bin", Size: 30, LastModified: cutoff.Add(-time.Nanosecond)},
	}}
	sum, err := Run(context.Background(), store, refsOf(), Options{Execute: true, Grace: grace, Now: now})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if got := candidateKeys(sum); !equalStrings(got, []string{"uploads/before_cutoff.bin"}) {
		t.Fatalf("candidates = %v, want only before_cutoff.bin", got)
	}
	if !equalStrings(store.deleteCalls, []string{"uploads/before_cutoff.bin"}) {
		t.Fatalf("deleteCalls = %v", store.deleteCalls)
	}

	// Grace == 0：cutoff = now，仅严格早于 now 的算候选
	store2 := &fakeStore{objects: []Object{
		{Key: "uploads/now_obj", Size: 1, LastModified: now},
		{Key: "uploads/1s_ago", Size: 2, LastModified: now.Add(-time.Second)},
	}}
	sum2, err := Run(context.Background(), store2, refsOf(), Options{Execute: false, Grace: 0, Now: now})
	if err != nil {
		t.Fatalf("Run grace=0 error: %v", err)
	}
	if got := candidateKeys(sum2); !equalStrings(got, []string{"uploads/1s_ago"}) {
		t.Fatalf("grace=0 candidates = %v, want [uploads/1s_ago]", got)
	}
}

// AC-OSS-04 用例 4：非 uploads/ 前缀即使无引用且很旧也忽略（不进入候选、不打印、不删除）
func TestRunNonUploadsPrefixIgnored_ACOSS04(t *testing.T) {
	now := fixedNow()
	old := now.Add(-365 * 24 * time.Hour)
	store := &fakeStore{objects: []Object{
		{Key: "avatars/1.png", Size: 111, LastModified: old},
		{Key: "tmp/asr/x_16k.wav", Size: 222, LastModified: old},
		{Key: "other/file.bin", Size: 333, LastModified: old},
		{Key: "uploads/orphan.bin", Size: 444, LastModified: old},
	}}
	// 即使 ListObjects 返回非前缀对象，Run 也必须自行过滤
	sum, err := Run(context.Background(), store, refsOf(), Options{Execute: true, Grace: 24 * time.Hour, Now: now})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if store.listCalls != 1 || !equalStrings(store.listPrefixes, []string{UploadsPrefix}) {
		t.Fatalf("ListObjects calls=%d prefixes=%v, want 1 call with uploads/", store.listCalls, store.listPrefixes)
	}
	if got := candidateKeys(sum); !equalStrings(got, []string{"uploads/orphan.bin"}) {
		t.Fatalf("candidates = %v", got)
	}
	if !equalStrings(store.deleteCalls, []string{"uploads/orphan.bin"}) {
		t.Fatalf("deleteCalls = %v", store.deleteCalls)
	}
	for _, forbidden := range []string{"avatars/1.png", "tmp/asr/x_16k.wav", "other/file.bin"} {
		if strings.Contains(sum.Output, forbidden) {
			t.Fatalf("non-uploads key %q printed in Output: %s", forbidden, sum.Output)
		}
	}
}

// AC-OSS-04 用例 5：execute 全部成功：每个候选 DeleteObject 恰 1 次，Deleted 覆盖全部候选，Failed 为空
func TestRunExecuteAllSuccess_ACOSS04(t *testing.T) {
	now := fixedNow()
	store := &fakeStore{objects: []Object{
		{Key: "uploads/a.bin", Size: 100, LastModified: now.Add(-30 * time.Hour)},
		{Key: "uploads/b.bin", Size: 200, LastModified: now.Add(-40 * time.Hour)},
		{Key: "uploads/keep.bin", Size: 300, LastModified: now.Add(-50 * time.Hour)},
	}}
	sum, err := Run(context.Background(), store, refsOf("uploads/keep.bin"), Options{Execute: true, Grace: 24 * time.Hour, Now: now})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	wantDeleted := []string{"uploads/a.bin", "uploads/b.bin"}
	if !equalStrings(store.deleteCalls, wantDeleted) {
		t.Fatalf("deleteCalls = %v, want %v (each exactly once)", store.deleteCalls, wantDeleted)
	}
	if !equalStrings(sum.Deleted, wantDeleted) {
		t.Fatalf("Deleted = %v, want %v", sum.Deleted, wantDeleted)
	}
	if len(sum.Failed) != 0 {
		t.Fatalf("Failed = %v, want empty", sum.Failed)
	}
	if sum.CandidateBytes != 300 {
		t.Fatalf("CandidateBytes = %d, want 300", sum.CandidateBytes)
	}
	if !strings.Contains(sum.Output, "deleted=2") || !strings.Contains(sum.Output, "failed=0") {
		t.Fatalf("execute summary counts missing in Output: %s", sum.Output)
	}
}

// AC-OSS-04 用例 6：execute 单条失败仍继续且失败计数正确，Run 返回 nil error，且失败项不自动重试
func TestRunExecuteSingleFailureContinuesNoRetry_ACOSS04(t *testing.T) {
	now := fixedNow()
	boom := errors.New("minio unavailable")
	// 第 2 条第一次返回错误，第二次会成功；若实现错误地自动重试，本测试会失败
	store := &fakeStore{
		objects: []Object{
			{Key: "uploads/1.bin", Size: 10, LastModified: now.Add(-30 * time.Hour)},
			{Key: "uploads/2.bin", Size: 20, LastModified: now.Add(-31 * time.Hour)},
			{Key: "uploads/3.bin", Size: 30, LastModified: now.Add(-32 * time.Hour)},
		},
		deleteErrs: map[string][]error{
			"uploads/2.bin": {boom, nil},
		},
	}
	sum, err := Run(context.Background(), store, refsOf(), Options{Execute: true, Grace: 24 * time.Hour, Now: now})
	if err != nil {
		t.Fatalf("Run must return nil error on single delete failure, got: %v", err)
	}
	wantCalls := []string{"uploads/1.bin", "uploads/2.bin", "uploads/3.bin"}
	if !equalStrings(store.deleteCalls, wantCalls) {
		t.Fatalf("deleteCalls = %v, want %v (no retry, continue in order)", store.deleteCalls, wantCalls)
	}
	if !equalStrings(sum.Deleted, []string{"uploads/1.bin", "uploads/3.bin"}) {
		t.Fatalf("Deleted = %v", sum.Deleted)
	}
	if len(sum.Failed) != 1 || sum.Failed[0].Key != "uploads/2.bin" || !errors.Is(sum.Failed[0].Err, boom) {
		t.Fatalf("Failed = %+v, want 1 item for uploads/2.bin with boom error", sum.Failed)
	}
	if !strings.Contains(sum.Output, "FAILED uploads/2.bin") || !strings.Contains(sum.Output, boom.Error()) {
		t.Fatalf("Output missing FAILED line with error text: %s", sum.Output)
	}
	if !strings.Contains(sum.Output, "deleted=2") || !strings.Contains(sum.Output, "failed=1") {
		t.Fatalf("Output missing execute success/fail counts: %s", sum.Output)
	}
}

// AC-OSS-04 用例 7：前置读取失败顺序与零副作用
func TestRunPrerequisiteReadFailures_ACOSS04(t *testing.T) {
	now := fixedNow()
	refsErr := errors.New("db connection refused")
	listErr := errors.New("minio list failed")

	t.Run("ActiveFilePaths fails -> no ListObjects no Delete", func(t *testing.T) {
		store := &fakeStore{objects: []Object{{Key: "uploads/a", LastModified: now.Add(-48 * time.Hour)}}}
		refs := &fakeRefs{err: refsErr}
		_, err := Run(context.Background(), store, refs, Options{Execute: true, Grace: 24 * time.Hour, Now: now})
		if !errors.Is(err, refsErr) {
			t.Fatalf("err = %v, want wrapped refsErr", err)
		}
		if store.listCalls != 0 || len(store.deleteCalls) != 0 {
			t.Fatalf("ListObjects/DeleteObject must not be called: list=%d delete=%v", store.listCalls, store.deleteCalls)
		}
		if refs.calls != 1 {
			t.Fatalf("ActiveFilePaths calls = %d, want 1", refs.calls)
		}
	})

	t.Run("ListObjects fails -> no Delete", func(t *testing.T) {
		store := &fakeStore{listErr: listErr}
		refs := refsOf()
		sum, err := Run(context.Background(), store, refs, Options{Execute: true, Grace: 24 * time.Hour, Now: now})
		if !errors.Is(err, listErr) {
			t.Fatalf("err = %v, want wrapped listErr", err)
		}
		if refs.calls != 1 || store.listCalls != 1 {
			t.Fatalf("refs.calls=%d store.listCalls=%d, want 1 and 1", refs.calls, store.listCalls)
		}
		if len(store.deleteCalls) != 0 || len(sum.Candidates) != 0 || sum.Output != "" {
			t.Fatalf("unexpected side effects on list failure: sum=%+v deletes=%v", sum, store.deleteCalls)
		}
	})
}

// AC-OSS-04 用例 8 & 9：dry-run 状态不变断言、汇总数字与候选一致、Output 字段完整；Options 参数校验与零值 Now
func TestRunDryRunStateAndOutputAndOptions_ACOSS04(t *testing.T) {
	now := fixedNow().Add(12345 * time.Millisecond) // 非整秒时间，验证 RFC3339 格式输出

	t.Run("negative grace returns error without touching backends", func(t *testing.T) {
		store := &fakeStore{}
		refs := refsOf()
		_, err := Run(context.Background(), store, refs, Options{Grace: -time.Second, Now: now})
		if err == nil {
			t.Fatal("expected error for negative grace")
		}
		if store.listCalls != 0 || refs.calls != 0 || len(store.deleteCalls) != 0 {
			t.Fatalf("negative grace must not touch backends")
		}
	})

	t.Run("dry-run output contains key size RFC3339 last_modified and summary", func(t *testing.T) {
		store := &fakeStore{objects: []Object{
			{Key: "uploads/keep.mp4", Size: 9999, LastModified: now.Add(-2 * time.Hour)},
			{Key: "uploads/x.mp4", Size: 12345, LastModified: now.Add(-25 * time.Hour)},
			{Key: "uploads/y.mp4", Size: 678, LastModified: now.Add(-50 * time.Hour)},
		}}
		refs := refsOf("uploads/keep.mp4")
		sum, err := Run(context.Background(), store, refs, Options{Grace: 24 * time.Hour, Now: now})
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
		if len(store.deleteCalls) != 0 || len(sum.Deleted) != 0 || len(sum.Failed) != 0 {
			t.Fatalf("dry-run mutated state: deleteCalls=%v Deleted=%v Failed=%v", store.deleteCalls, sum.Deleted, sum.Failed)
		}
		var total int64
		for _, c := range sum.Candidates {
			total += c.Size
			// Output 应包含 key、size、RFC3339 last_modified
			ts := c.LastModified.Format(time.RFC3339)
			if !strings.Contains(sum.Output, c.Key) ||
				!strings.Contains(sum.Output, fmt.Sprintf("%d", c.Size)) ||
				!strings.Contains(sum.Output, ts) {
				t.Fatalf("Output missing fields for %+v: %s", c, sum.Output)
			}
		}
		if sum.CandidateBytes != total || total != 13023 {
			t.Fatalf("CandidateBytes = %d, computed = %d, want 13023", sum.CandidateBytes, total)
		}
		if strings.Contains(sum.Output, "uploads/keep.mp4") {
			t.Fatalf("active object should not appear in candidate lines: %s", sum.Output)
		}
	})

	t.Run("zero Now defaults to time.Now", func(t *testing.T) {
		store := &fakeStore{objects: []Object{
			{Key: "uploads/ancient.bin", Size: 1, LastModified: time.Now().Add(-365 * 24 * time.Hour)},
		}}
		sum, err := Run(context.Background(), store, refsOf(), Options{Execute: false, Grace: 24 * time.Hour})
		if err != nil || len(sum.Candidates) != 1 {
			t.Fatalf("zero Now should use time.Now and find ancient candidate, got sum=%+v err=%v", sum, err)
		}
	})
}
