package service

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"go.uber.org/zap"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/rag"
	"YoudaoNoteLm/internal/repository"
	"YoudaoNoteLm/internal/service/external/storage"
	"YoudaoNoteLm/pkg/cache"
	"YoudaoNoteLm/pkg/logger"
)

const sourceCleanupPageSize = 200

// sharedFileStorage 服务层共享的文件存储实现。
// 背景：NotebookService 的构造函数（冻结契约）不接收 storage 参数，但删除笔记本需要按引用计数
// 清理 MinIO 原文件；因此由 SourceService 构造时登记，NotebookService 构造时取用，
// 并可通过 SetStorage 显式覆盖。
var sharedFileStorage = struct {
	mu sync.RWMutex
	fs storage.FileStorage
}{}

func registerSharedFileStorage(fs storage.FileStorage) {
	if fs == nil {
		return
	}
	sharedFileStorage.mu.Lock()
	defer sharedFileStorage.mu.Unlock()
	sharedFileStorage.fs = fs
}

func resolveSharedFileStorage() storage.FileStorage {
	sharedFileStorage.mu.RLock()
	defer sharedFileStorage.mu.RUnlock()
	return sharedFileStorage.fs
}

// sourceCleaner 统一清理实现：所有 source 删除入口（含删除笔记本）共用同一套步骤。
type sourceCleaner struct {
	sourceRepo   repository.SourceRepository
	parentRepo   repository.ParentBlockRepository
	storage      storage.FileStorage
	ingestionSvc rag.IngestionService
	summaryCache *cache.SourceSummaryCache
}

func newSourceCleaner(sourceRepo repository.SourceRepository, parentRepo repository.ParentBlockRepository, storage storage.FileStorage, ingestionSvc rag.IngestionService, summaryCache *cache.SourceSummaryCache) *sourceCleaner {
	return &sourceCleaner{
		sourceRepo:   sourceRepo,
		parentRepo:   parentRepo,
		storage:      storage,
		ingestionSvc: ingestionSvc,
		summaryCache: summaryCache,
	}
}

// cleanupSourcePreSteps 单条 source 的前置清理：向量删除（无条件）+ 父块软删除，失败只记日志。
func (c *sourceCleaner) cleanupSourcePreSteps(ctx context.Context, source *entity.Source) {
	if source == nil {
		return
	}
	if c.ingestionSvc != nil {
		if err := c.ingestionSvc.DeleteSource(ctx, source.UserID, source.ID); err != nil {
			logger.Error("删除源向量数据失败",
				zap.Uint("source_id", source.ID),
				zap.Uint("user_id", source.UserID),
				zap.Error(err),
			)
		}
	}
	if c.parentRepo != nil {
		if err := c.parentRepo.DeleteBySourceID(source.ID); err != nil {
			logger.Error("删除源父块失败",
				zap.Uint("source_id", source.ID),
				zap.Error(err),
			)
		}
	}
}

// cleanupPreSteps 逐条执行前置清理（向量 + 父块）。
func (c *sourceCleaner) cleanupPreSteps(ctx context.Context, sources []*entity.Source) {
	for _, source := range sources {
		c.cleanupSourcePreSteps(ctx, source)
	}
}

// cleanupSummaryBatch 批量删除摘要缓存（按输入顺序），失败只记 Warn。
func (c *sourceCleaner) cleanupSummaryBatch(ctx context.Context, sources []*entity.Source) {
	if c.summaryCache == nil {
		return
	}
	ids := make([]uint, 0, len(sources))
	for _, source := range sources {
		if source == nil {
			continue
		}
		ids = append(ids, source.ID)
	}
	if len(ids) == 0 {
		return
	}
	if err := c.summaryCache.BatchDelete(ctx, ids); err != nil {
		logger.Warn("批量删除摘要缓存失败",
			zap.Uints("source_ids", ids),
			zap.Error(err),
		)
	}
}

