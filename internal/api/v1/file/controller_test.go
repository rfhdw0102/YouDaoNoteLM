package file

import (
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type avatarStorageStub struct {
	data []byte
	err  error
}

func (s *avatarStorageStub) Upload(*multipart.FileHeader) (string, error) {
	return "", nil
}

func (s *avatarStorageStub) UploadBytes(string, []byte, string) error { return nil }

func (s *avatarStorageStub) Download(string) ([]byte, error) { return s.data, s.err }

func (s *avatarStorageStub) Delete(string) error { return nil }

func (s *avatarStorageStub) GetPresignedURL(string, time.Duration) (string, error) {
	return "", nil
}

func TestGetAvatarDisablesCaching(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := NewController(&avatarStorageStub{data: []byte("fake-avatar")})
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Params = gin.Params{{Key: "objectName", Value: "/avatars/1.png"}}

	ctrl.GetAvatar(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := recorder.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", got)
	}
	if got := recorder.Body.String(); got != "fake-avatar" {
		t.Errorf("body = %q, want fake-avatar", got)
	}
}

func TestGetAvatarDownloadErrorDoesNotSetNoStore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := NewController(&avatarStorageStub{err: errors.New("download failed")})
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Params = gin.Params{{Key: "objectName", Value: "/avatars/1.png"}}

	ctrl.GetAvatar(context)

	if got := recorder.Body.String(); !strings.Contains(got, `"message":"文件不存在"`) {
		t.Fatalf("body = %q, want file-not-found message", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "" {
		t.Errorf("Cache-Control = %q, want empty", got)
	}
}
