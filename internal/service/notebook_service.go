package service

import (
	"context"
	"time"

	"go.uber.org/zap"

	"YoudaoNoteLm/internal/model/dto/request"
	"YoudaoNoteLm/internal/model/dto/response"
	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/rag"
	"YoudaoNoteLm/internal/repository"
	"YoudaoNoteLm/internal/service/external/storage"
	"YoudaoNoteLm/pkg/cache"
	bizerrors "YoudaoNoteLm/pkg/errors"
	"YoudaoNoteLm/pkg/logger"
)

// notebookService 笔记本服务实现
type notebookService struct {
	notebookRepo     repository.NotebookRepository
	sourceRepo       repository.SourceRepository
	conversationRepo repository.ConversationRepository
	messageRepo      repository.MessageRepository
	ingestionSvc     rag.IngestionService
	chatCache        *cache.ChatCache
	summaryCache     *cache.SourceSummaryCache
	cleanup          *sourceCleaner
}

// NewNotebookService 创建笔记本服务
func NewNotebookService(
	notebookRepo repository.NotebookRepository,
	sourceRepo repository.SourceRepository,
	conversationRepo repository.ConversationRepository,
	messageRepo repository.MessageRepository,
	ingestionSvc rag.IngestionService,
	chatCache *cache.ChatCache,
	summaryCache *cache.SourceSummaryCache,
	parentRepo ...repository.ParentBlockRepository,
) NotebookService {
	var parent repository.ParentBlockRepository
	if len(parentRepo) > 0 {
		parent = parentRepo[0]
	}
	return &notebookService{
		notebookRepo:     notebookRepo,
		sourceRepo:       sourceRepo,
		conversationRepo: conversationRepo,
		messageRepo:      messageRepo,
		ingestionSvc:     ingestionSvc,
		chatCache:        chatCache,
		summaryCache:     summaryCache,
		cleanup:          newSourceCleaner(sourceRepo, parent, resolveSharedFileStorage(), ingestionSvc, summaryCache),
	}
}

// Create 创建笔记本
func (s *notebookService) Create(userID uint, req *request.CreateNotebookRequest) (*response.NotebookResponse, error) {
	// 检查是否存在同名笔记本
	exists, err := s.notebookRepo.ExistsByName(userID, req.Name)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, bizerrors.New(bizerrors.CodeConflict, "已存在同名笔记本")
	}

	notebook := &entity.Notebook{
		UserID: userID,
		Name:   req.Name,
	}

	if err := s.notebookRepo.Create(notebook); err != nil {
		return nil, err
	}

	return s.toResponse(notebook), nil
}

// List 查询用户的所有笔记本
func (s *notebookService) List(userID uint) ([]*response.NotebookResponse, error) {
	notebooks, err := s.notebookRepo.ListByUserID(userID)
	if err != nil {
		return nil, err
	}

	result := make([]*response.NotebookResponse, 0, len(notebooks))
	for _, nb := range notebooks {
		result = append(result, s.toResponse(nb))
	}
	return result, nil
}

// Rename 重命名笔记本
func (s *notebookService) Rename(userID, notebookID uint, req *request.RenameNotebookRequest) error {
	notebook, err := s.notebookRepo.FindByID(notebookID)
	if err != nil {
		return err
	}
	if notebook == nil {
		return bizerrors.ErrNotFound
	}

	// 检查权限
	if notebook.UserID != userID {
		return bizerrors.ErrForbidden
	}

	// 检查是否存在同名笔记本（排除自身）
	if notebook.Name != req.Name {
		exists, err := s.notebookRepo.ExistsByName(userID, req.Name)
		if err != nil {
			return err
		}
		if exists {
			return bizerrors.New(bizerrors.CodeConflict, "已存在同名笔记本")
		}
	}

	notebook.Name = req.Name
	return s.notebookRepo.Update(notebook)
}

