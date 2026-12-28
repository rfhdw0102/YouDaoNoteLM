package service

import (
	stderrors "errors"
	"testing"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
	bizerrors "YoudaoNoteLm/pkg/errors"
	"YoudaoNoteLm/pkg/utils"
)

// AC-11 用户配置归属校验验收测试
// 契约：user_config 的 search/asr/embedding/reranker 更新/删除必须校验资源归属当前用户；
// 越权返回 BizError.Code == 403 且无任何副作用；资源不存在返回 BizError.Code == 404。

const ac11UserConfigEncryptionKey = "01234567890123456789012345678901"

// configOwnerAPI 锁定 AC-11 要求的 UserConfigService 新增归属校验方法签名。
type configOwnerAPI interface {
	UpdateSearchConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteSearchConfigForUser(userID uint, id uint) error
	UpdateASRConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteASRConfigForUser(userID uint, id uint) error
	UpdateEmbeddingConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteEmbeddingConfigForUser(userID uint, id uint) error
	UpdateRerankerConfigForUser(userID uint, id uint, config *entity.UserConfig) error
	DeleteRerankerConfigForUser(userID uint, id uint) error
}

type ac11UserConfigRepo struct {
	repository.UserConfigRepository
	records     map[uint]*entity.UserConfig
	findErr     error
	findCount   int
	updateCount int
	deleteCount int
	lastUpdated *entity.UserConfig
}

func newAC11UserConfigRepo(records ...*entity.UserConfig) *ac11UserConfigRepo {
	r := &ac11UserConfigRepo{records: make(map[uint]*entity.UserConfig)}
	for _, rec := range records {
		cp := *rec
		r.records[rec.ID] = &cp
	}
	return r
}

