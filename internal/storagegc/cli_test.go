package storagegc

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type factoryCall struct {
	calls      int
	gotConfigs []string
}

func fakeFactory(store ObjectStore, refs ActiveRefs, buildErr error) (BackendFactory, *factoryCall) {
	fc := &factoryCall{}
	return func(configPath string) (ObjectStore, ActiveRefs, error) {
		fc.calls++
		fc.gotConfigs = append(fc.gotConfigs, configPath)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return store, refs, nil
	}, fc
}

// AC-OSS-04 用例 10：默认参数（不传 -execute）走 dry-run，不删除，退出码 0，stdout 非空
func TestRunCLIDefaultDryRun_ACOSS04(t *testing.T) {
	store := &fakeStore{objects: []Object{
		{Key: "uploads/old_orphan.pdf", Size: 4096, LastModified: time.Now().Add(-48 * time.Hour)},
	}}
	open, fc := fakeFactory(store, refsOf(), nil)
	var stdout, stderr bytes.Buffer

	code := RunCLI(context.Background(), nil, &stdout, &stderr, open)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%s", code, stderr.String())
	}
	if len(store.deleteCalls) != 0 {
		t.Fatalf("default dry-run must not call DeleteObject, got %v", store.deleteCalls)
	}
	if stdout.Len() == 0 {
		t.Fatal("stdout must be non-empty in dry-run")
	}
	if !strings.Contains(stdout.String(), "uploads/old_orphan.pdf") || !strings.Contains(stdout.String(), "4096") {
		t.Fatalf("stdout missing candidate details: %s", stdout.String())
	}
	if fc.calls != 1 || !equalStrings(fc.gotConfigs, []string{""}) {
		t.Fatalf("factory calls=%d configs=%v, want 1 call with default empty config", fc.calls, fc.gotConfigs)
	}

	// 指定 -config 应原样传给 BackendFactory
	stdout.Reset()
	stderr.Reset()
	store.deleteCalls = nil
	code = RunCLI(context.Background(), []string{"-config", "custom/config.yaml"}, &stdout, &stderr, open)
	if code != 0 || !equalStrings(fc.gotConfigs, []string{"", "custom/config.yaml"}) {
		t.Fatalf("config pass-through failed: code=%d configs=%v", code, fc.gotConfigs)
	}
}

// AC-OSS-04 用例 11：-execute 全部成功退出码 0
func TestRunCLIExecuteAllSuccess_ACOSS04(t *testing.T) {
	store := &fakeStore{objects: []Object{
		{Key: "uploads/a.bin", Size: 10, LastModified: time.Now().Add(-48 * time.Hour)},
		{Key: "uploads/b.bin", Size: 20, LastModified: time.Now().Add(-48 * time.Hour)},
	}}
	open, _ := fakeFactory(store, refsOf(), nil)
	var stdout, stderr bytes.Buffer

	code := RunCLI(context.Background(), []string{"-execute"}, &stdout, &stderr, open)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !equalStrings(store.deleteCalls, []string{"uploads/a.bin", "uploads/b.bin"}) {
		t.Fatalf("deleteCalls = %v", store.deleteCalls)
	}
	if !strings.Contains(stdout.String(), "DELETED uploads/a.bin") || !strings.Contains(stdout.String(), "deleted=2") {
		t.Fatalf("stdout missing delete results: %s", stdout.String())
	}
}

