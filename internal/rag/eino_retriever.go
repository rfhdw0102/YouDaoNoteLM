package rag

import (
	"context"
	"fmt"
	"sort"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
	"YoudaoNoteLm/internal/service/external/reranker"
	"YoudaoNoteLm/pkg/logger"

	"github.com/cloudwego/eino/components/embedding"
	"go.uber.org/zap"
)

// retrieverEmbedderProvider 根据 userID 获取用于检索的 Embedder
type retrieverEmbedderProvider func(ctx context.Context, userID uint) (embedding.Embedder, error)

type retrieverRerankerProvider func(ctx context.Context, userID uint) (reranker.RerankerService, error)

// EinoRetrieverWrapper 通过 VectorStore 契约执行检索，不依赖后端 SDK。
type EinoRetrieverWrapper struct {
	store            VectorStore
	parentBlockRepo  repository.ParentBlockRepository
	sourceRepo       repository.SourceRepository
	embedderProvider retrieverEmbedderProvider
	rerankerProvider retrieverRerankerProvider
	fallbackReranker *einoReranker
	topK             int
}

// NewEinoRetrieverWrapper 创建后端无关的 RAG 检索适配器。
func NewEinoRetrieverWrapper(
	ctx context.Context,
	store VectorStore,
	parentBlockRepo repository.ParentBlockRepository,
	sourceRepo repository.SourceRepository,
	embedderProvider retrieverEmbedderProvider,
	topK int,
	rerankerProvider retrieverRerankerProvider,
) (*EinoRetrieverWrapper, error) {
	if store == nil {
		return nil, fmt.Errorf("vector store 不能为空")
	}
	if topK <= 0 {
		topK = defaultTopK
	}
	fallbackReranker, err := newEinoReranker(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("创建 fallback reranker 失败: %w", err)
	}
	return &EinoRetrieverWrapper{
		store: store, parentBlockRepo: parentBlockRepo, sourceRepo: sourceRepo,
		embedderProvider: embedderProvider, rerankerProvider: rerankerProvider,
		fallbackReranker: fallbackReranker, topK: topK,
	}, nil
}

// Retrieve 执行 RAG 检索。
func (r *EinoRetrieverWrapper) Retrieve(ctx context.Context, req *RetrieveRequest) ([]*RetrieveResult, error) {
	if req == nil {
		return nil, fmt.Errorf("检索请求不能为空")
	}
	topK := r.topK
	if req.TopK > 0 {
		topK = req.TopK
	}
	embedder, err := r.embedderProvider(ctx, req.UserID)
	if err != nil {
		return nil, fmt.Errorf("获取 embedder 失败: %w", err)
	}
	docs, err := r.store.Retrieve(ctx, req.UserID, req.Query, embedder, topK*2, req.SourceIDs)
	if err != nil {
		return nil, err
	}
	// 5. 转换为 RetrieveResult
	candidates := make([]*RetrieveResult, 0, len(docs))
	for _, doc := range docs {
		result := &RetrieveResult{
			Content: doc.Content,
			Score:   float32(doc.Score()),
		}
		if id, ok := numericUint(doc.MetaData["source_id"]); ok {
			result.SourceID = id
		}
		if parentBlockID, ok := numericInt(doc.MetaData["parent_block_id"]); ok {
			result.ParentBlockID = int64(parentBlockID)
		}
		if chunkType, ok := doc.MetaData["chunk_type"].(string); ok {
			result.ChunkType = chunkType
		}
		if chapterPath, ok := doc.MetaData["chapter_path"].(string); ok {
			result.ChapterPath = chapterPath
		}
		if heading, ok := doc.MetaData["heading"].(string); ok {
			result.Heading = heading
		}
		candidates = append(candidates, result)
	}

	// 6. 动态获取用户的 Reranker 配置
	var modelReranker reranker.RerankerService
	if r.rerankerProvider != nil {
		modelReranker, err = r.rerankerProvider(ctx, req.UserID)
		if err != nil {
			logger.Warn("[EinoRetriever] 获取 Reranker 配置失败，将使用 Score Reranker 保底", zap.Error(err))
		}
	}

	// 7. Rerank 策略：
	//    - 配置了 Reranker 模型：直接用 RRF + Reranker 模型精排（跳过 Score Reranker）
	//    - 未配置 Reranker 模型：使用 Score Reranker 作为保底
	if modelReranker != nil {
		// 使用 Reranker 模型精排
		reranked, rerankErr := r.modelRerankerRerank(ctx, req.Query, candidates, modelReranker)
		if rerankErr != nil {
			logger.Warn("[EinoRetriever] Reranker 模型精排失败，降级使用 Score Reranker", zap.Error(rerankErr))
			// 降级到 Score Reranker
			if r.fallbackReranker != nil {
				candidates, _ = r.fallbackReranker.rerankWithScore(ctx, candidates)
			}
		} else {
			candidates = reranked
			logger.Info("[EinoRetriever] Reranker 模型精排完成",
				zap.String("query", req.Query),
				zap.String("reranker", modelReranker.Name()),
				zap.Int("candidateCount", len(candidates)),
			)
		}
	} else {
		// 未配置 Reranker 模型，使用 Score Reranker 保底
		if r.fallbackReranker != nil {
			candidates, err = r.fallbackReranker.rerankWithScore(ctx, candidates)
			if err != nil {
				logger.Warn("[EinoRetriever] Score Rerank 失败，降级使用原始结果", zap.Error(err))
			}
		}
	}

	// 8. TopK 截断
	if len(candidates) > topK {
		candidates = candidates[:topK]
	}

	// 9. Parent Recovery：填充父块完整内容和来源名称
	results, err := r.parentRecovery(ctx, candidates)
	if err != nil {
		logger.Warn("[EinoRetriever] Parent Recovery 失败，降级返回原始结果", zap.Error(err))
		return candidates, nil
	}

	return results, nil
}

