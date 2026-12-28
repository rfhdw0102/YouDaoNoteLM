package user

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"YoudaoNoteLm/internal/middleware"
	"YoudaoNoteLm/internal/model/dto/request"
	"YoudaoNoteLm/internal/service"
	"YoudaoNoteLm/pkg/config"
	"YoudaoNoteLm/pkg/jwt"
	"YoudaoNoteLm/pkg/response"

	"github.com/gin-gonic/gin"
)

// AC-11 用户列表管理员鉴权验收测试
// 契约：GET /api/v1/user/list 仅管理员可访问；未登录 401；普通用户 403 且不调用 service；
// 管理员 0 且返回分页数据。

type ac11FakeTokenBlacklist struct {
	service.TokenBlacklistService
}

func (f *ac11FakeTokenBlacklist) IsRevoked(ctx context.Context, jti string) (bool, error) {
	return false, nil
}

type ac11FakeUserService struct {
	service.UserService
	listUsersCalls int
}

func (f *ac11FakeUserService) ListUsers(req *request.UserListRequest) (*response.PageResponse, error) {
	f.listUsersCalls++
	return &response.PageResponse{List: []any{}, Total: 1, Page: 1, Size: 10}, nil
}

type ac11JSONEnvelope struct {
	Code int             `json:"code"`
	Data json.RawMessage `json:"data"`
}

func ac11SetupUserRouter(t *testing.T, roles map[uint]string) (*gin.Engine, *ac11FakeUserService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	config.SetForTest(&config.Config{
		JWT: config.JWTConfig{Secret: "test-secret-key", AccessTokenExp: "15m", Issuer: "test"},
	})

	userSvc := &ac11FakeUserService{}
	ctrl := NewController(userSvc, &ac11FakeTokenBlacklist{})

	statusCheck := func(c *gin.Context) {
		uid := middleware.GetUserID(c)
		if role, ok := roles[uid]; ok {
			c.Set(middleware.ContextRole, role)
		}
		c.Next()
	}

	r := gin.New()
	ctrl.RegisterRoutes(r.Group("/api/v1"), statusCheck)
	return r, userSvc
}

func ac11DoListUsers(t *testing.T, r *gin.Engine, authHeader string) (int, ac11JSONEnvelope) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/user/list?page=1&size=10", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("响应 HTTP 状态应为 200（业务码在 JSON code 字段），实际=%d body=%s", rec.Code, rec.Body.String())
	}
	var env ac11JSONEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("响应 JSON 解码失败: %v body=%s", err, rec.Body.String())
	}
	return env.Code, env
}

func TestAC11_UserListRejectsUnauthenticated(t *testing.T) {
	// # AC-11
	r, userSvc := ac11SetupUserRouter(t, map[uint]string{1: "user", 2: "admin"})

	code, _ := ac11DoListUsers(t, r, "")
	if code != 401 {
		t.Fatalf("未登录访问用户列表应返回业务码 401，实际=%d", code)
	}
	if userSvc.listUsersCalls != 0 {
		t.Fatalf("未登录不应调用 ListUsers，实际调用 %d 次", userSvc.listUsersCalls)
	}
}

func TestAC11_UserListRejectsNonAdmin(t *testing.T) {
	// # AC-11
	r, userSvc := ac11SetupUserRouter(t, map[uint]string{1: "user", 2: "admin"})

	token, err := jwt.GenerateAccessToken(1, "normal-user")
	if err != nil {
		t.Fatalf("生成 access token 失败: %v", err)
	}

	code, _ := ac11DoListUsers(t, r, "Bearer "+token)
	if code != 403 {
		t.Fatalf("普通用户访问用户列表应返回业务码 403，实际=%d", code)
	}
	if userSvc.listUsersCalls != 0 {
		t.Fatalf("普通用户被拒绝时不应调用 ListUsers，实际调用 %d 次", userSvc.listUsersCalls)
	}
}

func TestAC11_UserListAllowsAdmin(t *testing.T) {
	// # AC-11
	r, userSvc := ac11SetupUserRouter(t, map[uint]string{1: "user", 2: "admin"})

	token, err := jwt.GenerateAccessToken(2, "admin-user")
	if err != nil {
		t.Fatalf("生成 access token 失败: %v", err)
	}

	code, env := ac11DoListUsers(t, r, "Bearer "+token)
	if code != 0 {
		t.Fatalf("管理员访问用户列表应返回业务码 0，实际=%d", code)
	}
	if userSvc.listUsersCalls != 1 {
		t.Fatalf("管理员访问用户列表应调用一次 ListUsers，实际调用 %d 次", userSvc.listUsersCalls)
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		t.Fatalf("管理员访问用户列表应返回分页数据，实际 data=%s", string(env.Data))
	}
}
