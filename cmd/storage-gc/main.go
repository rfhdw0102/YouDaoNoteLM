// storage-gc 是一次性离线对账清理 CLI（AC-OSS-04）：
// 对比 uploads/ 下对象与 MySQL 中未软删除 source 的 file_path，默认 dry-run 只读，
// 显式 -execute 才删除无引用且超过宽限期的历史遗留对象。
package main

import (
	"context"
	"os"

	"YoudaoNoteLm/internal/storagegc"
)

func main() {
	os.Exit(storagegc.RunCLI(context.Background(), os.Args[1:], os.Stdout, os.Stderr, storagegc.NewRealBackend))
}