func (r *ac11UserConfigRepo) FindByID(id uint) (*entity.UserConfig, error) {
	r.findCount++
	if r.findErr != nil {
		return nil, r.findErr
	}
	rec, ok := r.records[id]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (r *ac11UserConfigRepo) Update(config *entity.UserConfig) error {
	r.updateCount++
	cp := *config
	r.lastUpdated = &cp
	r.records[config.ID] = &cp
	return nil
}

func (r *ac11UserConfigRepo) Delete(id uint) error {
	r.deleteCount++
	delete(r.records, id)
	return nil
}

type ac11ClearCall struct {
	userID     uint
	configType string
}

type ac11FakeConfigSvc struct {
	ConfigService
	clearCalls []ac11ClearCall
}

func (f *ac11FakeConfigSvc) ClearUserConfigCache(userID uint, configType string) {
	f.clearCalls = append(f.clearCalls, ac11ClearCall{userID: userID, configType: configType})
}

func ac11BizErrorCode(err error) (int, bool) {
	var be *bizerrors.BizError
	if stderrors.As(err, &be) {
		return be.Code, true
	}
	return 0, false
}

func ac11RequireConfigOwnerAPI(t *testing.T, svc UserConfigService) configOwnerAPI {
	t.Helper()
	api, ok := any(svc).(configOwnerAPI)
	if !ok {
		t.Fatalf("AC-11 接口未实现：UserConfigService 缺少 *ForUser 归属校验方法")
	}
	return api
}

type ac11ConfigTypeCase struct {
	name       string
	configType string
	update     func(api configOwnerAPI, userID, id uint, config *entity.UserConfig) error
	del        func(api configOwnerAPI, userID, id uint) error
}

func ac11ConfigTypeCases() []ac11ConfigTypeCase {
	return []ac11ConfigTypeCase{
		{
			name:       "search",
			configType: "search",
			update: func(a configOwnerAPI, uid, id uint, cfg *entity.UserConfig) error {
				return a.UpdateSearchConfigForUser(uid, id, cfg)
			},
			del: func(a configOwnerAPI, uid, id uint) error { return a.DeleteSearchConfigForUser(uid, id) },
		},
		{
			name:       "asr",
			configType: "asr",
			update: func(a configOwnerAPI, uid, id uint, cfg *entity.UserConfig) error {
				return a.UpdateASRConfigForUser(uid, id, cfg)
			},
			del: func(a configOwnerAPI, uid, id uint) error { return a.DeleteASRConfigForUser(uid, id) },
		},
		{
			name:       "embedding",
			configType: "embedding",
			update: func(a configOwnerAPI, uid, id uint, cfg *entity.UserConfig) error {
				return a.UpdateEmbeddingConfigForUser(uid, id, cfg)
			},
			del: func(a configOwnerAPI, uid, id uint) error { return a.DeleteEmbeddingConfigForUser(uid, id) },
		},
		{
			name:       "reranker",
			configType: "reranker",
			update: func(a configOwnerAPI, uid, id uint, cfg *entity.UserConfig) error {
				return a.UpdateRerankerConfigForUser(uid, id, cfg)
			},
			del: func(a configOwnerAPI, uid, id uint) error { return a.DeleteRerankerConfigForUser(uid, id) },
		},
	}
}

func ac11OwnedUserConfig(id, userID uint, configType string) *entity.UserConfig {
	return &entity.UserConfig{
		BaseEntity: entity.BaseEntity{ID: id},
		UserID:     userID,
		ConfigType: configType,
		Name:       "original-name",
		Provider:   "original-provider",
		Enabled:    true,
	}
}

func TestAC11_UserConfigUpdateRejectsOtherOwner(t *testing.T) {
	// # AC-11
	repo := newAC11UserConfigRepo()
	cfgSvc := &ac11FakeConfigSvc{}
	api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))

	const ownerID uint = 11
	const otherID uint = 22
	const configID uint = 501

	for _, tc := range ac11ConfigTypeCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo.records = map[uint]*entity.UserConfig{}
			repo.updateCount = 0
			repo.deleteCount = 0
			repo.lastUpdated = nil
			repo.findErr = nil
			cfgSvc.clearCalls = nil
			orig := ac11OwnedUserConfig(configID, ownerID, tc.configType)
			cp := *orig
			repo.records[configID] = &cp

			err := tc.update(api, otherID, configID, &entity.UserConfig{
				Name:     "hacked-name",
				Provider: "evil-provider",
				APIKey:   "sk-attacker",
			})
			if err == nil {
				t.Fatalf("越权更新 %s 配置应返回错误", tc.configType)
			}
			code, ok := ac11BizErrorCode(err)
			if !ok || code != bizerrors.CodeForbidden {
				t.Fatalf("越权更新 %s 配置错误码 = %v (biz=%v), want 403", tc.configType, err, ok)
			}
			if repo.updateCount != 0 {
				t.Fatalf("越权更新不应调用 repo.Update，实际调用 %d 次", repo.updateCount)
			}
			if len(cfgSvc.clearCalls) != 0 {
				t.Fatalf("越权更新不应调用 ClearUserConfigCache，实际调用 %d 次", len(cfgSvc.clearCalls))
			}
			stored := repo.records[configID]
			if stored == nil {
				t.Fatalf("越权更新后目标配置记录不应消失")
			}
			if stored.Name != "original-name" || stored.Provider != "original-provider" {
				t.Fatalf("越权更新不应修改目标配置，当前 name=%q provider=%q", stored.Name, stored.Provider)
			}
			if stored.UserID != ownerID || stored.ConfigType != tc.configType {
				t.Fatalf("越权更新不应改变归属/类型，当前 userID=%d configType=%q", stored.UserID, stored.ConfigType)
			}
			if stored.APIKey != "" {
				t.Fatalf("越权更新不应写入 APIKey，当前 apiKey=%q", stored.APIKey)
			}
		})
	}
}