// cleanupObjects 在 DB 软删除提交后清理 MinIO 原文件：
// 仅处理 uploads/ 前缀路径，按 filePath 去重（保持首次出现顺序），引用计数为 0 才物理删除。
func (c *sourceCleaner) cleanupObjects(sources []*entity.Source) {
	if c.storage == nil {
		return
	}
	seen := make(map[string]struct{}, len(sources))
	paths := make([]string, 0, len(sources))
	for _, source := range sources {
		if source == nil {
			continue
		}
		fp := source.FilePath
		if fp == "" || !strings.HasPrefix(fp, "uploads/") {
			continue
		}
		if _, ok := seen[fp]; ok {
			continue
		}
		seen[fp] = struct{}{}
		paths = append(paths, fp)
	}
	for _, fp := range paths {
		n, err := c.countActiveByFilePath(fp)
		if err != nil {
			logger.Error("统计 source 原文件引用数失败",
				zap.String("file_path", fp),
				zap.Error(err),
			)
			continue
		}
		if n > 0 {
			continue
		}
		if err := c.storage.Delete(fp); err != nil {
			logger.Error("删除 source 原文件失败",
				zap.String("file_path", fp),
				zap.Error(err),
			)
		}
	}
}

// countActiveByFilePath 统计未软删除 source 中相同 file_path 的条数。
// 仓储实现缺失该能力或调用异常时按“计数失败”处理（跳过对象删除），不中断整个删除流程。
func (c *sourceCleaner) countActiveByFilePath(filePath string) (count int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			count = 0
			err = fmt.Errorf("统计 source 原文件引用数异常: %v", r)
		}
	}()
	return c.sourceRepo.CountActiveByFilePath(filePath)
}

// deleteAndCleanupObjectsByNotebook source 软删除（按笔记本）+ 对象清理；返回 DB 软删错误。
func (c *sourceCleaner) deleteAndCleanupObjectsByNotebook(notebookID uint, sources []*entity.Source) error {
	if err := c.sourceRepo.DeleteByNotebookID(notebookID); err != nil {
		logger.Error("删除笔记本关联的 source 失败",
			zap.Uint("notebook_id", notebookID),
			zap.Error(err),
		)
		return err
	}
	c.cleanupObjects(sources)
	return nil
}

// CleanupOne 单条完整清理（步骤 1–4 + 单条对象清理）。
// 返回值只反映 DB 软删错误；向量/父块/摘要/对象失败仅记日志。
func (c *sourceCleaner) CleanupOne(ctx context.Context, source *entity.Source) error {
	if source == nil {
		return nil
	}
	c.cleanupSourcePreSteps(ctx, source)
	if c.summaryCache != nil {
		if err := c.summaryCache.Delete(ctx, source.ID); err != nil {
			logger.Warn("删除摘要缓存失败",
				zap.Uint("source_id", source.ID),
				zap.Error(err),
			)
		}
	}
	if err := c.sourceRepo.Delete(source.ID); err != nil {
		logger.Error("删除 source 记录失败",
			zap.Uint("source_id", source.ID),
			zap.Error(err),
		)
		return err
	}
	c.cleanupObjects([]*entity.Source{source})
	return nil
}

// CleanupBatch 批量清理：逐条前置步骤，摘要缓存一次批量，DB 用一次 BatchDelete，再做对象清理。
// 返回值只反映 DB 软删错误。
func (c *sourceCleaner) CleanupBatch(ctx context.Context, sources []*entity.Source) error {
	if len(sources) == 0 {
		return nil
	}
	c.cleanupPreSteps(ctx, sources)
	c.cleanupSummaryBatch(ctx, sources)

	ids := make([]uint, 0, len(sources))
	for _, source := range sources {
		if source == nil {
			continue
		}
		ids = append(ids, source.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	if err := c.sourceRepo.BatchDelete(ids); err != nil {
		logger.Error("批量删除 source 记录失败",
			zap.Uints("source_ids", ids),
			zap.Error(err),
		)
		return err
	}
	c.cleanupObjects(sources)
	return nil
}

// CleanupByNotebook 笔记本批量清理：逐条前置步骤，摘要缓存一次批量，DB 用一次 DeleteByNotebookID，再做对象清理。
// 返回值只反映 DB 软删错误。
func (c *sourceCleaner) CleanupByNotebook(ctx context.Context, notebookID uint, sources []*entity.Source) error {
	c.cleanupPreSteps(ctx, sources)
	c.cleanupSummaryBatch(ctx, sources)
	return c.deleteAndCleanupObjectsByNotebook(notebookID, sources)
}