// Delete 删除笔记本
func (s *notebookService) Delete(userID, notebookID uint) error {
	notebook, err := s.notebookRepo.FindByID(notebookID)
	if err != nil {
		return err
	}
	if notebook == nil {
		return bizerrors.ErrNotFound
	}

	// 检查权限
	if notebook.UserID != userID {
		return bizerrors.ErrForbidden
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cleaner := s.cleanupWithStorage()

	// 先分页取全量 source；拉取失败直接返回错误，此前不得产生任何删除副作用
	all := make([]*entity.Source, 0)
	offset := 0
	for {
		page, _, err := s.sourceRepo.ListByNotebook(userID, notebookID, "", offset, sourceCleanupPageSize)
		if err != nil {
			logger.Error("查询笔记本关联的 source 失败",
				zap.Uint("notebook_id", notebookID),
				zap.Error(err),
			)
			return err
		}
		all = append(all, page...)
		if len(page) < sourceCleanupPageSize {
			break
		}
		offset += len(page)
	}

	// 逐 source 前置清理（向量删除 + parent_blocks）
	cleaner.cleanupPreSteps(ctx, all)

	// 清理该笔记本下所有 source 的摘要缓存
	cleaner.cleanupSummaryBatch(ctx, all)

	// 清理关联会话的 Redis 缓存和消息
	if s.conversationRepo != nil && s.chatCache != nil {
		s.cleanupNotebookConversations(ctx, notebookID)
	}

	// 软删除该笔记本下所有 source 并做对象清理（软删除失败不删对象，但继续删 notebook）
	_ = cleaner.deleteAndCleanupObjectsByNotebook(notebookID, all)

	return s.notebookRepo.Delete(notebookID)
}

// SetStorage 注入文件存储（用于删除笔记本时按引用计数清理 MinIO 原文件）
func (s *notebookService) SetStorage(fs storage.FileStorage) {
	if s.cleanup == nil {
		s.cleanup = newSourceCleaner(s.sourceRepo, nil, fs, s.ingestionSvc, s.summaryCache)
		return
	}
	s.cleanup.storage = fs
}

// cleanupWithStorage 返回带文件存储的清理器（未显式注入时回退到服务层共享存储）
func (s *notebookService) cleanupWithStorage() *sourceCleaner {
	if s.cleanup == nil {
		return newSourceCleaner(s.sourceRepo, nil, resolveSharedFileStorage(), s.ingestionSvc, s.summaryCache)
	}
	if s.cleanup.storage == nil {
		if fs := resolveSharedFileStorage(); fs != nil {
			cp := *s.cleanup
			cp.storage = fs
			return &cp
		}
	}
	return s.cleanup
}

// cleanupNotebookConversations 清理笔记本下所有会话的 Redis 缓存和消息
func (s *notebookService) cleanupNotebookConversations(ctx context.Context, notebookID uint) {
	convs, err := s.conversationRepo.FindByNotebookID(notebookID)
	if err != nil {
		logger.Error("查询笔记本关联的会话失败",
			zap.Uint("notebook_id", notebookID),
			zap.Error(err),
		)
		return
	}

	for _, conv := range convs {
		// 删除消息
		if s.messageRepo != nil {
			if err := s.messageRepo.DeleteByConversationID(conv.ID); err != nil {
				logger.Warn("删除会话消息失败",
					zap.Uint("conversation_id", conv.ID),
					zap.Error(err),
				)
			}
		}
		// 清除 Redis 缓存（消息历史+摘要）
		if err := s.chatCache.DeleteConversationCache(ctx, conv.ID); err != nil {
			logger.Warn("清除会话缓存失败",
				zap.Uint("conversation_id", conv.ID),
				zap.Error(err),
			)
		}
	}

	// 删除会话本身
	if err := s.conversationRepo.DeleteByNotebookID(notebookID); err != nil {
		logger.Error("删除笔记本关联的会话失败",
			zap.Uint("notebook_id", notebookID),
			zap.Error(err),
		)
	}
}

// toResponse 转换为响应 DTO
func (s *notebookService) toResponse(notebook *entity.Notebook) *response.NotebookResponse {
	return &response.NotebookResponse{
		ID:        notebook.ID,
		Name:      notebook.Name,
		CreatedAt: notebook.CreatedAt,
		UpdatedAt: notebook.UpdatedAt,
	}
}
