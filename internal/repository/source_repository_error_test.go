package repository

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

type acErrCapturedUpdate struct {
	sql  string
	vars []any
}

func acErrDryRunSourceRepository(t *testing.T) (*sourceRepository, *acErrCapturedUpdate) {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{
		DSN:                       "user:pass@tcp(127.0.0.1:3306)/test?parseTime=true",
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		DryRun:                 true,
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("open DryRun mysql: %v", err)
	}
	captured := &acErrCapturedUpdate{}
	if err := db.Callback().Update().After("gorm:update").Register("ac_err_capture_update", func(tx *gorm.DB) {
		captured.sql = tx.Statement.SQL.String()
		captured.vars = append([]any(nil), tx.Statement.Vars...)
	}); err != nil {
		t.Fatalf("register update callback: %v", err)
	}
	return &sourceRepository{db: db}, captured
}

func acErrAssertClearsErrorMessage(t *testing.T, status string) {
	t.Helper()
	repo, captured := acErrDryRunSourceRepository(t)
	if err := repo.UpdateStatus(1, "failed", "旧错误"); err != nil {
		t.Fatalf("seed failed status: %v", err)
	}
	if !strings.Contains(captured.sql, "error_message") {
		t.Fatalf("seed SQL does not write error_message: %s", captured.sql)
	}
	captured.sql = ""
	captured.vars = nil
	if err := repo.UpdateStatus(1, status, ""); err != nil {
		t.Fatalf("UpdateStatus(%q, empty): %v", status, err)
	}
	if !strings.Contains(strings.ToLower(captured.sql), "error_message") {
		t.Fatalf("SQL for %q must explicitly set error_message: %s", status, captured.sql)
	}
	if !strings.Contains(strings.ToLower(captured.sql), "status") {
		t.Fatalf("SQL missing status: %s", captured.sql)
	}
	foundEmpty := false
	foundStatus := false
	for _, value := range captured.vars {
		if text, ok := value.(string); ok {
			if text == "" {
				foundEmpty = true
			}
			if text == status {
				foundStatus = true
			}
		}
	}
	if !foundEmpty {
		t.Fatalf("vars for %q do not contain explicit empty error_message: %#v", status, captured.vars)
	}
	if !foundStatus {
		t.Fatalf("vars for %q do not contain status: %#v", status, captured.vars)
	}
}

func TestAC_ERR_04_UpdateStatusReadyClearsOldErrorMessage(t *testing.T) {
	// AC-ERR-04
	acErrAssertClearsErrorMessage(t, "ready")
}

func TestAC_ERR_04_UpdateStatusProcessingClearsOldErrorMessage(t *testing.T) {
	// AC-ERR-04
	acErrAssertClearsErrorMessage(t, "processing")
}

func TestAC_ERR_04_UpdateStatusTruncatesLongUTF8MessageSafely(t *testing.T) {
	// AC-ERR-04
	repo, captured := acErrDryRunSourceRepository(t)
	longMessage := strings.Repeat("汉", 600)
	if err := repo.UpdateStatus(7, "failed", longMessage); err != nil {
		t.Fatalf("UpdateStatus long message: %v", err)
	}
	if !strings.Contains(strings.ToLower(captured.sql), "error_message") {
		t.Fatalf("SQL missing error_message: %s", captured.sql)
	}
	var persisted string
	for _, value := range captured.vars {
		if text, ok := value.(string); ok && len(text) > len(persisted) {
			persisted = text
		}
	}
	if persisted == "" {
		t.Fatalf("no persisted error message in vars: %#v", captured.vars)
	}
	if !utf8.ValidString(persisted) {
		t.Fatalf("persisted error message is not valid UTF-8 (len=%d)", len(persisted))
	}
	if len(persisted) > 1006 {
		t.Fatalf("persisted error message len = %d, want <= 1006", len(persisted))
	}
	if len(persisted) >= len(longMessage) {
		t.Fatalf("persisted error message was not truncated: got %d bytes, input %d", len(persisted), len(longMessage))
	}
}
