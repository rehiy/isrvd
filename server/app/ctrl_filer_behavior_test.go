package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/filer"
)

func newFilerApp(t *testing.T, maxUpload int64) (*App, string) {
	t.Helper()
	home := t.TempDir()
	previous := config.Current()
	snapshot := *previous
	server := *previous.Server
	server.MaxUploadSize = maxUpload
	snapshot.Server = &server
	snapshot.Members = map[string]*config.MemberConfig{
		"member": {Username: "member", HomeDirectory: home},
	}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })
	return &App{serviceGeneration: &serviceGeneration{filerSvc: filer.NewService()}}, home
}

func filerContext(method, target string, body io.Reader) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, body)
	c.Set("username", "member")
	return c, w
}

func filerJSONContext(t *testing.T, target string, body any) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	c, w := filerContext(http.MethodPost, target, reader)
	if reader != nil {
		c.Request.Header.Set("Content-Type", "application/json")
	}
	return c, w
}

func filerStatus(t *testing.T, w *httptest.ResponseRecorder, want int, message string) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status = %d, want %d, body = %s", w.Code, want, w.Body.String())
	}
	if message != "" && !strings.Contains(w.Body.String(), message) {
		t.Fatalf("body = %s, want containing %q", w.Body.String(), message)
	}
}

func filerMultipartRequest(t *testing.T, path, name, content string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if path != "" {
		if err := form.WriteField("path", path); err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	c, w := filerContext(http.MethodPost, "/api/filer/upload", &body)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	return c, w
}

func TestFilerRoutesDefinition(t *testing.T) {
	routes := (&App{}).defineFilerRoutes()
	if len(routes) != 13 {
		t.Fatalf("routes = %d, want 13", len(routes))
	}
	seen := map[string]bool{}
	for _, route := range routes {
		key := route.Method + " " + route.Path
		if seen[key] {
			t.Fatalf("duplicate route %s", key)
		}
		seen[key] = true
		if route.Module != "filer" || route.Label == "" || route.Handler == nil {
			t.Fatalf("incomplete route %+v", route)
		}
	}
	if routes[2].Path != "/filer/download" || !routes[2].QueryToken {
		t.Fatalf("download route = %+v", routes[2])
	}
}

func TestFilerListAndDirSize(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)
	if err := os.MkdirAll(filepath.Join(home, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sub", "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name    string
		query   string
		status  int
		message string
	}{
		{name: "list success", query: "?path=sub", status: http.StatusOK, message: "获取文件列表成功"},
		{name: "list root", query: "?path=.", status: http.StatusOK, message: "sub"},
		{name: "list bind error", query: "", status: http.StatusBadRequest},
		{name: "list escape", query: "?path=../elsewhere", status: http.StatusForbidden, message: "路径越界"},
		{name: "list missing dir", query: "?path=absent", status: http.StatusNotFound, message: "目录不存在"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, w := filerContext(http.MethodGet, "/api/filer/files"+tt.query, nil)
			app.filerFileList(c)
			filerStatus(t, w, tt.status, tt.message)
		})
	}

	for _, tt := range []struct {
		name    string
		query   string
		status  int
		message string
	}{
		{name: "size success", query: "?path=sub", status: http.StatusOK, message: "计算目录大小成功"},
		{name: "size bind error", query: "", status: http.StatusBadRequest},
		{name: "size escape", query: "?path=../elsewhere", status: http.StatusForbidden},
		{name: "size missing", query: "?path=absent", status: http.StatusInternalServerError, message: "无法计算目录大小"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, w := filerContext(http.MethodGet, "/api/filer/dir-size"+tt.query, nil)
			app.filerDirSize(c)
			filerStatus(t, w, tt.status, tt.message)
		})
	}
}

