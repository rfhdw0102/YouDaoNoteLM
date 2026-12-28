package service_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func acErrReadServiceSource(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

func TestAC_ERR_04_ImporterDoesNotPersistRawUpstreamErrors(t *testing.T) {
	// AC-ERR-04
	source := acErrReadServiceSource(t, "importer_service.go")
	for _, forbidden := range []string{
		`fmt.Sprintf("保存失败: %v", err)`,
		`fmt.Sprintf("RAG 入库失败: %v", err)`,
		`fmt.Sprintf("音频转写失败: %v", err)`,
	} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("importer_service.go still persists raw error via %s", forbidden)
		}
	}
}

func TestAC_ERR_04_YoudaoDoesNotPersistRawUpstreamErrors(t *testing.T) {
	// AC-ERR-04
	source := acErrReadServiceSource(t, "youdao_service.go")
	for _, forbidden := range []string{
		`fmt.Sprintf("保存失败: %v", err)`,
		`fmt.Sprintf("RAG 入库失败: %v", err)`,
	} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("youdao_service.go still persists raw error via %s", forbidden)
		}
	}
}

func TestAC_ERR_04_SearchDegradeReasonIsNotRawError(t *testing.T) {
	// AC-ERR-04
	source := acErrReadServiceSource(t, "search_service.go")
	rawReason := regexp.MustCompile(`"reason"\s*:\s*err\.Error\(\)`)
	if rawReason.MatchString(source) {
		t.Fatal("search_service.go still exposes err.Error() as degrade reason")
	}
}
