package service_test

import (
	"encoding/json"
	"strings"
	"testing"

	"YoudaoNoteLm/internal/model/dto/response"
	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
	"YoudaoNoteLm/internal/service"
)

type acErrSourceListRepo struct {
	repository.SourceRepository
	sources []*entity.Source
}

func (r *acErrSourceListRepo) ListByNotebook(_ uint, _ uint, _ string, _ int, _ int) ([]*entity.Source, int64, error) {
	return r.sources, int64(len(r.sources)), nil
}

func acErrListSourceResponse(t *testing.T, src *entity.Source) *response.SourceResponse {
	t.Helper()
	repo := &acErrSourceListRepo{sources: []*entity.Source{src}}
	svc := service.NewSourceService(repo, nil, nil, nil)
	list, total, err := svc.List(42, 7, "keyword", 1, 10)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(list) != 1 {
		t.Fatalf("List returned total=%d len=%d, want 1/1", total, len(list))
	}
	return list[0]
}

func TestAC_ERR_04_SourceResponseSanitizesHistoricalDirtyMessage(t *testing.T) {
	// AC-ERR-04
	dto := acErrListSourceResponse(t, &entity.Source{
		BaseEntity:   entity.BaseEntity{ID: 1},
		UserID:       42,
		NotebookID:   7,
		Name:         "历史资料",
		Type:         "note",
		Status:       "failed",
		ErrorMessage: "RAG入库失败: Access denied, account is in good standing. https://help.aliyun.com/zh/model-studio/error-code#overdue-payment",
	})
	if !strings.Contains(dto.ErrorMessage, "欠费") && !strings.Contains(dto.ErrorMessage, "额度") {
		t.Fatalf("ErrorMessage = %q, want quota guidance", dto.ErrorMessage)
	}
	for _, forbidden := range []string{"http", "overdue-payment", "Access denied", "account is in good standing", "RAG入库失败:"} {
		if strings.Contains(dto.ErrorMessage, forbidden) {
			t.Fatalf("ErrorMessage %q contains forbidden token %q", dto.ErrorMessage, forbidden)
		}
	}
	encoded, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal SourceResponse: %v", err)
	}
	if strings.Contains(string(encoded), "overdue-payment") || strings.Contains(string(encoded), "https://") {
		t.Fatalf("serialized SourceResponse leaks dirty message: %s", encoded)
	}
}

func TestAC_ERR_04_SourceResponseClearsMessageForReadyAndProcessing(t *testing.T) {
	// AC-ERR-04
	for _, status := range []string{"ready", "processing"} {
		t.Run(status, func(t *testing.T) {
			dto := acErrListSourceResponse(t, &entity.Source{
				BaseEntity:   entity.BaseEntity{ID: 2},
				UserID:       42,
				NotebookID:   7,
				Name:         "恢复中的资料",
				Type:         "note",
				Status:       status,
				ErrorMessage: "旧错误 https://example.internal/private",
			})
			if dto.ErrorMessage != "" {
				t.Fatalf("status %q ErrorMessage = %q, want empty", status, dto.ErrorMessage)
			}
		})
	}
}

func TestAC_ERR_04_SourceResponsePreservesSafeChineseAndEmptyMessages(t *testing.T) {
	// AC-ERR-04
	cases := []struct {
		name string
		msg  string
	}{
		{name: "empty", msg: ""},
		{name: "dimension", msg: "向量维度不匹配: 配置 1024 维, 模型返回 1536 维"},
		{name: "notebook missing", msg: "笔记本不存在"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dto := acErrListSourceResponse(t, &entity.Source{
				BaseEntity:   entity.BaseEntity{ID: 3},
				UserID:       42,
				NotebookID:   7,
				Name:         "安全文案资料",
				Type:         "note",
				Status:       "failed",
				ErrorMessage: tc.msg,
			})
			if dto.ErrorMessage != tc.msg {
				t.Fatalf("ErrorMessage = %q, want unchanged %q", dto.ErrorMessage, tc.msg)
			}
		})
	}
}
