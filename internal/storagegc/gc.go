// Package storagegc 实现历史遗留对象对账清理工具（AC-OSS-04）：
// 对比对象存储 uploads/ 下全部对象与 MySQL 中未软删除 source 的 file_path，
// 默认 dry-run 只输出候选清单，显式 -execute 时才删除。
package storagegc

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// UploadsPrefix uploads 对象前缀（仅处理该前缀，其它前缀一律忽略）
const UploadsPrefix = "uploads/"

// Object 对象存储中的一个对象
type Object struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// ObjectStore 对象列举与删除（真实实现用 minio-go；测试用 fake）
type ObjectStore interface {
	// ListObjects 列出指定前缀（"uploads/"）下全部对象（递归）；实现自行负责分页/游标
	ListObjects(ctx context.Context, prefix string) ([]Object, error)
	// DeleteObject 删除单个对象
	DeleteObject(ctx context.Context, key string) error
}

// ActiveRefs 活跃引用只读来源
type ActiveRefs interface {
	// ActiveFilePaths 返回全部未软删除 source 的 file_path 集合（只读；可含空串，无害）
	ActiveFilePaths(ctx context.Context) (map[string]struct{}, error)
}

// Options 运行参数
type Options struct {
	Execute bool          // false=dry-run（只打印不删除）
	Grace   time.Duration // 宽限期；<0 为参数错误
	Now     time.Time     // 当前时间；零值使用 time.Now()
}

// FailedDelete 删除失败项
type FailedDelete struct {
	Key string
	Err error
}

// Summary 运行汇总
type Summary struct {
	Candidates     []Object       // 全部候选对象（key 不在活跃集合且 LastModified 早于 now-grace）
	CandidateBytes int64          // 候选总字节
	Deleted        []string       // execute 模式成功删除的 key
	Failed         []FailedDelete // execute 模式删除失败的项
	Output         string         // 逐条与汇总的打印文本（供 CLI 原样写入 stdout）
}

// Run 执行一次对账。返回非 nil error 仅表示前置读取失败（ActiveFilePaths 或 ListObjects 出错）；
// 单条 DeleteObject 失败不返回 error，记入 Summary.Failed。
func Run(ctx context.Context, store ObjectStore, refs ActiveRefs, opts Options) (Summary, error) {
	if opts.Grace < 0 {
		return Summary{}, fmt.Errorf("宽限期不能为负数: %s", opts.Grace)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-opts.Grace)

	// 前置读取：先活跃引用，再对象列表；任一失败直接返回，不做任何删除。
	active, err := refs.ActiveFilePaths(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("读取活跃 source file_path 失败: %w", err)
	}
	objects, err := store.ListObjects(ctx, UploadsPrefix)
	if err != nil {
		return Summary{}, fmt.Errorf("列举对象存储 %s 前缀失败: %w", UploadsPrefix, err)
	}

	var sum Summary
	var b strings.Builder

	// 筛选候选：仅 uploads/ 前缀、不在活跃集合、LastModified 严格早于 cutoff。
	for _, obj := range objects {
		if !strings.HasPrefix(obj.Key, UploadsPrefix) {
			continue
		}
		if _, ok := active[obj.Key]; ok {
			continue
		}
		if !obj.LastModified.Before(cutoff) {
			continue
		}
		sum.Candidates = append(sum.Candidates, obj)
		sum.CandidateBytes += obj.Size
		fmt.Fprintf(&b, "CANDIDATE key=%s size=%d last_modified=%s\n",
			obj.Key, obj.Size, obj.LastModified.Format(time.RFC3339))
	}

	if !opts.Execute {
		fmt.Fprintf(&b, "DRY-RUN candidates=%d bytes=%d (no objects deleted; rerun with -execute to delete)\n",
			len(sum.Candidates), sum.CandidateBytes)
		sum.Output = b.String()
		return sum, nil
	}

	for _, obj := range sum.Candidates {
		if err := store.DeleteObject(ctx, obj.Key); err != nil {
			sum.Failed = append(sum.Failed, FailedDelete{Key: obj.Key, Err: err})
			fmt.Fprintf(&b, "FAILED %s: %v\n", obj.Key, err)
			continue
		}
		sum.Deleted = append(sum.Deleted, obj.Key)
		fmt.Fprintf(&b, "DELETED %s\n", obj.Key)
	}
	fmt.Fprintf(&b, "EXECUTE candidates=%d bytes=%d deleted=%d failed=%d\n",
		len(sum.Candidates), sum.CandidateBytes, len(sum.Deleted), len(sum.Failed))
	sum.Output = b.String()
	return sum, nil
}
