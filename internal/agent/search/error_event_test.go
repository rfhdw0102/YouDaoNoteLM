package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/service"
	"YoudaoNoteLm/pkg/config"
	bizerrors "YoudaoNoteLm/pkg/errors"
)

type acErrSearchConfigService struct {
	service.ConfigService
	err error
}

func (f *acErrSearchConfigService) GetUserLLMConfig(uint) (*entity.UserLLMConfig, error) {
	return nil, f.err
}

func acErrFirstSearchEvent(t *testing.T, configErr error) *service.SearchAgentEvent {
	t.Helper()
	config.SetForTest(&config.Config{})
	agent := NewSearchAgent(&acErrSearchConfigService{err: configErr}, nil)
	eventCh := agent.ExecuteStream(context.Background(), 42, 7, "test query")
	select {
	case event, ok := <-eventCh:
		if !ok {
			t.Fatal("event channel closed before an error event")
		}
		return event
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for search error event")
		return nil
	}
}

func TestAC_ERR_05_SearchStreamClassifiesCreationFailure(t *testing.T) {
	// AC-ERR-05
	cases := []struct {
		name string
		err  error
		code int
	}{
		{name: "quota", err: errors.New("Access denied, account is in good standing. https://help.aliyun.com/error#overdue-payment"), code: 40041},
		{name: "auth", err: errors.New("invalid api key"), code: 40040},
		{name: "unknown", err: errors.New("unexpected internal failure"), code: 50001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := acErrFirstSearchEvent(t, fmt.Errorf("create model: %w", tc.err))
			if event.Type != "error" {
				t.Fatalf("type = %q, want error", event.Type)
			}
			if event.ErrorCode != tc.code {
				t.Fatalf("error_code = %d, want %d; error=%q", event.ErrorCode, tc.code, event.Error)
			}
			if strings.TrimSpace(event.Error) == "" {
				t.Fatal("error is empty")
			}
			for _, forbidden := range []string{"Access denied", "https://", "overdue-payment", "invalid api key", "unexpected internal failure", "create model:"} {
				if strings.Contains(event.Error, forbidden) {
					t.Fatalf("error %q contains forbidden token %q", event.Error, forbidden)
				}
			}
		})
	}
}

func TestAC_ERR_05_SearchStreamPreservesBizErrorCodeAndMessage(t *testing.T) {
	// AC-ERR-05
	event := acErrFirstSearchEvent(t, bizerrors.New(bizerrors.CodeLLMNotConfigured, "请先在设置中配置 LLM 服务"))
	if event.Type != "error" {
		t.Fatalf("type = %q, want error", event.Type)
	}
	if event.ErrorCode != bizerrors.CodeLLMNotConfigured {
		t.Fatalf("error_code = %d, want %d", event.ErrorCode, bizerrors.CodeLLMNotConfigured)
	}
	if event.Error != "请先在设置中配置 LLM 服务" {
		t.Fatalf("error = %q, want preserved BizError message", event.Error)
	}
}