// modelRerankerRerank 使用 Reranker 模型进行精排
func (r *EinoRetrieverWrapper) modelRerankerRerank(ctx context.Context, query string, candidates []*RetrieveResult, modelReranker reranker.RerankerService) ([]*RetrieveResult, error) {
	if len(candidates) == 0 {
		return candidates, nil
	}

	// 构建文档列表
	docs := make([]string, len(candidates))
	for i, c := range candidates {
		docs[i] = c.Content
	}

	// 调用 Reranker 模型
	results, err := modelReranker.Rerank(query, docs, 0) // 0 表示返回全部
	if err != nil {
		return nil, fmt.Errorf("Reranker 模型调用失败: %w", err)
	}

	// 按新分数排序
	reranked := make([]*RetrieveResult, len(results))
	for i, result := range results {
		if result.Index >= 0 && result.Index < len(candidates) {
			reranked[i] = candidates[result.Index]
			reranked[i].Score = float32(result.Score)
		}
	}

	// 按分数降序排序
	sort.Slice(reranked, func(i, j int) bool {
		return reranked[i].Score > reranked[j].Score
	})

	return reranked, nil
}

// parentRecovery 为候选结果填充 ParentBlock 的完整内容、标题、章节路径以及资料来源名称
func (r *EinoRetrieverWrapper) parentRecovery(ctx context.Context, candidates []*RetrieveResult) ([]*RetrieveResult, error) {
	seen := make(map[uint]bool)
	var parentIDs []uint
	for _, c := range candidates {
		pid := uint(c.ParentBlockID)
		if pid > 0 && !seen[pid] {
			seen[pid] = true
			parentIDs = append(parentIDs, pid)
		}
	}
	if len(parentIDs) == 0 {
		return candidates, nil
	}

	parentBlocks, err := r.parentBlockRepo.FindByIDs(parentIDs)
	if err != nil {
		return nil, fmt.Errorf("查询 ParentBlock 失败: %w", err)
	}
	parentMap := make(map[uint]*entity.ParentBlock)
	for _, pb := range parentBlocks {
		parentMap[pb.ID] = pb
	}

	sourceSeen := make(map[uint]bool)
	var sourceIDs []uint
	for _, c := range candidates {
		if c.SourceID > 0 && !sourceSeen[c.SourceID] {
			sourceSeen[c.SourceID] = true
			sourceIDs = append(sourceIDs, c.SourceID)
		}
	}
	sourceNames := make(map[uint]string)
	for _, sid := range sourceIDs {
		source, err := r.sourceRepo.FindByID(sid)
		if err == nil && source != nil {
			sourceNames[sid] = source.Name
		}
	}

	for _, c := range candidates {
		pid := uint(c.ParentBlockID)
		if pb, ok := parentMap[pid]; ok {
			c.ParentContent = pb.Content
			c.Heading = pb.Heading
			c.ChapterPath = pb.ChapterPath
		}
		if name, ok := sourceNames[c.SourceID]; ok {
			c.SourceName = name
		}
	}
	return candidates, nil
}
