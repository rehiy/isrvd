package compose

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"isrvd/pkgs/compose"
)

func TestInspectComposeConfigBranches(t *testing.T) {
	dir := t.TempDir()
	if _, err := inspectComposeConfig(dir, "demo", true, func([]compose.EnvSource) (string, error) {
		return "", errors.New("runtime failure")
	}); err == nil || !strings.Contains(err.Error(), "runtime failure") {
		t.Fatalf("runtime failure = %v", err)
	}
	detail, err := inspectComposeConfig(dir, "demo", true, func([]compose.EnvSource) (string, error) {
		return "name: demo\n", nil
	})
	if err != nil || detail.Source != "runtime" || detail.Content != "name: demo\n" {
		t.Fatalf("runtime detail = %+v (%v)", detail, err)
	}
	if err := os.Mkdir(filepath.Join(dir, compose.ComposeFileName), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectComposeConfig(dir, "demo", false, func([]compose.EnvSource) (string, error) { return "", nil }); err == nil || !strings.Contains(err.Error(), "读取 compose 文件失败") {
		t.Fatalf("directory as compose file = %v", err)
	}
	if err := os.Remove(filepath.Join(dir, compose.ComposeFileName)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte("name: demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	detail, err = inspectComposeConfig(dir, "demo", false, nil)
	if err != nil || detail.Source != "file" || detail.FileModTime == 0 {
		t.Fatalf("file detail = %+v (%v)", detail, err)
	}
	if got := composeFileModTime(filepath.Join(dir, "missing.yml")); got != 0 {
		t.Fatalf("missing file modtime = %d", got)
	}
}

func TestConfigDetailRestoreBranches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, compose.ComposeFileName)
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	composeErr, _ := (&ConfigDetail{Source: "file", Content: "name: demo\n"}).restore(dir)
	if composeErr == nil {
		t.Fatal("writing a directory as compose file should fail")
	}
	if err := os.WriteFile(filepath.Join(path, "entry"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	composeErr, _ = (&ConfigDetail{Source: "runtime"}).restore(dir)
	if composeErr == nil {
		t.Fatal("removing a non-empty directory should fail")
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	composeErr, envErr := (&ConfigDetail{Source: "runtime"}).restore(dir)
	if composeErr != nil || envErr != nil {
		t.Fatalf("restore without files = %v, %v", composeErr, envErr)
	}
	if err := os.Mkdir(filepath.Join(dir, compose.EnvFileName), 0755); err != nil {
		t.Fatal(err)
	}
	_, envErr = (&ConfigDetail{Source: "file", Content: "name: demo\n", envExists: true, EnvContent: "A=B"}).restore(dir)
	_ = envErr
}

func TestResolveRedeployContentBranches(t *testing.T) {
	s := &Service{}
	ctx := context.Background()
	dir := t.TempDir()
	for _, tt := range []struct {
		name       string
		oldContent string
		req        RedeployRequest
		want       string
	}{
		{name: "service without project name", oldContent: "services:\n  app:\n    image: alpine\n", req: RedeployRequest{ServiceName: "app", Image: "nginx"}, want: "非空 name"},
		{name: "content without project name", oldContent: dockerRedeployContent, req: RedeployRequest{Content: new("services:\n  app:\n    image: alpine\n")}, want: "非空 name"},
		{name: "invalid content", oldContent: dockerRedeployContent, req: RedeployRequest{Content: new("name: [")}, want: ""},
		{name: "no services", oldContent: dockerRedeployContent, req: RedeployRequest{Content: new("name: demo\nservices: {}\n")}, want: "没有定义服务"},
		{name: "unknown service", oldContent: dockerRedeployContent, req: RedeployRequest{ServiceName: "missing", Image: "nginx"}, want: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := s.resolveRedeployContent(ctx, "demo", dir, tt.oldContent, tt.req)
			if err == nil || (tt.want != "" && !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
	content, project, err := s.resolveRedeployContent(ctx, "demo", dir, dockerRedeployContent, RedeployRequest{EnvContent: new("A=B")})
	if err != nil || content != dockerRedeployContent || project.Name != "demo" {
		t.Fatalf("valid resolution = %q %+v (%v)", content, project, err)
	}
	if got := withGeneratedHeader("content"); got != generatedHeader+"content" {
		t.Fatalf("generated header = %q", got)
	}
	if got := rollbackResult(ctx, "容器", nil); !strings.Contains(got, "回滚成功") {
		t.Fatalf("success rollback = %q", got)
	}
	if got := rollbackResult(ctx, "容器", errors.New("boom")); !strings.Contains(got, "boom") {
		t.Fatalf("failed rollback = %q", got)
	}
	if got := wrapRedeployError(ctx, errors.New("outer"), "a", "b"); !strings.Contains(got.Error(), "a") || !strings.Contains(got.Error(), "b") {
		t.Fatalf("wrapped error = %q", got.Error())
	}
}

func TestInspectComposeConfigPassesEnvSources(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, compose.EnvFileName), []byte("KEY=one\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var got []compose.EnvSource
	if _, err := inspectComposeConfig(dir, "demo", true, func(files []compose.EnvSource) (string, error) {
		got = files
		return "name: demo\n", nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != compose.EnvFileName || got[0].Content != "KEY=one\n" {
		t.Fatalf("env sources = %+v", got)
	}

	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte("name: demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectComposeConfig(dir, "demo", false, func([]compose.EnvSource) (string, error) {
		t.Fatal("runtime callback invoked for file source")
		return "", nil
	}); err != nil {
		t.Fatal(err)
	}
}