// AC-OSS-04 用例 12：-execute 有删除失败 → 退出码 1，stderr/stdout 体现失败计数，其余对象仍被尝试删除
func TestRunCLIExecutePartialFailureExit1_ACOSS04(t *testing.T) {
	store := &fakeStore{
		objects: []Object{
			{Key: "uploads/ok1.bin", Size: 10, LastModified: time.Now().Add(-48 * time.Hour)},
			{Key: "uploads/bad.bin", Size: 20, LastModified: time.Now().Add(-48 * time.Hour)},
			{Key: "uploads/ok2.bin", Size: 30, LastModified: time.Now().Add(-48 * time.Hour)},
		},
		deleteErrs: map[string][]error{
			"uploads/bad.bin": {errors.New("access denied")},
		},
	}
	open, _ := fakeFactory(store, refsOf(), nil)
	var stdout, stderr bytes.Buffer

	code := RunCLI(context.Background(), []string{"-execute", "-grace", "24h"}, &stdout, &stderr, open)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !equalStrings(store.deleteCalls, []string{"uploads/ok1.bin", "uploads/bad.bin", "uploads/ok2.bin"}) {
		t.Fatalf("all candidates must be attempted once: %v", store.deleteCalls)
	}
	if !strings.Contains(stdout.String(), "failed=1") || !strings.Contains(stdout.String(), "deleted=2") {
		t.Fatalf("stdout missing failed/deleted counts: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "FAILED uploads/bad.bin") {
		t.Fatalf("stdout missing FAILED line: %s", stdout.String())
	}
	if stderr.Len() == 0 || !strings.Contains(stderr.String(), "1") {
		t.Fatalf("stderr should report failure count, got: %s", stderr.String())
	}
}

// AC-OSS-04 用例 13：-grace 解析（0s / 1h 边界，非法值不调用后端）
func TestRunCLIGraceParsing_ACOSS04(t *testing.T) {
	makeStore := func() *fakeStore {
		now := time.Now()
		return &fakeStore{objects: []Object{
			{Key: "uploads/2h_ago.bin", Size: 1, LastModified: now.Add(-2 * time.Hour)},
			{Key: "uploads/30m_ago.bin", Size: 2, LastModified: now.Add(-30 * time.Minute)},
			{Key: "uploads/2s_ago.bin", Size: 4, LastModified: now.Add(-2 * time.Second)},
		}}
	}

	t.Run("-grace 1h keeps only 2h-old unreferenced object", func(t *testing.T) {
		store := makeStore()
		open, _ := fakeFactory(store, refsOf(), nil)
		var stdout, stderr bytes.Buffer
		code := RunCLI(context.Background(), []string{"-grace", "1h"}, &stdout, &stderr, open)
		if code != 0 {
			t.Fatalf("exit code = %d, stderr=%s", code, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "uploads/2h_ago.bin") || !strings.Contains(out, "candidates=1") {
			t.Fatalf("expected only 2h_ago candidate under grace=1h: %s", out)
		}
		if strings.Contains(out, "uploads/30m_ago.bin") || strings.Contains(out, "uploads/2s_ago.bin") {
			t.Fatalf("objects within 1h grace must not be candidates: %s", out)
		}
	})

	t.Run("-grace 0s makes recently uploaded unreferenced object candidate", func(t *testing.T) {
		store := makeStore()
		open, _ := fakeFactory(store, refsOf(), nil)
		var stdout, stderr bytes.Buffer
		code := RunCLI(context.Background(), []string{"-grace", "0s"}, &stdout, &stderr, open)
		if code != 0 {
			t.Fatalf("exit code = %d, stderr=%s", code, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "candidates=3") || !strings.Contains(out, "uploads/2s_ago.bin") {
			t.Fatalf("grace=0s should include 2s_ago object: %s", out)
		}
	})

	for _, bad := range []string{"not-a-duration", "-1h", "-5m"} {
		t.Run("invalid grace "+bad+" fails without calling backend", func(t *testing.T) {
			store := makeStore()
			open, fc := fakeFactory(store, refsOf(), nil)
			var stdout, stderr bytes.Buffer
			code := RunCLI(context.Background(), []string{"-grace", bad}, &stdout, &stderr, open)
			if code == 0 {
				t.Fatalf("invalid grace %q must exit non-zero", bad)
			}
			if fc.calls != 0 {
				t.Fatalf("backend factory must not be called for invalid grace %q", bad)
			}
			if stderr.Len() == 0 {
				t.Fatalf("stderr must explain invalid grace %q", bad)
			}
		})
	}

	t.Run("unknown flag fails without calling backend", func(t *testing.T) {
		open, fc := fakeFactory(&fakeStore{}, refsOf(), nil)
		var stdout, stderr bytes.Buffer
		code := RunCLI(context.Background(), []string{"-unknown-flag"}, &stdout, &stderr, open)
		if code == 0 || fc.calls != 0 || stderr.Len() == 0 {
			t.Fatalf("unknown flag must exit non-zero without backend: code=%d calls=%d", code, fc.calls)
		}
	})
}

// AC-OSS-04 用例 14：后端构建失败（open 返回 error）→ 退出码非 0，stderr 非空；前置读取失败同样退出码 1
func TestRunCLIBackendAndPrereqErrors_ACOSS04(t *testing.T) {
	t.Run("factory error -> exit 1 and stderr non-empty", func(t *testing.T) {
		open, _ := fakeFactory(nil, nil, errors.New("cannot connect to mysql"))
		var stdout, stderr bytes.Buffer
		code := RunCLI(context.Background(), []string{"-config", "missing.yaml", "-execute"}, &stdout, &stderr, open)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if stderr.Len() == 0 || !strings.Contains(stderr.String(), "cannot connect to mysql") {
			t.Fatalf("stderr must contain build error, got: %s", stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout should be empty on backend failure, got: %s", stdout.String())
		}
	})

	t.Run("ActiveFilePaths error -> exit 1 and zero deletes", func(t *testing.T) {
		store := &fakeStore{objects: []Object{{Key: "uploads/x", LastModified: time.Now().Add(-48 * time.Hour)}}}
		open, _ := fakeFactory(store, &fakeRefs{err: errors.New("db read failed")}, nil)
		var stdout, stderr bytes.Buffer
		code := RunCLI(context.Background(), []string{"-execute"}, &stdout, &stderr, open)
		if code != 1 || len(store.deleteCalls) != 0 || stderr.Len() == 0 {
			t.Fatalf("prereq read failure: code=%d deletes=%v stderr=%s", code, store.deleteCalls, stderr.String())
		}
	})

	t.Run("ListObjects error -> exit 1 and zero deletes", func(t *testing.T) {
		store := &fakeStore{listErr: errors.New("minio list failed")}
		open, _ := fakeFactory(store, refsOf(), nil)
		var stdout, stderr bytes.Buffer
		code := RunCLI(context.Background(), []string{"-execute"}, &stdout, &stderr, open)
		if code != 1 || len(store.deleteCalls) != 0 || stderr.Len() == 0 {
			t.Fatalf("list failure: code=%d deletes=%v stderr=%s", code, store.deleteCalls, stderr.String())
		}
	})
}