func TestAC11_UserConfigUpdateNotFound(t *testing.T) {
	// # AC-11
	cfgSvc := &ac11FakeConfigSvc{}

	t.Run("nil_record", func(t *testing.T) {
		repo := newAC11UserConfigRepo()
		api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))
		for _, tc := range ac11ConfigTypeCases() {
			err := tc.update(api, 11, 999, &entity.UserConfig{Name: "new-name"})
			code, ok := ac11BizErrorCode(err)
			if !ok || code != bizerrors.CodeNotFound {
				t.Fatalf("%s 更新不存在资源应为 404，实际 err=%v", tc.configType, err)
			}
			if repo.updateCount != 0 || len(cfgSvc.clearCalls) != 0 {
				t.Fatalf("%s 更新不存在资源不应有副作用 update=%d clear=%d", tc.configType, repo.updateCount, len(cfgSvc.clearCalls))
			}
		}
	})

	t.Run("repo_err_not_found", func(t *testing.T) {
		repo := newAC11UserConfigRepo()
		repo.findErr = bizerrors.ErrNotFound
		api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))
		for _, tc := range ac11ConfigTypeCases() {
			err := tc.update(api, 11, 999, &entity.UserConfig{Name: "new-name"})
			code, ok := ac11BizErrorCode(err)
			if !ok || code != bizerrors.CodeNotFound {
				t.Fatalf("%s 更新不存在资源(ErrNotFound)应为 404，实际 err=%v", tc.configType, err)
			}
			if repo.updateCount != 0 || len(cfgSvc.clearCalls) != 0 {
				t.Fatalf("%s 更新不存在资源不应有副作用 update=%d clear=%d", tc.configType, repo.updateCount, len(cfgSvc.clearCalls))
			}
		}
	})
}

func TestAC11_UserConfigUpdateByOwner(t *testing.T) {
	// # AC-11
	const ownerID uint = 11
	const configID uint = 501
	const newPlainAPIKey = "sk-new-secret"

	repo := newAC11UserConfigRepo()
	cfgSvc := &ac11FakeConfigSvc{}
	api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))

	for _, tc := range ac11ConfigTypeCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo.records = map[uint]*entity.UserConfig{}
			repo.updateCount = 0
			repo.deleteCount = 0
			repo.lastUpdated = nil
			repo.findErr = nil
			cfgSvc.clearCalls = nil
			cp := *ac11OwnedUserConfig(configID, ownerID, tc.configType)
			repo.records[configID] = &cp

			err := tc.update(api, ownerID, configID, &entity.UserConfig{
				Name:     "updated-name",
				Provider: "updated-provider",
				APIKey:   newPlainAPIKey,
			})
			if err != nil {
				t.Fatalf("本人更新 %s 配置应成功，实际 err=%v", tc.configType, err)
			}
			if repo.updateCount != 1 {
				t.Fatalf("本人更新 %s 配置 repo.Update 调用次数=%d, want 1", tc.configType, repo.updateCount)
			}
			saved := repo.lastUpdated
			if saved == nil {
				t.Fatalf("本人更新 %s 配置后未记录更新数据", tc.configType)
			}
			if saved.ID != configID || saved.UserID != ownerID || saved.ConfigType != tc.configType {
				t.Fatalf("更新后归属/类型错误 id=%d userID=%d configType=%q", saved.ID, saved.UserID, saved.ConfigType)
			}
			if saved.Name != "updated-name" || saved.Provider != "updated-provider" {
				t.Fatalf("更新后字段未生效 name=%q provider=%q", saved.Name, saved.Provider)
			}
			if saved.APIKey == "" || saved.APIKey == newPlainAPIKey {
				t.Fatalf("更新后 APIKey 应加密存储，实际=%q", saved.APIKey)
			}
			decrypted, decErr := utils.Decrypt(saved.APIKey, []byte(ac11UserConfigEncryptionKey))
			if decErr != nil || decrypted != newPlainAPIKey {
				t.Fatalf("更新后 APIKey 解密失败 err=%v decrypted=%q", decErr, decrypted)
			}
			if len(cfgSvc.clearCalls) != 1 || cfgSvc.clearCalls[0].userID != ownerID || cfgSvc.clearCalls[0].configType != tc.configType {
				t.Fatalf("本人更新 %s 配置应清理一次所属用户缓存，实际=%+v", tc.configType, cfgSvc.clearCalls)
			}
		})
	}
}

