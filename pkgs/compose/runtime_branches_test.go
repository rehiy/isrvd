package compose

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func expectComposeError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestComposeRuntimeFilesystemFailures(t *testing.T) {
	root := t.TempDir()
	plain := filepath.Join(root, "plain")
	if err := os.WriteFile(plain, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	expectComposeError(t, EnvSave(plain, "A=1"), "创建环境文件目录失败")
	expectComposeError(t, EnvEnsure(plain), "创建环境文件目录失败")
	expectComposeError(t, ProjectSave("content", plain), "创建安装目录失败")

	if err := EnvSave("", "A=1"); err != nil {
		t.Fatalf("EnvSave without directory = %v", err)
	}
	if err := EnvEnsure(""); err != nil {
		t.Fatalf("EnvEnsure without directory = %v", err)
	}
	if state, err := EnvStateRead(""); err != nil || state.Exists || state.Content != "" {
		t.Fatalf("EnvStateRead without directory = %+v (%v)", state, err)
	}
	if err := EnvStateRestore("", EnvState{Exists: true, Content: "ignored"}); err != nil {
		t.Fatalf("EnvStateRestore without directory = %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 || entries[0].Name() != "plain" {
		t.Fatalf("empty installDir side effects = %v (%v)", entries, err)
	}

	blocked := t.TempDir()
	if err := os.Mkdir(filepath.Join(blocked, ComposeFileName), 0755); err != nil {
		t.Fatal(err)
	}
	expectComposeError(t, ProjectSave("content", blocked), "写入 compose 文件失败")

	dotEnvDir := t.TempDir()
	envPath := filepath.Join(dotEnvDir, EnvFileName)
	if err := os.Mkdir(envPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envPath, "child"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnvStateRead(dotEnvDir); err == nil || !strings.Contains(err.Error(), "读取 .env 失败") {
		t.Fatalf("EnvStateRead on directory = %v", err)
	}
	expectComposeError(t, EnvStateRestore(dotEnvDir, EnvState{}), "恢复 .env 缺失状态失败")

	empty := t.TempDir()
	if state, err := EnvStateRead(empty); err != nil || state.Exists {
		t.Fatalf("EnvStateRead on missing .env = %+v (%v)", state, err)
	}
	if _, err := ServiceImageUpdate(t.Context(), "proj", "services: [", "web", "image", empty); err == nil {
		t.Fatal("invalid compose content accepted")
	}

	// 用合法 ZIP 排除解压失败，TMPDIR 指向不存在的目录可精确注入临时文件创建失败。
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create("ok.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", filepath.Join(root, "missing-tmp"))
	cleanup, err := ExtractInitArchive(t.Context(), empty, bytes.NewReader(archive.Bytes()), InitArchiveMaxBytes)
	if !errors.Is(err, os.ErrNotExist) || cleanup != nil {
		t.Fatalf("archive staging = %v, cleanup returned = %v", err, cleanup != nil)
	}
}
