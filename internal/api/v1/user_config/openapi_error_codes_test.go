package user_config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAC_ERR_07_OpenAPIDocumentsNewErrorCodesAndSSEErrorCode(t *testing.T) {
	// AC-ERR-07
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	path := filepath.Join(root, "docs", "openapi.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatal("openapi.yaml has no paths object")
	}
	requiredCodes := []string{"40040", "40041", "40042", "40043", "40044"}
	representativePaths := []string{
		"/api/v1/notebooks/{nbId}/sources",
		"/api/v1/notebooks/{nbId}/import/file",
		"/api/v1/chat/conversations/{convId}/messages",
		"/api/v1/notebooks/{nbId}/search/stream",
		"/api/v1/user/config/{type}/test",
	}
	var missing []string
	for _, pathName := range representativePaths {
		pathItem, ok := paths[pathName].(map[string]any)
		if !ok {
			missing = append(missing, pathName+" (missing path)")
			continue
		}
		codeSet := make(map[string]bool)
		for method, operationValue := range pathItem {
			if method != "get" && method != "post" && method != "put" && method != "patch" && method != "delete" {
				continue
			}
			operation, ok := operationValue.(map[string]any)
			if !ok {
				continue
			}
			codes, _ := operation["x-envelope-codes"].([]any)
			for _, code := range codes {
				codeSet[fmt.Sprint(code)] = true
			}
		}
		for _, required := range requiredCodes {
			if !codeSet[required] {
				missing = append(missing, fmt.Sprintf("%s missing %s", pathName, required))
			}
		}
	}
	if !strings.Contains(string(data), "error_code") {
		missing = append(missing, "SSE error event documentation missing error_code")
	}
	if len(missing) > 0 {
		t.Fatalf("OpenAPI contract gaps: %s", strings.Join(missing, "; "))
	}
}