func TestRespondFilerMutationErrorBranches(t *testing.T) {
	for _, tt := range []struct {
		name    string
		err     error
		status  int
		message string
	}{
		{name: "outside home", err: filer.ErrPathOutsideHome, status: http.StatusForbidden, message: "路径越界"},
		{name: "wrapped outside home", err: fmt.Errorf("wrap: %w", filer.ErrPathOutsideHome), status: http.StatusForbidden, message: "路径越界"},
		{name: "home archive", err: filer.ErrHomeArchive, status: http.StatusForbidden, message: "文件管理根目录"},
		{name: "home rename", err: filer.ErrHomeRename, status: http.StatusForbidden, message: "文件管理根目录"},
		{name: "default", err: errors.New("boom"), status: http.StatusInternalServerError, message: "无法重命名文件"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, w := filerContext(http.MethodPost, "/", nil)
			respondFilerMutationError(c, tt.err, "无法重命名文件")
			filerStatus(t, w, tt.status, tt.message)
		})
	}
}

func TestFilerAbsPathHelper(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)
	c, w := filerContext(http.MethodGet, "/", nil)
	path, ok := app.filerAbsPath(c, "a.txt")
	if !ok || path != filepath.Join(home, "a.txt") || w.Code != http.StatusOK {
		t.Fatalf("path = %q, ok = %t, status = %d", path, ok, w.Code)
	}
	c, w = filerContext(http.MethodGet, "/", nil)
	path, ok = app.filerAbsPath(c, "../outside")
	if ok || path != "" || w.Code != http.StatusForbidden {
		t.Fatalf("escape path = %q, ok = %t, status = %d", path, ok, w.Code)
	}
}

