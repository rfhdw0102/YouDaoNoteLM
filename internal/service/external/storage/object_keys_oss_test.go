package storage

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// AC-OSS-01 对象键规则：长期 uploads 对象与临时 ASR tmp/asr 对象（不依赖真实 MinIO）

var (
	oss01UploadKeyPattern  = regexp.MustCompile(`^uploads/\d{13}-[0-9a-f]{8,}\.[A-Za-z0-9]+$`)
	oss01TempASRKeyPattern = regexp.MustCompile(`^tmp/asr/[0-9a-f]{32}_16k\.wav$`)
)

func TestOss01_GenerateUploadObjectKeyFormat(t *testing.T) {
	// # AC-OSS-01
	now := time.UnixMilli(1700000000000)
	prefix := fmt.Sprintf("uploads/%d-", now.UnixMilli())

	key := GenerateUploadObjectKey(now, "report.pdf")
	if !oss01UploadKeyPattern.MatchString(key) {
		t.Fatalf("上传对象键应匹配 ^uploads/\\d{13}-[0-9a-f]{8,}\\.[A-Za-z0-9]+$，实际=%q", key)
	}
	if !strings.HasPrefix(key, prefix) {
		t.Fatalf("上传对象键应以 %q 开头，实际=%q", prefix, key)
	}
	if !strings.HasSuffix(key, ".pdf") {
		t.Fatalf("上传对象键应保留扩展名 .pdf，实际=%q", key)
	}

	upper := GenerateUploadObjectKey(now, "A.PDF")
	if !regexp.MustCompile(`^uploads/1700000000000-[0-9a-f]{8,}\.PDF$`).MatchString(upper) {
		t.Fatalf("上传对象键应保留扩展名大小写 .PDF，实际=%q", upper)
	}

	spaced := GenerateUploadObjectKey(now, "Trip Report.PDF")
	if !strings.HasSuffix(spaced, ".PDF") {
		t.Fatalf("含空格的原文件名应保留扩展名 .PDF，实际=%q", spaced)
	}

	noExt := GenerateUploadObjectKey(now, "README")
	if !regexp.MustCompile(`^uploads/1700000000000-[0-9a-f]{8,}$`).MatchString(noExt) {
		t.Fatalf("无扩展名上传对象键应为 uploads/<13位>-<hex>（不带点），实际=%q", noExt)
	}
	if strings.Contains(noExt, ".") {
		t.Fatalf("无扩展名上传对象键不应包含点，实际=%q", noExt)
	}
}

func TestOss01_GenerateUploadObjectKeyUniqueWithinFrozenMillisecond(t *testing.T) {
	// # AC-OSS-01
	now := time.UnixMilli(1700000000000)
	seen := make(map[string]bool, 64)
	for i := 0; i < 64; i++ {
		key := GenerateUploadObjectKey(now, "report.pdf")
		if !oss01UploadKeyPattern.MatchString(key) {
			t.Fatalf("第 %d 次上传对象键格式错误: %q", i, key)
		}
		if seen[key] {
			t.Fatalf("冻结时钟同一毫秒下生成重复对象键: %q（第 %d 次）", key, i)
		}
		seen[key] = true
	}
}

func TestOss01_GenerateTempASRObjectKeyFormatAndUnique(t *testing.T) {
	// # AC-OSS-01
	first := GenerateTempASRObjectKey()
	if !oss01TempASRKeyPattern.MatchString(first) {
		t.Fatalf("临时 ASR 对象键应匹配 ^tmp/asr/[0-9a-f]{32}_16k\\.wav$，实际=%q", first)
	}
	seen := map[string]bool{first: true}
	for i := 0; i < 32; i++ {
		key := GenerateTempASRObjectKey()
		if !oss01TempASRKeyPattern.MatchString(key) {
			t.Fatalf("第 %d 次临时 ASR 对象键格式错误: %q", i, key)
		}
		if seen[key] {
			t.Fatalf("临时 ASR 对象键重复: %q", key)
		}
		seen[key] = true
	}
}
