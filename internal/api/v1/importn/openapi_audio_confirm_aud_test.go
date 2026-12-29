package importn

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// AC-AUD-01 静态契约：OpenAPI 与前端类型同步 confirming 状态与 409 错误码。

func audRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func audCodeSet(value any) map[string]bool {
	set := make(map[string]bool)
	items, _ := value.([]any)
	for _, item := range items {
		set[fmt.Sprint(item)] = true
	}
	return set
}

func TestAud01_OpenAPIAudioConfirmDocuments409AndConfirming(t *testing.T) {
	// # AC-AUD-01
	data, err := os.ReadFile(filepath.Join(audRepoRoot(t), "docs", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("openapi.yaml 必须是合法 YAML: %v", err)
	}

	paths, ok := doc["paths"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml 缺少 paths")
	}
	pathItem, ok := paths["/api/v1/import/audio/confirm"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml 缺少 /api/v1/import/audio/confirm")
	}
	post, ok := pathItem["post"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml 缺少 /api/v1/import/audio/confirm 的 post")
	}

	if codes := audCodeSet(post["x-envelope-codes"]); !codes["409"] {
		t.Fatalf("confirm post operation 级 x-envelope-codes 应含 409，实际=%v", post["x-envelope-codes"])
	}
	responses, ok := post["responses"].(map[string]any)
	if !ok {
		t.Fatal("confirm post 缺少 responses")
	}
	resp200, ok := responses["200"].(map[string]any)
	if !ok {
		t.Fatal("confirm post 缺少 responses['200']")
	}
	if codes := audCodeSet(resp200["x-envelope-codes"]); !codes["409"] {
		t.Fatalf("confirm post responses['200'].x-envelope-codes 应含 409，实际=%v", resp200["x-envelope-codes"])
	}

	components, ok := doc["components"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml 缺少 components")
	}
	schemas, ok := components["schemas"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml 缺少 components.schemas")
	}
	audioPreview, ok := schemas["AudioPreview"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml 缺少 components.schemas.AudioPreview")
	}
	properties, ok := audioPreview["properties"].(map[string]any)
	if !ok {
		t.Fatal("AudioPreview 缺少 properties")
	}
	statusProp, ok := properties["status"].(map[string]any)
	if !ok {
		t.Fatal("AudioPreview 缺少 properties.status")
	}
	enumSet := audCodeSet(statusProp["enum"])
	for _, want := range []string{"pending", "processing", "ready", "confirming", "confirmed", "failed"} {
		if !enumSet[want] {
			t.Fatalf("AudioPreview.properties.status.enum 应含 %q，实际=%v", want, statusProp["enum"])
		}
	}
}

func TestAud01_FrontendAudioPreviewStatusTypeIncludesConfirming(t *testing.T) {
	// # AC-AUD-01
	data, err := os.ReadFile(filepath.Join(audRepoRoot(t), "frontend", "src", "api", "import.ts"))
	if err != nil {
		t.Fatalf("read frontend/src/api/import.ts: %v", err)
	}
	src := string(data)
	start := strings.Index(src, "interface AudioPreviewStatusData")
	if start < 0 {
		t.Fatal("import.ts 缺少 interface AudioPreviewStatusData")
	}
	rest := src[start:]
	end := strings.Index(rest, "}")
	if end < 0 {
		t.Fatal("AudioPreviewStatusData 接口定义未闭合")
	}
	block := rest[:end+1]
	var statusLine string
	for line := range strings.SplitSeq(block, "\n") {
		if strings.Contains(line, "status") && strings.Contains(line, ":") {
			statusLine = line
			break
		}
	}
	if statusLine == "" {
		t.Fatalf("AudioPreviewStatusData 缺少 status 字段；block=%s", block)
	}
	for _, want := range []string{"'pending'", "'processing'", "'ready'", "'confirming'", "'failed'", "'confirmed'"} {
		if !strings.Contains(statusLine, want) {
			t.Fatalf("AudioPreviewStatusData.status 联合类型应含 %s，实际行=%q", want, strings.TrimSpace(statusLine))
		}
	}
}
