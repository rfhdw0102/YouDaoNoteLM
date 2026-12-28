package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"

	bizerrors "YoudaoNoteLm/pkg/errors"
)

type acErrStreamPayload struct {
	Type      string `json:"type"`
	Content   string `json:"content"`
	ErrorCode int    `json:"error_code"`
}

func acErrProcessOneAgentError(t *testing.T, agentErr error) acErrStreamPayload {
	t.Helper()
	iter, generator := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	generator.Send(&adk.AgentEvent{Err: agentErr})
	generator.Close()
	eventCh := make(chan StreamEvent, 4)
	NewStreamProcessor().ProcessEvents(context.Background(), eventCh, iter)
	select {
	case event := <-eventCh:
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("marshal StreamEvent: %v", err)
		}
		var payload acErrStreamPayload
		if err := json.Unmarshal(encoded, &payload); err != nil {
			t.Fatalf("decode StreamEvent JSON: %v; json=%s", err, encoded)
		}
		return payload
	default:
		t.Fatal("expected an error StreamEvent")
		return acErrStreamPayload{}
	}
}

func acErrOverdueAgentError() error {
	return errors.New("Agent 执行失败: Access denied, account is in good standing. https://help.aliyun.com/error#overdue-payment")
}

func TestAC_ERR_05_ChatStreamClassifiesQuotaErrorWithNonZeroCode(t *testing.T) {
	// AC-ERR-05
	payload := acErrProcessOneAgentError(t, acErrOverdueAgentError())
	if payload.Type != EventError {
		t.Fatalf("type = %q, want %q", payload.Type, EventError)
	}
	if payload.ErrorCode != 40041 {
		t.Fatalf("error_code = %d, want 40041; content=%q", payload.ErrorCode, payload.Content)
	}
	if !strings.Contains(payload.Content, "欠费") && !strings.Contains(payload.Content, "额度") {
		t.Fatalf("content = %q, want quota guidance", payload.Content)
	}
	for _, forbidden := range []string{"Agent 执行失败:", "Access denied", "https://", "overdue-payment", "account is in good standing"} {
		if strings.Contains(payload.Content, forbidden) {
			t.Fatalf("content %q contains forbidden token %q", payload.Content, forbidden)
		}
	}
}

func TestAC_ERR_05_ChatStreamClassifiesAuthAndUnknownErrors(t *testing.T) {
	// AC-ERR-05
	cases := []struct {
		name string
		err  error
		code int
	}{
		{name: "auth", err: fmt.Errorf("wrapped: %w", errors.New("invalid api key")), code: 40040},
		{name: "unknown", err: errors.New("unexpected internal failure"), code: 50001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := acErrProcessOneAgentError(t, tc.err)
			if payload.ErrorCode != tc.code {
				t.Fatalf("error_code = %d, want %d; content=%q", payload.ErrorCode, tc.code, payload.Content)
			}
			if strings.TrimSpace(payload.Content) == "" {
				t.Fatal("content is empty")
			}
			for _, forbidden := range []string{"invalid api key", "unexpected internal failure", "Agent 执行失败:"} {
				if strings.Contains(payload.Content, forbidden) {
					t.Fatalf("content %q contains forbidden token %q", payload.Content, forbidden)
				}
			}
		})
	}
}

func TestAC_ERR_05_ChatStreamPreservesBizErrorCodeAndSafeMessage(t *testing.T) {
	// AC-ERR-05
	payload := acErrProcessOneAgentError(t, fmt.Errorf("tool: %w", bizerrors.New(bizerrors.CodeForbidden, "无权访问该笔记本")))
	if payload.ErrorCode != bizerrors.CodeForbidden {
		t.Fatalf("error_code = %d, want %d", payload.ErrorCode, bizerrors.CodeForbidden)
	}
	if payload.Content != "无权访问该笔记本" {
		t.Fatalf("content = %q, want preserved BizError message", payload.Content)
	}
}