func TestFilerDeleteRenameZipBranches(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(home, name))
		return err == nil
	}

	write("gone.txt", "x")
	c, w := filerContext(http.MethodDelete, "/api/filer/file", nil)
	app.filerFileDelete(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerContext(http.MethodDelete, "/api/filer/file?path=.", nil)
	app.filerFileDelete(c)
	filerStatus(t, w, http.StatusForbidden, "根目录")

	c, w = filerContext(http.MethodDelete, "/api/filer/file?path=gone.txt", nil)
	app.filerFileDelete(c)
	filerStatus(t, w, http.StatusOK, "文件删除成功")
	if exists("gone.txt") {
		t.Fatal("file should be deleted")
	}

	// A file used as home makes os.OpenRoot fail with a generic error.
	write("notadir", "x")
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{
		"member": {Username: "member", HomeDirectory: filepath.Join(home, "notadir")},
	}
	config.Publish(&snapshot)
	c, w = filerContext(http.MethodDelete, "/api/filer/file?path=anything", nil)
	app.filerFileDelete(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法删除文件")
	config.Publish(previous)

	c, w = filerJSONContext(t, "/api/filer/rename", nil)
	app.filerFileRename(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/rename", map[string]string{"path": ".", "target": "new"})
	app.filerFileRename(c)
	filerStatus(t, w, http.StatusForbidden, "")

	write("old.txt", "content")
	c, w = filerJSONContext(t, "/api/filer/rename", map[string]string{"path": "old.txt", "target": "new.txt"})
	app.filerFileRename(c)
	filerStatus(t, w, http.StatusOK, "文件重命名成功")
	if !exists("new.txt") || exists("old.txt") {
		t.Fatal("rename did not move file")
	}

	c, w = filerJSONContext(t, "/api/filer/rename", map[string]string{"path": "absent.txt", "target": "other.txt"})
	app.filerFileRename(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法重命名文件")

	c, w = filerJSONContext(t, "/api/filer/zip", nil)
	app.filerFileZip(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/zip", map[string]string{"path": "."})
	app.filerFileZip(c)
	filerStatus(t, w, http.StatusForbidden, "")

	c, w = filerJSONContext(t, "/api/filer/zip", map[string]string{"path": "new.txt"})
	app.filerFileZip(c)
	filerStatus(t, w, http.StatusOK, "压缩文件创建成功")
	if !exists("new.txt.zip") {
		t.Fatal("archive was not created")
	}

	c, w = filerJSONContext(t, "/api/filer/zip", map[string]string{"path": "absent.txt"})
	app.filerFileZip(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法创建压缩文件")
}

func TestFilerCreateReadUpdateBranches(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)

	c, w := filerJSONContext(t, "/api/filer/file", nil)
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/file", map[string]string{"path": "note.txt", "content": "hello"})
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusOK, "文件创建成功")

	c, w = filerJSONContext(t, "/api/filer/file?createOnly=true", map[string]string{"path": "note.txt", "content": "other"})
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusConflict, "文件已存在")

	c, w = filerJSONContext(t, "/api/filer/file?createOnly=true", map[string]string{"path": "deep/only.txt", "content": "only"})
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusOK, "文件创建成功")

	c, w = filerJSONContext(t, "/api/filer/file", map[string]string{"path": "deep", "content": "x"})
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法创建文件")

	c, w = filerJSONContext(t, "/api/filer/file", map[string]string{"path": "../outside", "content": "x"})
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusForbidden, "")

	if err := os.MkdirAll(filepath.Join(home, "adir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "binary.bin"), []byte{0, 1, 2, 3}, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "big.txt"), bytes.Repeat([]byte("x"), 1<<20), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(home, "big.txt"), 8<<20+1); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "loop.txt"), filepath.Join(home, "loop.txt")); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name    string
		query   string
		status  int
		message string
	}{
		{name: "read success", query: "?path=note.txt", status: http.StatusOK, message: "hello"},
		{name: "read bind error", query: "", status: http.StatusBadRequest},
		{name: "read escape", query: "?path=../outside", status: http.StatusForbidden},
		{name: "read directory", query: "?path=adir", status: http.StatusBadRequest, message: "路径是目录"},
		{name: "read missing", query: "?path=absent.txt", status: http.StatusNotFound, message: "文件未找到"},
		{name: "read binary", query: "?path=binary.bin", status: http.StatusUnsupportedMediaType, message: "文本文件"},
		{name: "read too large", query: "?path=big.txt", status: http.StatusRequestEntityTooLarge, message: "在线编辑上限"},
		{name: "read generic error", query: "?path=loop.txt", status: http.StatusInternalServerError, message: "读取文件失败"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, w := filerContext(http.MethodGet, "/api/filer/file"+tt.query, nil)
			app.filerFileRead(c)
			filerStatus(t, w, tt.status, tt.message)
		})
	}

	if os.Geteuid() != 0 {
		if err := os.WriteFile(filepath.Join(home, "locked.txt"), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(home, "locked.txt"), 0000); err != nil {
			t.Fatal(err)
		}
		c, w := filerContext(http.MethodGet, "/api/filer/file?path=locked.txt", nil)
		app.filerFileRead(c)
		filerStatus(t, w, http.StatusForbidden, "权限不足")
	}

	c, w = filerJSONContext(t, "/api/filer/file", nil)
	app.filerFileUpdate(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/file", map[string]string{"path": "note.txt", "content": "updated"})
	app.filerFileUpdate(c)
	filerStatus(t, w, http.StatusOK, "文件保存成功")
	if data, err := os.ReadFile(filepath.Join(home, "note.txt")); err != nil || string(data) != "updated" {
		t.Fatalf("updated content = %q, err = %v", data, err)
	}

	c, w = filerJSONContext(t, "/api/filer/file", map[string]string{"path": "adir", "content": "x"})
	app.filerFileUpdate(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法保存文件")

	// bindFilerContent rejects oversized edit payloads before path resolution.
	body := strings.NewReader(fmt.Sprintf(`{"path":"note.txt","content":%q}`, strings.Repeat("a", 8<<20+1)))
	c, w = filerContext(http.MethodPost, "/api/filer/file", body)
	c.Request.Header.Set("Content-Type", "application/json")
	app.filerFileCreate(c)
	filerStatus(t, w, http.StatusRequestEntityTooLarge, "在线编辑上限")

	if _, _, ok := bindFilerContent(c, app); ok {
		t.Fatal("bind should fail with an oversized body")
	}
}

func TestFilerMkdirChmodBranches(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)

	c, w := filerJSONContext(t, "/api/filer/dir", nil)
	app.filerFileMkdir(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/dir", map[string]string{"path": "created"})
	app.filerFileMkdir(c)
	filerStatus(t, w, http.StatusOK, "目录创建成功")

	c, w = filerJSONContext(t, "/api/filer/dir", map[string]string{"path": "created"})
	app.filerFileMkdir(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法创建目录")

	c, w = filerJSONContext(t, "/api/filer/dir", map[string]string{"path": "../outside"})
	app.filerFileMkdir(c)
	filerStatus(t, w, http.StatusForbidden, "")

	if err := os.WriteFile(filepath.Join(home, "mode.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	c, w = filerJSONContext(t, "/api/filer/chmod", nil)
	app.filerFileChmod(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/chmod", map[string]string{"path": "mode.txt", "mode": "invalid"})
	app.filerFileChmod(c)
	filerStatus(t, w, http.StatusBadRequest, "无效的权限值")

	c, w = filerJSONContext(t, "/api/filer/chmod", map[string]string{"path": "mode.txt", "mode": "0600"})
	app.filerFileChmod(c)
	filerStatus(t, w, http.StatusOK, "权限修改成功")
	info, err := os.Stat(filepath.Join(home, "mode.txt"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %v, err = %v", info, err)
	}

	c, w = filerJSONContext(t, "/api/filer/chmod", map[string]string{"path": "../outside", "mode": "0600"})
	app.filerFileChmod(c)
	filerStatus(t, w, http.StatusForbidden, "")
}

func TestFilerUploadBranches(t *testing.T) {
	app, home := newFilerApp(t, 512)

	c, w := filerMultipartRequest(t, "", "fixture.txt", "payload")
	c.Request.ContentLength = 4096
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusBadRequest, "文件大小超过限制")

	c, w = filerMultipartRequest(t, "", "fixture.txt", strings.Repeat("x", 900))
	c.Request.ContentLength = -1
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusBadRequest, "未上传文件")

	c, w = filerContext(http.MethodPost, "/api/filer/upload", strings.NewReader("no multipart"))
	c.Request.Header.Set("Content-Type", "application/octet-stream")
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusBadRequest, "未上传文件")

	c, w = filerMultipartRequest(t, "", "fixture.txt", "payload")
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusOK, "文件上传成功")
	if data, err := os.ReadFile(filepath.Join(home, "fixture.txt")); err != nil || string(data) != "payload" {
		t.Fatalf("uploaded content = %q, err = %v", data, err)
	}

	c, w = filerMultipartRequest(t, "sub", "nested.txt", "nested")
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法写入文件")

	if err := os.MkdirAll(filepath.Join(home, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	c, w = filerMultipartRequest(t, "sub", "nested.txt", "nested")
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusOK, "文件上传成功")
	if data, err := os.ReadFile(filepath.Join(home, "sub", "nested.txt")); err != nil || string(data) != "nested" {
		t.Fatalf("nested content = %q, err = %v", data, err)
	}

	c, w = filerMultipartRequest(t, "../escape", "evil.txt", "x")
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusForbidden, "")

	c, w = filerMultipartRequest(t, "", "sub", "x")
	app.filerFileUpload(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法写入文件")
}

func TestFilerDownloadBranches(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)
	if err := os.WriteFile(filepath.Join(home, "note.txt"), []byte("download me"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "image.png"), []byte("PNG"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "adir"), 0755); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name    string
		query   string
		status  int
		message string
	}{
		{name: "bind error", query: "", status: http.StatusBadRequest},
		{name: "escape", query: "?path=../outside", status: http.StatusForbidden},
		{name: "unsupported preview", query: "?path=note.txt&inline=true", status: http.StatusUnsupportedMediaType, message: "不支持预览的文件类型"},
		{name: "missing file", query: "?path=absent.txt", status: http.StatusNotFound, message: "文件未找到"},
		{name: "directory", query: "?path=adir", status: http.StatusNotFound, message: "文件未找到"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, w := filerContext(http.MethodGet, "/api/filer/download"+tt.query, nil)
			app.filerFileDownload(c)
			filerStatus(t, w, tt.status, tt.message)
		})
	}

	c, w := filerContext(http.MethodGet, "/api/filer/download?path=image.png&inline=true", nil)
	app.filerFileDownload(c)
	filerStatus(t, w, http.StatusOK, "PNG")
	if got := w.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content type = %q", got)
	}
	if got := w.Header().Get("Content-Disposition"); !strings.Contains(got, "inline") || !strings.Contains(got, "image.png") {
		t.Fatalf("disposition = %q", got)
	}
	if got := w.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("frame options = %q", got)
	}

	c, w = filerContext(http.MethodGet, "/api/filer/download?path=note.txt", nil)
	app.filerFileDownload(c)
	filerStatus(t, w, http.StatusOK, "download me")
	if got := w.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") || !strings.Contains(got, "note.txt") {
		t.Fatalf("disposition = %q", got)
	}

	c, w = filerContext(http.MethodGet, "/api/filer/download?path=note.txt", nil)
	c.Request.Header.Set("Range", "bytes=0-3")
	app.filerFileDownload(c)
	if w.Code != http.StatusPartialContent || w.Body.String() != "down" {
		t.Fatalf("range response = %d %q", w.Code, w.Body.String())
	}
}

