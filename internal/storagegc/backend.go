package storagegc

import (
	"context"
	"fmt"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/pkg/config"
	"YoudaoNoteLm/pkg/database"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"gorm.io/gorm"
)

// NewRealBackend 按配置文件路径构建真实后端（MinIO 对象存储 + MySQL 只读查询）。
// 配置文件路径为空时沿用服务端 config.Load 约定（./configs/config.yaml）。
func NewRealBackend(configPath string) (ObjectStore, ActiveRefs, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, nil, fmt.Errorf("加载配置失败: %w", err)
	}

	client, err := minio.New(cfg.External.MinIO.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.External.MinIO.AccessKey, cfg.External.MinIO.SecretKey, ""),
		Secure: false,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("MinIO 初始化失败: %w", err)
	}
	store := &minioObjectStore{client: client, bucket: cfg.External.MinIO.Bucket}

	db, err := database.InitMySQL(&cfg.Database.MySQL)
	if err != nil {
		return nil, nil, fmt.Errorf("初始化 MySQL 失败: %w", err)
	}
	refs := &mysqlActiveRefs{db: db}

	return store, refs, nil
}

// minioObjectStore ObjectStore 的 MinIO 实现（只列举与删除，不创建 bucket）
type minioObjectStore struct {
	client *minio.Client
	bucket string
}

func (s *minioObjectStore) ListObjects(ctx context.Context, prefix string) ([]Object, error) {
	var objects []Object
	for info := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: true,
	}) {
		if info.Err != nil {
			return nil, fmt.Errorf("列举 MinIO 对象失败: %w", info.Err)
		}
		objects = append(objects, Object{
			Key:          info.Key,
			Size:         info.Size,
			LastModified: info.LastModified,
		})
	}
	return objects, nil
}

func (s *minioObjectStore) DeleteObject(ctx context.Context, key string) error {
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("删除 MinIO 对象 %s 失败: %w", key, err)
	}
	return nil
}

// mysqlActiveRefs ActiveRefs 的 MySQL 只读实现
type mysqlActiveRefs struct {
	db *gorm.DB
}

func (r *mysqlActiveRefs) ActiveFilePaths(ctx context.Context) (map[string]struct{}, error) {
	var paths []string
	// GORM 查询 entity.Source 时自动附加 deleted_at IS NULL；只读、不写库。
	if err := r.db.WithContext(ctx).
		Model(&entity.Source{}).
		Where("file_path <> ''").
		Distinct().
		Pluck("file_path", &paths).Error; err != nil {
		return nil, fmt.Errorf("查询 source.file_path 失败: %w", err)
	}
	set := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		set[p] = struct{}{}
	}
	return set, nil
}
