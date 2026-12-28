package generation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type acErrTaskStore struct {
	*generationTaskMemoryStore
}

func newACErrTaskStore() *acErrTaskStore {
	return &acErrTaskStore{generationTaskMemoryStore: newGenerationTaskMemoryStore()}
}

func (s *acErrTaskStore) Delete(_ context.Context, taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tasks, taskID)
	return nil
}

func acErrGenerationRequest() *GenerationRequest {
	return &GenerationRequest{
		UserID:     42,
		NotebookID: 7,
		Markdown:   "# 测试资料\n\n用于生成任务错误文案测试的中文正文。",
		Type:       GenerationTypeNote,
	}
}

func acErrWaitTaskStatus(t *testing.T, svc GenerationTaskService, taskID string, want GenerationTaskStatus) *GenerationTask {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, err := svc.GetTask(context.Background(), 42, taskID)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		if task.Status == want {
			return task
		}
		time.Sleep(10 * time.Millisecond)
	}
	task, _ := svc.GetTask(context.Background(), 42, taskID)
	t.Fatalf("task status = %#v, want %q", task, want)
	return nil
}

func acErrGenerationOverdueError() error {
	return errors.New("生成失败: Access denied, account is in good standing. https://help.aliyun.com/zh/model-studio/error-code#overdue-payment")
}

func acErrAssertTaskErrorSafe(t *testing.T, taskError string) {
	t.Helper()
	for _, forbidden := range []string{"https://", "Access denied", "overdue-payment", "account is in good standing", "status code:", "10.0.0.1", "dial tcp", "connection refused"} {
		if strings.Contains(taskError, forbidden) {
			t.Fatalf("task.Error %q contains forbidden token %q", taskError, forbidden)
		}
	}
}

func TestAC_ERR_04_GenerationTaskFailureStoresClassifiedMessage(t *testing.T) {
	// AC-ERR-04
	store := newACErrTaskStore()
	svc := NewGenerationTaskService(&fakeGenerationService{err: acErrGenerationOverdueError()}, store)
	task, err := svc.Submit(context.Background(), acErrGenerationRequest())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	failed := acErrWaitTaskStatus(t, svc, task.TaskID, GenerationTaskStatusFailed)
	if !strings.Contains(failed.Error, "欠费") && !strings.Contains(failed.Error, "额度") {
		t.Fatalf("task.Error = %q, want quota guidance", failed.Error)
	}
	acErrAssertTaskErrorSafe(t, failed.Error)
}

func TestAC_ERR_04_GenerationTaskUnknownFailureStoresSafeFallback(t *testing.T) {
	// AC-ERR-04
	store := newACErrTaskStore()
	rawErr := fmt.Errorf("生成失败: %w", errors.New("dial tcp 10.0.0.1:6379: connection refused"))
	svc := NewGenerationTaskService(&fakeGenerationService{err: rawErr}, store)
	task, err := svc.Submit(context.Background(), acErrGenerationRequest())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	failed := acErrWaitTaskStatus(t, svc, task.TaskID, GenerationTaskStatusFailed)
	if failed.Error != "服务暂时不可用，请稍后重试" {
		t.Fatalf("task.Error = %q, want fixed unknown fallback", failed.Error)
	}
	acErrAssertTaskErrorSafe(t, failed.Error)
}

func TestAC_ERR_04_GenerationTaskCancellationKeepsChineseSemantics(t *testing.T) {
	// AC-ERR-04
	base := &cancellableGenerationService{started: make(chan struct{}), cancelled: make(chan struct{})}
	svc := NewGenerationTaskService(base, newACErrTaskStore())
	task, err := svc.Submit(context.Background(), acErrGenerationRequest())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-base.started:
	case <-time.After(3 * time.Second):
		t.Fatal("generation did not start")
	}
	if err := svc.CancelTask(context.Background(), 42, task.TaskID); err != nil {
		t.Fatalf("CancelTask: %v", err)
	}
	cancelled := acErrWaitTaskStatus(t, svc, task.TaskID, GenerationTaskStatusCancelled)
	if cancelled.Error != "任务已取消" {
		t.Fatalf("task.Error = %q, want 任务已取消", cancelled.Error)
	}
}

type acErrFailingDequeueQueue struct {
	items chan queuedGenerationTask
	once  sync.Once
}

func (q *acErrFailingDequeueQueue) Enqueue(_ context.Context, item queuedGenerationTask) error {
	q.items <- item
	return nil
}

func (q *acErrFailingDequeueQueue) Dequeue(ctx context.Context) (queuedGenerationTask, error) {
	select {
	case item := <-q.items:
		var dequeueErr error
		q.once.Do(func() {
			dequeueErr = acErrGenerationOverdueError()
		})
		return item, dequeueErr
	case <-ctx.Done():
		return queuedGenerationTask{}, ctx.Err()
	}
}

func TestAC_ERR_04_DequeueFailureStoresClassifiedMessage(t *testing.T) {
	// AC-ERR-04
	queue := &acErrFailingDequeueQueue{items: make(chan queuedGenerationTask, 1)}
	svc := NewGenerationTaskServiceWithQueue(&fakeGenerationService{}, newACErrTaskStore(), queue)
	task, err := svc.Submit(context.Background(), acErrGenerationRequest())
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	failed := acErrWaitTaskStatus(t, svc, task.TaskID, GenerationTaskStatusFailed)
	if !strings.Contains(failed.Error, "欠费") && !strings.Contains(failed.Error, "额度") {
		t.Fatalf("task.Error = %q, want quota guidance", failed.Error)
	}
	acErrAssertTaskErrorSafe(t, failed.Error)
}
