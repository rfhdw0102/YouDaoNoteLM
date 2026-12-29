package service

import (
	stderrors "errors"
	"fmt"
	"strings"
	"testing"

	"YoudaoNoteLm/internal/model/entity"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

// AC-OSS-02 NotebookService.Delete 验收测试
// 契约：先分页取全量 source（失败则中止且零副作用），再对每个 source 执行向量/父块/摘要/对象清理，
// source 软删成功后才按引用计数删对象，最后软删 notebook（source 软删失败也要执行）。

func ossIndex(events []string, want string) int {
	for i, e := range events {
		if e == want {
			return i
		}
	}
	return -1
}

func ossAllAfter(t *testing.T, events []string, prefix string, anchor string) {
	t.Helper()
	anchorIdx := ossIndex(events, anchor)
	if anchorIdx < 0 {
		t.Fatalf("未找到锚点事件 %q；events=%v", anchor, events)
	}
	for _, e := range events {
		if strings.HasPrefix(e, prefix) {
			if i := ossIndex(events, e); i < anchorIdx {
				t.Fatalf("事件 %q 不应早于 %q；events=%v", e, anchor, events)
			}
		}
	}
}

func ossRequireLastEvent(t *testing.T, events []string, want string) {
	t.Helper()
	if len(events) == 0 {
		t.Fatalf("事件序列为空，期望最后一项为 %q", want)
	}
	if last := events[len(events)-1]; last != want {
		t.Fatalf("最后一项事件应为 %q，实际=%q；events=%v", want, last, events)
	}
}

func ossAddNotebook(f *ossFixture, notebookID, ownerID uint) {
	f.nbRepo.notebooks[notebookID] = &entity.Notebook{
		BaseEntity: entity.BaseEntity{ID: notebookID},
		UserID:     ownerID,
		Name:       fmt.Sprintf("notebook-%d", notebookID),
	}
}

func TestOss02_NotebookDeleteCleansAllSourcesInOrder(t *testing.T) {
	// # AC-OSS-02
	const fp1 = "uploads/1700000000101-aaaaaaaa.pdf"
	const fp2 = "uploads/1700000000102-bbbbbbbb.pdf"
	const fp3 = "uploads/1700000000103-cccccccc.pdf"
	s1 := ossSource(1, ossUserID, ossNotebookID, fp1)
	s2 := ossSource(2, ossUserID, ossNotebookID, fp2)
	s3 := ossSource(3, ossUserID, ossNotebookID, fp3)
	s1.Vectorized = false
	s2.Vectorized = false
	s3.Vectorized = false
	f := newOSSSourceFixture(s1, s2, s3)
	ossAddNotebook(f, ossNotebookID, ossUserID)

	if err := f.notebookSvc.Delete(ossUserID, ossNotebookID); err != nil {
		t.Fatalf("NotebookService.Delete 应成功，实际 err=%v", err)
	}
	events := f.rec.snapshot()

	// 先全量拉取 source，再做任何删除。
	firstListIdx := -1
	for i, e := range events {
		if strings.HasPrefix(e, "repo.ListByNotebook(") {
			firstListIdx = i
			break
		}
	}
	if firstListIdx < 0 {
		t.Fatalf("应调用 ListByNotebook 分页拉取 source，events=%v", events)
	}
	for _, e := range events {
		if strings.HasPrefix(e, "DeleteSource(") || strings.HasPrefix(e, "parent.DeleteBySourceID(") ||
			strings.HasPrefix(e, "repo.DeleteByNotebookID(") || strings.HasPrefix(e, "repo.CountActiveByFilePath(") ||
			strings.HasPrefix(e, "storage.Delete(") || strings.HasPrefix(e, "notebook.Delete(") {
			if ossIndex(events, e) < firstListIdx {
				t.Fatalf("删除事件 %q 不应早于 ListByNotebook；events=%v", e, events)
			}
		}
	}

	for _, id := range []uint{1, 2, 3} {
		if n := ossCountExact(events, fmt.Sprintf("DeleteSource(user=1,source=%d)", id)); n != 1 {
			t.Errorf("source %d 应调用 DeleteSource 恰 1 次（Vectorized=false 也必须调用），实际 %d 次；events=%v", id, n, events)
		}
		if n := ossCountExact(events, fmt.Sprintf("parent.DeleteBySourceID(%d)", id)); n != 1 {
			t.Errorf("source %d 应调用 parent.DeleteBySourceID 恰 1 次，实际 %d 次；events=%v", id, n, events)
		}
	}
	// 每条 source 先向量后父块。
	for _, id := range []uint{1, 2, 3} {
		ossRequireOrder(t, events,
			fmt.Sprintf("DeleteSource(user=1,source=%d)", id),
			fmt.Sprintf("parent.DeleteBySourceID(%d)", id),
		)
	}
	if n := ossCountExact(events, "repo.DeleteByNotebookID(11)"); n != 1 {
		t.Fatalf("应调用 DeleteByNotebookID(11) 恰 1 次，实际 %d 次；events=%v", n, events)
	}
	if n := ossCountExact(events, "notebook.Delete(11)"); n != 1 {
		t.Fatalf("应调用 notebookRepo.Delete(11) 恰 1 次，实际 %d 次；events=%v", n, events)
	}

	// DB 软删之后才计数并删对象；去重后 3 条路径各删 1 次。
	ossRequireOrder(t, events,
		"repo.DeleteByNotebookID(11)",
		"repo.CountActiveByFilePath("+fp1+")",
		"storage.Delete("+fp1+")",
		"repo.CountActiveByFilePath("+fp2+")",
		"storage.Delete("+fp2+")",
		"repo.CountActiveByFilePath("+fp3+")",
		"storage.Delete("+fp3+")",
		"notebook.Delete(11)",
	)
	ossRequireLastEvent(t, events, "notebook.Delete(11)")
	if got := f.fs.deletedPaths(); len(got) != 3 {
		t.Fatalf("应删除 3 个对象，实际=%v", got)
	}
	if got := f.repo.activeIDs(); len(got) != 0 {
		t.Fatalf("source 应全部软删，剩余=%v", got)
	}
}

func TestOss02_NotebookDeleteSharedPathAndExternalReference(t *testing.T) {
	// # AC-OSS-02
	const fpShared = "uploads/1700000000104-dddddddd.pdf"
	const fpExternal = "uploads/1700000000105-eeeeeeee.pdf"
	const fpFree = "uploads/1700000000106-ffffffff.pdf"
	const otherNotebookID uint = 22
	f := newOSSSourceFixture(
		ossSource(1, ossUserID, ossNotebookID, fpShared),
		ossSource(2, ossUserID, ossNotebookID, fpShared),
		ossSource(3, ossUserID, ossNotebookID, fpExternal),
		ossSource(4, ossUserID, ossNotebookID, fpFree),
		ossSource(5, ossUserID, otherNotebookID, fpExternal),
	)
	ossAddNotebook(f, ossNotebookID, ossUserID)

	if err := f.notebookSvc.Delete(ossUserID, ossNotebookID); err != nil {
		t.Fatalf("NotebookService.Delete 应成功，实际 err=%v", err)
	}
	events := f.rec.snapshot()
	if n := ossCountExact(events, "repo.CountActiveByFilePath("+fpShared+")"); n != 1 {
		t.Fatalf("共享路径应去重后只计数 1 次，实际 %d 次；events=%v", n, events)
	}
	got := f.fs.deletedPaths()
	if len(got) != 2 || got[0] != fpShared || got[1] != fpFree {
		t.Fatalf("共享路径只删 1 次、仍被其它笔记本引用的路径不删、无引用路径删除；实际 deleted=%v", got)
	}
	if ossIndex(events, "storage.Delete("+fpExternal+")") >= 0 {
		t.Fatalf("仍被其它笔记本活跃 source 引用的路径不应删除，events=%v", events)
	}
	if ids := f.repo.activeIDs(); len(ids) != 1 || ids[0] != 5 {
		t.Fatalf("其它笔记本的 source 5 应保留，剩余=%v", ids)
	}
}

func TestOss02_NotebookDeletePaginatesAllSources(t *testing.T) {
	// # AC-OSS-02
	const total = 205
	sources := make([]*entity.Source, 0, total)
	for i := 1; i <= total; i++ {
		sources = append(sources, ossSource(uint(i), ossUserID, ossNotebookID, fmt.Sprintf("uploads/17000002%04d-%08x.pdf", i, i)))
	}
	f := newOSSSourceFixture(sources...)
	ossAddNotebook(f, ossNotebookID, ossUserID)

	if err := f.notebookSvc.Delete(ossUserID, ossNotebookID); err != nil {
		t.Fatalf("NotebookService.Delete(205 条) 应成功，实际 err=%v", err)
	}
	events := f.rec.snapshot()

	// 断言每次调用的 limit <= 200 且 offset 递增（分页而非 10000 截断）。
	offsets := []int{}
	limits := []int{}
	for _, e := range events {
		if !strings.HasPrefix(e, "repo.ListByNotebook(") {
			continue
		}
		var user, notebook, offset, limit int
		var keyword string
		if _, err := fmt.Sscanf(e, "repo.ListByNotebook(user=%d,notebook=%d,keyword=%q,offset=%d,limit=%d)", &user, &notebook, &keyword, &offset, &limit); err != nil {
			t.Fatalf("解析 ListByNotebook 事件失败: %q err=%v", e, err)
		}
		if limit <= 0 || limit > 200 {
			t.Fatalf("分页 limit 应 <= 200，实际=%d；event=%q", limit, e)
		}
		offsets = append(offsets, offset)
		limits = append(limits, limit)
	}
	if len(offsets) < 2 {
		t.Fatalf("205 条 source 应至少分页 2 次，实际调用 %d 次；events=%v", len(offsets), events)
	}
	if offsets[0] != 0 {
		t.Fatalf("首次分页 offset 应为 0，实际=%d", offsets[0])
	}
	for i := 1; i < len(offsets); i++ {
		if offsets[i] <= offsets[i-1] {
			t.Fatalf("分页 offset 应严格递增，实际=%v", offsets)
		}
	}

	// 全部 205 条都执行 DeleteSource。
	deleteSources := 0
	for _, e := range events {
		if strings.HasPrefix(e, "DeleteSource(") {
			deleteSources++
		}
	}
	if deleteSources != total {
		t.Fatalf("应全部 %d 条都调用 DeleteSource，实际 %d 次", total, deleteSources)
	}
	if got := len(f.fs.deletedPaths()); got != total {
		t.Fatalf("应删除全部 %d 个对象，实际 %d 个", total, got)
	}
	if got := f.repo.activeIDs(); len(got) != 0 {
		t.Fatalf("应软删全部 source，剩余 %d 条", len(got))
	}
	ossRequireLastEvent(t, events, "notebook.Delete(11)")
}

func TestOss02_NotebookDeleteListFailureAbortsWithoutSideEffects(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000107-aaaaaaaa.pdf"
	listErr := stderrors.New("list notebook sources failed")

	t.Run("first_page_error", func(t *testing.T) {
		f := newOSSSourceFixture(ossSource(1, ossUserID, ossNotebookID, fp))
		ossAddNotebook(f, ossNotebookID, ossUserID)
		f.repo.listErr = listErr

		err := f.notebookSvc.Delete(ossUserID, ossNotebookID)
		if !stderrors.Is(err, listErr) {
			t.Fatalf("列表拉取失败应返回该错误，实际 err=%v", err)
		}
		events := f.rec.snapshot()
		for _, e := range events {
			if strings.HasPrefix(e, "repo.ListByNotebook(") {
				continue
			}
			t.Fatalf("拉取 source 列表失败后不得有任何删除副作用，出现事件=%q；events=%v", e, events)
		}
		if ids := f.repo.activeIDs(); len(ids) != 1 || ids[0] != 1 {
			t.Fatalf("source 不应被删除，剩余=%v", ids)
		}
		if len(f.nbRepo.deleted) != 0 {
			t.Fatalf("notebook 不应被删除，实际=%v", f.nbRepo.deleted)
		}
	})

	t.Run("second_page_error", func(t *testing.T) {
		sources := make([]*entity.Source, 0, 201)
		for i := 1; i <= 201; i++ {
			sources = append(sources, ossSource(uint(i), ossUserID, ossNotebookID, fmt.Sprintf("uploads/17000003%04d-%08x.pdf", i, i)))
		}
		f := newOSSSourceFixture(sources...)
		ossAddNotebook(f, ossNotebookID, ossUserID)
		f.repo.listErrByOffset[200] = listErr

		err := f.notebookSvc.Delete(ossUserID, ossNotebookID)
		if !stderrors.Is(err, listErr) {
			t.Fatalf("第二页拉取失败应返回该错误，实际 err=%v", err)
		}
		events := f.rec.snapshot()
		for _, e := range events {
			if strings.HasPrefix(e, "repo.ListByNotebook(") {
				continue
			}
			t.Fatalf("第二页失败后不得有任何删除副作用，出现事件=%q；events=%v", e, events)
		}
		if ids := f.repo.activeIDs(); len(ids) != 201 {
			t.Fatalf("source 不应被删除，剩余 %d 条", len(ids))
		}
		if len(f.fs.deletedPaths()) != 0 {
			t.Fatalf("不应删除任何对象，实际=%v", f.fs.deletedPaths())
		}
		if len(f.nbRepo.deleted) != 0 {
			t.Fatalf("notebook 不应被删除，实际=%v", f.nbRepo.deleted)
		}
	})
}

func TestOss02_NotebookDeleteContinuesOnDeleteSourceError(t *testing.T) {
	// # AC-OSS-02
	const fp1 = "uploads/1700000000108-aaaaaaaa.pdf"
	const fp2 = "uploads/1700000000109-bbbbbbbb.pdf"
	f := newOSSSourceFixture(
		ossSource(1, ossUserID, ossNotebookID, fp1),
		ossSource(2, ossUserID, ossNotebookID, fp2),
	)
	ossAddNotebook(f, ossNotebookID, ossUserID)
	f.ing.deleteErrBySource[1] = stderrors.New("vector delete failed")

	if err := f.notebookSvc.Delete(ossUserID, ossNotebookID); err != nil {
		t.Fatalf("单条向量删除失败不应阻塞笔记本删除，实际 err=%v", err)
	}
	events := f.rec.snapshot()
	if n := ossCountExact(events, "DeleteSource(user=1,source=1)"); n != 1 {
		t.Fatalf("source 1 应尝试 DeleteSource 1 次，实际 %d 次", n)
	}
	if n := ossCountExact(events, "DeleteSource(user=1,source=2)"); n != 1 {
		t.Fatalf("向量删除失败后仍应继续处理 source 2，实际 %d 次", n)
	}
	if got := f.fs.deletedPaths(); len(got) != 2 {
		t.Fatalf("对象清理应继续完成，实际=%v", got)
	}
	if n := ossCountExact(events, "notebook.Delete(11)"); n != 1 {
		t.Fatalf("最终应调用 notebookRepo.Delete 1 次，实际 %d 次", n)
	}
	ossRequireLastEvent(t, events, "notebook.Delete(11)")
}

func TestOss02_NotebookDeleteSourceDBErrorSkipsObjectsButDeletesNotebook(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000110-cccccccc.pdf"
	f := newOSSSourceFixture(ossSource(1, ossUserID, ossNotebookID, fp))
	ossAddNotebook(f, ossNotebookID, ossUserID)
	f.repo.deleteByNotebookErr = stderrors.New("delete sources by notebook failed")

	if err := f.notebookSvc.Delete(ossUserID, ossNotebookID); err != nil {
		t.Fatalf("source 软删失败后仍应完成 notebook 删除并返回其 error（此处 nil），实际 err=%v", err)
	}
	events := f.rec.snapshot()
	if got := f.fs.deletedPaths(); len(got) != 0 {
		t.Fatalf("source 软删失败后不应删除对象，实际=%v", got)
	}
	if n := ossCountExact(events, "repo.CountActiveByFilePath("+fp+")"); n != 0 {
		t.Fatalf("source 软删失败后不应查询引用计数，实际 %d 次", n)
	}
	if n := ossCountExact(events, "notebook.Delete(11)"); n != 1 {
		t.Fatalf("无论 source 软删是否报错都应调用 notebookRepo.Delete 1 次，实际 %d 次", n)
	}
	ossRequireLastEvent(t, events, "notebook.Delete(11)")
}

func TestOss02_NotebookDeleteOwnershipChecksZeroSideEffects(t *testing.T) {
	// # AC-OSS-02
	const fp = "uploads/1700000000111-dddddddd.pdf"
	f := newOSSSourceFixture(ossSource(1, ossOtherUser, ossNotebookID, fp))
	ossAddNotebook(f, ossNotebookID, ossOtherUser)

	err := f.notebookSvc.Delete(ossUserID, ossNotebookID)
	if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeForbidden {
		t.Fatalf("非本人删除笔记本应返回 403，实际 err=%v", err)
	}
	if events := f.rec.snapshot(); len(events) != 0 {
		t.Fatalf("403 不应有任何副作用，实际 events=%v", events)
	}

	err = f.notebookSvc.Delete(ossUserID, 404)
	if code, ok := ossBizCode(err); !ok || code != bizerrors.CodeNotFound {
		t.Fatalf("删除不存在的笔记本应返回 404，实际 err=%v", err)
	}
	if events := f.rec.snapshot(); len(events) != 0 {
		t.Fatalf("404 不应有任何副作用，实际 events=%v", events)
	}
	if ids := f.repo.activeIDs(); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("失败路径不应删除任何 source，剩余=%v", ids)
	}
}
