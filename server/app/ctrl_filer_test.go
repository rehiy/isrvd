package app

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/filer"
)

func TestFilerHomeRootGuard(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{"member": {HomeDirectory: t.TempDir()}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	app := &App{serviceGeneration: &serviceGeneration{filerSvc: filer.NewService()}}
	for _, path := range []string{".", "/", "nested/..", "/nested/.."} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodDelete, "/?path="+path, nil)
			c.Set("username", "member")
			app.filerFileDelete(c)
			if w.Code != http.StatusForbidden {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
		})
	}
}

func TestUploadFileBatchSizeLimit(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	server := *previous.Server
	server.MaxUploadSize = 512
	snapshot.Server = &server
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	for _, tt := range []struct {
		name    string
		size    int
		known   bool
		status  int
		message string
	}{
		{name: "known oversized body", size: 512, known: true, status: http.StatusBadRequest, message: "文件大小超过限制"},
		{name: "unknown oversized body", size: 512, status: http.StatusBadRequest, message: "解析上传表单失败"},
		{name: "unknown body within limit", size: 1, status: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			file, err := form.CreateFormFile("file", "fixture.txt")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(bytes.Repeat([]byte("x"), tt.size)); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/?path=.", &body)
			c.Request.Header.Set("Content-Type", form.FormDataContentType())
			if !tt.known {
				c.Request.ContentLength = -1
			}
			called := false
			uploadFileBatch(c, http.StatusInternalServerError, func(_, name string, _ multipart.File, size int64) error {
				called = true
				if name != "fixture.txt" || size != int64(tt.size) {
					t.Errorf("file = %q (%d bytes)", name, size)
				}
				return nil
			})
			if w.Code != tt.status || called != (tt.status == http.StatusOK) || !strings.Contains(w.Body.String(), tt.message) {
				t.Fatalf("response = %d %s, uploaded = %t", w.Code, w.Body, called)
			}
		})
	}
}
