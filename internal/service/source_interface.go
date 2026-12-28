package service

import (
	"YoudaoNoteLm/internal/model/dto/response"
	"YoudaoNoteLm/internal/model/entity"
)

// SourceService 资料来源服务接口
type SourceService interface {
	List(userID, notebookID uint, keyword string, page, size int) ([]*response.SourceResponse, int64, error)
	GetByID(id uint) (*entity.Source, error)
	Rename(id uint, name string) error
	Delete(id uint) error
	BatchDelete(ids []uint) error
	DeleteFailed(userID, notebookID uint) (int64, error)
	GetContent(id uint) (string, error)
	GetOriginalContent(id uint) (content string, contentType string, err error)
	GetDownloadURL(id uint) (string, error)
	// ReimportAll 重新导入用户所有未向量化的资料
	ReimportAll(userID uint) (int, error)
	// ReimportSelected 重新导入指定的未向量化资料
	ReimportSelected(sourceIDs []uint) (int, error)

	// 带归属校验的读取/改名/删除/批量删除/下载/重新导入（越权 403、不存在 404）
	GetByIDForUser(userID, id uint) (*entity.Source, error)
	RenameForUser(userID, id uint, name string) error
	DeleteForUser(userID, id uint) error
	BatchDeleteForUser(userID uint, ids []uint) error
	GetContentForUser(userID, id uint) (string, error)
	GetOriginalContentForUser(userID, id uint) (content string, contentType string, err error)
	GetDownloadURLForUser(userID, id uint) (string, error)
	ReimportSelectedForUser(userID uint, sourceIDs []uint) (int, error)
	// CreateFromNote 将笔记内容保存为来源
	CreateFromNote(userID, notebookID uint, title, content string) (*response.SourceResponse, error)
	// DeleteByNoteAndNotebook 根据笔记标题和笔记本ID删除来源
	DeleteByNoteAndNotebook(userID, notebookID uint, title string) error
}
