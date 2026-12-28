package service

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
)

// Item-256: fake FileStorage，GetPresignedURL 可配置为返回 MinIO 绝对 URL 或报错，并记录调用次数
type avatarFakeStorage struct {
	presignedURL   string
	presignedErr   error
	presignCalls   int
	uploadedObject string
	uploadedData   []byte
}

func (f *avatarFakeStorage) Upload(file *multipart.FileHeader) (string, error) {
	return "", errors.New("not implemented")
}

func (f *avatarFakeStorage) UploadBytes(objectName string, data []byte, contentType string) error {
	f.uploadedObject = objectName
	f.uploadedData = append([]byte(nil), data...)
	return nil
}

func (f *avatarFakeStorage) Download(filePath string) ([]byte, error) {
	return nil, errors.New("not implemented")
}

func (f *avatarFakeStorage) Delete(filePath string) error {
	return nil
}

func (f *avatarFakeStorage) GetPresignedURL(filePath string, expiry time.Duration) (string, error) {
	f.presignCalls++
	if f.presignedErr != nil {
		return "", f.presignedErr
	}
	return f.presignedURL, nil
}

// Item-256: 最小 fake UserRepository，仅实现测试用到的方法
type avatarFakeUserRepo struct {
	repository.UserRepository
	user        *entity.User
	updatedUser *entity.User
}

func (r *avatarFakeUserRepo) FindByID(id uint) (*entity.User, error) {
	if r.user != nil && r.user.ID == id {
		copied := *r.user
		return &copied, nil
	}
	return nil, nil
}

func (r *avatarFakeUserRepo) Update(user *entity.User) error {
	copied := *user
	r.updatedUser = &copied
	r.user = &copied
	return nil
}

func newAvatarMultipartHeader(t *testing.T, filename string, content []byte) *multipart.FileHeader {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	part, err := mw.CreateFormFile("avatar", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/user/avatar", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if err := req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatalf("parse multipart form: %v", err)
	}
	files := req.MultipartForm.File["avatar"]
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	return files[0]
}

// Item-256 用例1+5: GetUserResponse 对 MinIO 对象路径直接返回相对代理路径，不调用预签名，非头像字段映射不受影响
func TestAvatarGetUserResponseUsesProxyURL(t *testing.T) {
	for _, tc := range []struct {
		name         string
		presignedURL string
		presignedErr error
	}{
		{name: "presign_returns_minio_absolute_url", presignedURL: "http://minio-internal:9000/avatars/1.png?X-Amz-Signature=fake"},
		{name: "presign_returns_error", presignedErr: errors.New("minio unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &avatarFakeStorage{presignedURL: tc.presignedURL, presignedErr: tc.presignedErr}
			svc := NewUserService(&avatarFakeUserRepo{}, nil, st)

			now := time.Now()
			user := &entity.User{
				BaseEntity: entity.BaseEntity{ID: 1, CreatedAt: now, UpdatedAt: now},
				Username:   "tester",
				Email:      "tester@example.com",
				Nickname:   "测试昵称",
				Avatar:     "avatars/1.png",
				Role:       "admin",
				Status:     1,
			}

			resp := svc.GetUserResponse(user)
			wantAvatar := "/api/v1/files/avatar/avatars/1.png"
			if resp.Avatar != wantAvatar {
				t.Fatalf("Avatar = %q, want %q", resp.Avatar, wantAvatar)
			}
			if strings.Contains(resp.Avatar, "minio-internal") {
				t.Fatalf("Avatar must not contain MinIO host: %q", resp.Avatar)
			}
			if st.presignCalls != 0 {
				t.Fatalf("GetPresignedURL should not be called, got %d calls", st.presignCalls)
			}
			if resp.ID != 1 || resp.Username != "tester" || resp.Email != "tester@example.com" ||
				resp.Nickname != "测试昵称" || resp.Role != "admin" || resp.Status != 1 ||
				!resp.CreatedAt.Equal(now) || !resp.UpdatedAt.Equal(now) {
				t.Fatalf("non-avatar fields changed: %+v", resp)
			}
			if user.Avatar != "avatars/1.png" {
				t.Fatalf("input user.Avatar mutated to %q", user.Avatar)
			}
		})
	}
}

