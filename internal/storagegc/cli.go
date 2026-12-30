package storagegc

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"
)

// BackendFactory 按配置文件路径构建真实后端（cmd 用真实 MinIO/MySQL 实现；测试注入 fake）
type BackendFactory func(configPath string) (store ObjectStore, refs ActiveRefs, err error)

// RunCLI 解析参数（-config、-execute、-grace，默认 24h）并执行对账，返回进程退出码。
// 退出码：0 = dry-run 成功或无失败；1 = 参数/配置/后端构建/前置读取失败，或 execute 存在任一删除失败。
func RunCLI(ctx context.Context, args []string, stdout, stderr io.Writer, open BackendFactory) int {
	fs := flag.NewFlagSet("storage-gc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "配置文件路径（留空沿用服务端 config.Load 约定：./configs/config.yaml）")
	execute := fs.Bool("execute", false, "执行删除（默认 false：dry-run 只读列出候选）")
	grace := fs.Duration("grace", 24*time.Hour, "宽限期：LastModified 晚于 now-grace 的对象即使无引用也保留")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *grace < 0 {
		fmt.Fprintf(stderr, "错误: -grace 不能为负数: %s\n", *grace)
		return 1
	}
	if open == nil {
		fmt.Fprintln(stderr, "错误: 未提供后端构建函数")
		return 1
	}

	store, refs, err := open(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "错误: 初始化后端失败: %v\n", err)
		return 1
	}

	sum, err := Run(ctx, store, refs, Options{Execute: *execute, Grace: *grace})
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	if sum.Output != "" {
		fmt.Fprint(stdout, sum.Output)
	}
	if len(sum.Failed) > 0 {
		fmt.Fprintf(stderr, "错误: %d 个对象删除失败\n", len(sum.Failed))
		return 1
	}
	return 0
}