func TestAC11_UserConfigDeleteRejectsOtherOwner(t *testing.T) {
	// # AC-11
	const ownerID uint = 11
	const otherID uint = 22
	const configID uint = 501

	repo := newAC11UserConfigRepo()
	cfgSvc := &ac11FakeConfigSvc{}
	api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))

	for _, tc := range ac11ConfigTypeCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo.records = map[uint]*entity.UserConfig{}
			repo.updateCount = 0
			repo.deleteCount = 0
			repo.lastUpdated = nil
			repo.findErr = nil
			cfgSvc.clearCalls = nil
			cp := *ac11OwnedUserConfig(configID, ownerID, tc.configType)
			repo.records[configID] = &cp

			err := tc.del(api, otherID, configID)
			if err == nil {
				t.Fatalf("越权删除 %s 配置应返回错误", tc.configType)
			}
			code, ok := ac11BizErrorCode(err)
			if !ok || code != bizerrors.CodeForbidden {
				t.Fatalf("越权删除 %s 配置错误码 = %v (biz=%v), want 403", tc.configType, err, ok)
			}
			if repo.deleteCount != 0 {
				t.Fatalf("越权删除不应调用 repo.Delete，实际调用 %d 次", repo.deleteCount)
			}
			if len(cfgSvc.clearCalls) != 0 {
				t.Fatalf("越权删除不应调用 ClearUserConfigCache，实际调用 %d 次", len(cfgSvc.clearCalls))
			}
			if _, exists := repo.records[configID]; !exists {
				t.Fatalf("越权删除后目标配置记录仍应存在")
			}
		})
	}
}

func TestAC11_UserConfigDeleteNotFound(t *testing.T) {
	// # AC-11
	cfgSvc := &ac11FakeConfigSvc{}

	t.Run("nil_record", func(t *testing.T) {
		repo := newAC11UserConfigRepo()
		api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))
		for _, tc := range ac11ConfigTypeCases() {
			err := tc.del(api, 11, 999)
			code, ok := ac11BizErrorCode(err)
			if !ok || code != bizerrors.CodeNotFound {
				t.Fatalf("%s 删除不存在资源应为 404，实际 err=%v", tc.configType, err)
			}
			if repo.deleteCount != 0 || len(cfgSvc.clearCalls) != 0 {
				t.Fatalf("%s 删除不存在资源不应有副作用 delete=%d clear=%d", tc.configType, repo.deleteCount, len(cfgSvc.clearCalls))
			}
		}
	})

	t.Run("repo_err_not_found", func(t *testing.T) {
		repo := newAC11UserConfigRepo()
		repo.findErr = bizerrors.ErrNotFound
		api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))
		for _, tc := range ac11ConfigTypeCases() {
			err := tc.del(api, 11, 999)
			code, ok := ac11BizErrorCode(err)
			if !ok || code != bizerrors.CodeNotFound {
				t.Fatalf("%s 删除不存在资源(ErrNotFound)应为 404，实际 err=%v", tc.configType, err)
			}
			if repo.deleteCount != 0 || len(cfgSvc.clearCalls) != 0 {
				t.Fatalf("%s 删除不存在资源不应有副作用 delete=%d clear=%d", tc.configType, repo.deleteCount, len(cfgSvc.clearCalls))
			}
		}
	})
}

func TestAC11_UserConfigDeleteByOwner(t *testing.T) {
	// # AC-11
	const ownerID uint = 11
	const configID uint = 501

	repo := newAC11UserConfigRepo()
	cfgSvc := &ac11FakeConfigSvc{}
	api := ac11RequireConfigOwnerAPI(t, NewUserConfigService(repo, nil, cfgSvc, ac11UserConfigEncryptionKey))

	for _, tc := range ac11ConfigTypeCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo.records = map[uint]*entity.UserConfig{}
			repo.updateCount = 0
			repo.deleteCount = 0
			repo.lastUpdated = nil
			repo.findErr = nil
			cfgSvc.clearCalls = nil
			cp := *ac11OwnedUserConfig(configID, ownerID, tc.configType)
			repo.records[configID] = &cp

			err := tc.del(api, ownerID, configID)
			if err != nil {
				t.Fatalf("本人删除 %s 配置应成功，实际 err=%v", tc.configType, err)
			}
			if repo.deleteCount != 1 {
				t.Fatalf("本人删除 %s 配置 repo.Delete 调用次数=%d, want 1", tc.configType, repo.deleteCount)
			}
			if _, exists := repo.records[configID]; exists {
				t.Fatalf("本人删除 %s 配置后记录应被删除", tc.configType)
			}
			if len(cfgSvc.clearCalls) != 1 || cfgSvc.clearCalls[0].userID != ownerID || cfgSvc.clearCalls[0].configType != tc.configType {
				t.Fatalf("本人删除 %s 配置应清理一次所属用户缓存，实际=%+v", tc.configType, cfgSvc.clearCalls)
			}
		})
	}
}