// Item-256 用例3+4: 空字符串、存量完整 URL、已带 /api/ 前缀路径保持原值，不被二次拼接
func TestAvatarGetUserResponseBoundaryValues(t *testing.T) {
	cases := []struct {
		name   string
		avatar string
		want   string
	}{
		{name: "empty", avatar: "", want: ""},
		{name: "legacy_http_url", avatar: "http://minio-host:9000/avatars/1.png?X-Amz-Signature=abc", want: "http://minio-host:9000/avatars/1.png?X-Amz-Signature=abc"},
		{name: "legacy_https_url", avatar: "https://cdn.example.com/avatars/1.png", want: "https://cdn.example.com/avatars/1.png"},
		{name: "already_proxy_path", avatar: "/api/v1/files/avatar/avatars/1.png", want: "/api/v1/files/avatar/avatars/1.png"},
		{name: "other_api_path", avatar: "/api/v1/files/other/1.png", want: "/api/v1/files/other/1.png"},
		{name: "object_name", avatar: "avatars/2.jpg", want: "/api/v1/files/avatar/avatars/2.jpg"},
	}

	svc := NewUserService(&avatarFakeUserRepo{}, nil, &avatarFakeStorage{
		presignedURL: "http://minio-internal:9000/presigned.png",
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			user := &entity.User{Avatar: tc.avatar, Nickname: "nick", Role: "user"}
			got := svc.GetUserResponse(user).Avatar
			if got != tc.want {
				t.Fatalf("GetUserResponse(%q).Avatar = %q, want %q", tc.avatar, got, tc.want)
			}
			if user.Avatar != tc.avatar {
				t.Fatalf("user.Avatar mutated from %q to %q", tc.avatar, user.Avatar)
			}
		})
	}
}

// Item-256 用例2: UploadAvatar 上传成功后返回相对代理路径，不调用预签名，DB 仍存 objectName
func TestAvatarUploadAvatarReturnsProxyURL(t *testing.T) {
	for _, tc := range []struct {
		name         string
		presignedURL string
		presignedErr error
	}{
		{name: "presign_available_but_unused", presignedURL: "http://minio-internal:9000/avatars/7.png?sig=xyz"},
		{name: "presign_error_does_not_matter", presignedErr: errors.New("presign broken")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &avatarFakeUserRepo{user: &entity.User{
				BaseEntity: entity.BaseEntity{ID: 7},
				Username:   "uploader",
				Avatar:     "",
			}}
			st := &avatarFakeStorage{presignedURL: tc.presignedURL, presignedErr: tc.presignedErr}
			svc := NewUserService(repo, nil, st)
			fh := newAvatarMultipartHeader(t, "avatar.png", []byte("fake-png-bytes"))

			got, err := svc.UploadAvatar(7, fh)
			if err != nil {
				t.Fatalf("UploadAvatar returned error: %v", err)
			}
			want := "/api/v1/files/avatar/avatars/7.png"
			if got != want {
				t.Fatalf("UploadAvatar URL = %q, want %q", got, want)
			}
			if st.presignCalls != 0 {
				t.Fatalf("GetPresignedURL should not be called, got %d calls", st.presignCalls)
			}
			if st.uploadedObject != "avatars/7.png" || string(st.uploadedData) != "fake-png-bytes" {
				t.Fatalf("unexpected storage upload: object=%q data=%q", st.uploadedObject, string(st.uploadedData))
			}
			if repo.updatedUser == nil || repo.updatedUser.Avatar != "avatars/7.png" {
				t.Fatalf("expected stored avatar objectName avatars/7.png, got %+v", repo.updatedUser)
			}
		})
	}
}