func writeFilerZIP(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, content := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestFilerUnzipBranches(t *testing.T) {
	app, home := newFilerApp(t, 1<<20)
	writeFilerZIP(t, filepath.Join(home, "bundle.zip"), map[string]string{"entry.txt": "unzipped"})

	c, w := filerJSONContext(t, "/api/filer/unzip", nil)
	app.filerFileUnzip(c)
	filerStatus(t, w, http.StatusBadRequest, "")

	c, w = filerJSONContext(t, "/api/filer/unzip", map[string]string{"path": "../outside.zip"})
	app.filerFileUnzip(c)
	filerStatus(t, w, http.StatusForbidden, "")

	for _, target := range []string{"/absolute", "../up", "nested/dir", ".", ".."} {
		t.Run("invalid target "+target, func(t *testing.T) {
			c, w := filerJSONContext(t, "/api/filer/unzip", map[string]string{"path": "bundle.zip", "targetDir": target})
			app.filerFileUnzip(c)
			filerStatus(t, w, http.StatusBadRequest, "无效的目录名")
		})
	}

	c, w = filerJSONContext(t, "/api/filer/unzip", map[string]string{"path": "bundle.zip", "targetDir": "out"})
	app.filerFileUnzip(c)
	filerStatus(t, w, http.StatusOK, "文件解压成功")
	if data, err := os.ReadFile(filepath.Join(home, "out", "entry.txt")); err != nil || string(data) != "unzipped" {
		t.Fatalf("unzipped content = %q, err = %v", data, err)
	}

	c, w = filerJSONContext(t, "/api/filer/unzip", map[string]string{"path": "bundle.zip"})
	app.filerFileUnzip(c)
	filerStatus(t, w, http.StatusOK, "文件解压成功")
	if data, err := os.ReadFile(filepath.Join(home, "entry.txt")); err != nil || string(data) != "unzipped" {
		t.Fatalf("unzipped content = %q, err = %v", data, err)
	}

	if err := os.WriteFile(filepath.Join(home, "broken.zip"), []byte("not a zip"), 0644); err != nil {
		t.Fatal(err)
	}
	c, w = filerJSONContext(t, "/api/filer/unzip", map[string]string{"path": "broken.zip"})
	app.filerFileUnzip(c)
	filerStatus(t, w, http.StatusInternalServerError, "无法解压文件")
}
