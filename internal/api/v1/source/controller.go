package source

import (
	"YoudaoNoteLm/internal/middleware"
	"YoudaoNoteLm/internal/model/dto/request"
	"YoudaoNoteLm/internal/service"
	"YoudaoNoteLm/pkg/response"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Controller 资料来源控制器
type Controller struct {
	sourceService  service.SourceService
	tokenBlacklist service.TokenBlacklistService
}

// NewController 创建来源控制器
func NewController(sourceService service.SourceService, tokenBlacklist service.TokenBlacklistService) *Controller {
	return &Controller{sourceService: sourceService, tokenBlacklist: tokenBlacklist}
}

// List 获取来源列表
func (ctrl *Controller) List(c *gin.Context) {
	userID := middleware.GetUserID(c)
	nbID64, err := strconv.ParseUint(c.Param("nbId"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的笔记本ID")
		return
	}
	nbID := uint(nbID64)

	keyword := c.Query("keyword")
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		page = 1
	}
	size, err := strconv.Atoi(c.DefaultQuery("size", "10"))
	if err != nil || size < 1 {
		size = 10
	}

	sources, total, err := ctrl.sourceService.List(userID, nbID, keyword, page, size)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, response.NewPageResponse(sources, total, page, size))
}

// GetByID 获取来源详情
func (ctrl *Controller) GetByID(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的ID")
		return
	}
	id := uint(id64)
	userID := middleware.GetUserID(c)

	source, err := ctrl.sourceService.GetByIDForUser(userID, id)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, source)
}

// Rename 重命名来源
func (ctrl *Controller) Rename(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的ID")
		return
	}
	id := uint(id64)

	var req struct {
		Name string `json:"name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, response.ParseValidationErrors(err))
		return
	}

	userID := middleware.GetUserID(c)
	if err := ctrl.sourceService.RenameForUser(userID, id, req.Name); err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, nil)
}

// Delete 删除来源
func (ctrl *Controller) Delete(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的ID")
		return
	}
	id := uint(id64)

	userID := middleware.GetUserID(c)
	if err := ctrl.sourceService.DeleteForUser(userID, id); err != nil {
		response.BizError(c, err)
		return
	}

	response.SuccessWithMessage(c, "删除成功", nil)
}

// BatchDelete 批量删除
func (ctrl *Controller) BatchDelete(c *gin.Context) {
	var req request.BatchDeleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, response.ParseValidationErrors(err))
		return
	}

	userID := middleware.GetUserID(c)
	if err := ctrl.sourceService.BatchDeleteForUser(userID, req.IDs); err != nil {
		response.BizError(c, err)
		return
	}

	response.SuccessWithMessage(c, "批量删除成功", nil)
}

// DeleteFailed 删除所有失效来源
func (ctrl *Controller) DeleteFailed(c *gin.Context) {
	userID := middleware.GetUserID(c)
	nbID64, err := strconv.ParseUint(c.Param("nbId"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的笔记本ID")
		return
	}
	nbID := uint(nbID64)

	count, err := ctrl.sourceService.DeleteFailed(userID, nbID)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, map[string]int64{"deleted_count": count})
}

// GetContent 获取Markdown内容
func (ctrl *Controller) GetContent(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的ID")
		return
	}
	id := uint(id64)

	userID := middleware.GetUserID(c)
	content, err := ctrl.sourceService.GetContentForUser(userID, id)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, map[string]string{"content": content})
}

// GetOriginal 获取原格式内容
func (ctrl *Controller) GetOriginal(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的ID")
		return
	}
	id := uint(id64)

	userID := middleware.GetUserID(c)
	content, contentType, err := ctrl.sourceService.GetOriginalContentForUser(userID, id)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, map[string]string{
		"content": content,
		"type":    contentType,
	})
}

// GetDownloadURL 获取文件下载链接
func (ctrl *Controller) GetDownloadURL(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的ID")
		return
	}
	id := uint(id64)

	userID := middleware.GetUserID(c)
	url, err := ctrl.sourceService.GetDownloadURLForUser(userID, id)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, map[string]string{"url": url})
}

// ReimportAll 重新导入用户所有未向量化的资料
func (ctrl *Controller) ReimportAll(c *gin.Context) {
	userID := middleware.GetUserID(c)

	count, err := ctrl.sourceService.ReimportAll(userID)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, map[string]int{"reimported_count": count})
}

// ReimportSelected 重新导入指定的未向量化资料
func (ctrl *Controller) ReimportSelected(c *gin.Context) {
	var req struct {
		SourceIDs []uint `json:"source_ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请选择要导入的资料")
		return
	}

	userID := middleware.GetUserID(c)
	count, err := ctrl.sourceService.ReimportSelectedForUser(userID, req.SourceIDs)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, map[string]int{"reimported_count": count})
}

// CreateFromNote 将笔记保存为来源
func (ctrl *Controller) CreateFromNote(c *gin.Context) {
	userID := middleware.GetUserID(c)
	if userID == 0 {
		response.Unauthorized(c, "user is not authenticated")
		return
	}

	nbID64, err := strconv.ParseUint(c.Param("nbId"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的笔记本ID")
		return
	}
	nbID := uint(nbID64)

	var req struct {
		Title   string `json:"title" binding:"required"`
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, response.ParseValidationErrors(err))
		return
	}

	source, err := ctrl.sourceService.CreateFromNote(userID, nbID, req.Title, req.Content)
	if err != nil {
		response.BizError(c, err)
		return
	}

	response.Success(c, source)
}

// DeleteByNote 根据笔记标题删除来源
func (ctrl *Controller) DeleteByNote(c *gin.Context) {
	userID := middleware.GetUserID(c)
	if userID == 0 {
		response.Unauthorized(c, "user is not authenticated")
		return
	}

	nbID64, err := strconv.ParseUint(c.Param("nbId"), 10, 64)
	if err != nil {
		response.BadRequest(c, "无效的笔记本ID")
		return
	}
	nbID := uint(nbID64)

	var req struct {
		Title string `json:"title" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, response.ParseValidationErrors(err))
		return
	}

	if err := ctrl.sourceService.DeleteByNoteAndNotebook(userID, nbID, req.Title); err != nil {
		response.BizError(c, err)
		return
	}

	response.SuccessWithMessage(c, "取消来源成功", nil)
}
