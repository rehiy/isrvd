package compose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/compose"
	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

func newHistoryService(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf(`schema:
  version: 2
server:
  rootDirectory: %q
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`, dir)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ISRVD_CONFIG", configPath)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("API-Version", "1.51")
		switch {
		case r.URL.Path == "/_ping":
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, "/info"):
			_, _ = w.Write([]byte(`{"ID":"daemon"}`))
		case strings.Contains(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(engine.Close)
	root := filepath.Join(dir, "compose-root")
	client, err := docker.NewDockerService(&docker.DockerConfig{
		Host: strings.Replace(engine.URL, "http://", "tcp://", 1), ContainerRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	svc, err := NewService(client, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return svc, root
}

func TestHistoryAppendListInspectAndOpen(t *testing.T) {
	svc, root := newHistoryService(t)
	const name = "demo"
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(root, name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := svc.historyBegin(context.Background(), "docker", name, nil); err == nil {
		t.Fatal("empty snapshot accepted")
	}
	detail := &ConfigDetail{Content: "name: demo\nservices:\n  web:\n    image: nginx:1\n", EnvContent: "KEY=one\n", ProjectName: name, Source: "file"}
	if err := svc.historyBegin(context.Background(), "docker", name, detail); err != nil {
		t.Fatalf("historyBegin: %v", err)
	}
	// 相同内容不重复保存快照
	if err := svc.historyBegin(context.Background(), "docker", name, detail); err != nil {
		t.Fatal(err)
	}
	records, err := svc.historyList(context.Background(), "docker", name)
	if err != nil || len(records) != 1 || !records[0].HasSnapshot {
		t.Fatalf("historyList = %+v, %v", records, err)
	}
	id := records[0].ID
	if listed, err := svc.HistoryList(ctx, "docker", "alias"); err != nil || len(listed) != 0 {
		t.Fatalf("alias history = %+v, %v", listed, err)
	}
	public, err := svc.HistoryList(ctx, "docker", name)
	if err != nil || len(public) != 1 || public[0].Snapshot != "" || public[0].Action != "snapshot" {
		t.Fatalf("HistoryList = %+v, %v", public, err)
	}
	opened, err := svc.HistoryInspect(ctx, "docker", name, id)
	if err != nil || opened == nil || opened.Content != detail.Content || opened.EnvContent != detail.EnvContent {
		t.Fatalf("HistoryInspect = %+v, %v", opened, err)
	}
	if _, err := svc.HistoryInspect(ctx, "docker", name, "missing"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing history = %v", err)
	}
	if _, err := svc.HistoryList(ctx, "", "../escape"); err == nil {
		t.Fatal("invalid project name accepted")
	}
	if _, err := svc.HistoryList(ctx, "unknown", name); err == nil {
		t.Fatal("unknown target accepted")
	}
	if _, err := svc.HistoryInspect(ctx, "unknown", name, id); err == nil {
		t.Fatal("unknown target accepted by inspect")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.HistoryList(cancelled, "docker", name); err == nil {
		t.Fatal("canceled history list accepted")
	}
	if _, err := svc.HistoryInspect(cancelled, "docker", name, id); err == nil {
		t.Fatal("canceled history inspect accepted")
	}
	// 破坏密文、无效 base64 与格式错误
	if _, err := historyOpen("docker", name, HistoryRecord{ID: id, Snapshot: "!!!"}); err == nil || !strings.Contains(err.Error(), "格式错误") {
		t.Fatalf("invalid base64 = %v", err)
	}
	if _, err := historyOpen("docker", name, HistoryRecord{ID: id, Snapshot: "YmFk"}); err == nil || !strings.Contains(err.Error(), "解密失败") {
		t.Fatalf("invalid cipher = %v", err)
	}
	if _, err := historyOpen("docker", "other", records[0]); err == nil {
		t.Fatal("wrong history key accepted")
	}
	if key := historyKey("docker", name); key == historyKey("swarm", name) || !strings.HasSuffix(key, ".yml") {
		t.Fatalf("historyKey = %q", key)
	}
	if !strings.Contains(historyVersionFile("docker", "abc"), "compose.docker-abc") {
		t.Fatal("version file name mismatch")
	}
	// 大快照拒绝
	large := &ConfigDetail{Content: strings.Repeat("x", historySnapshotBytes+1)}
	if err := svc.historyAppend(context.Background(), "docker", name, "snapshot", true, large); err == nil || !strings.Contains(err.Error(), "512 KiB") {
		t.Fatalf("large snapshot = %v", err)
	}
	// 裁剪到上限
	for i := 0; i < historyLimit+5; i++ {
		record := &ConfigDetail{Content: fmt.Sprintf("name: demo\n# %d\n", i)}
		if err := svc.historyAppend(context.Background(), "docker", name, "deploy", true, record); err != nil {
			t.Fatal(err)
		}
	}
	records, err = svc.historyList(context.Background(), "docker", name)
	if err != nil || len(records) > historyLimit {
		t.Fatalf("history limit = %d, %v", len(records), err)
	}
}

func TestHistoryStoreValidationAndMigration(t *testing.T) {
	svc, root := newHistoryService(t)
	if _, _, err := svc.historyStore(context.Background(), "unknown", "demo"); err == nil {
		t.Fatal("unknown target accepted")
	}
	if _, _, err := svc.historyStore(context.Background(), "docker", "../escape"); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, _, err := (&Service{}).historyStore(context.Background(), "docker", "demo"); err == nil || !strings.Contains(err.Error(), "容器数据根目录") {
		t.Fatalf("missing root = %v", err)
	}
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	// 符号链接路径拒绝
	link := filepath.Join(dir, ".isrvd-history-docker.yml")
	if err := os.Symlink(filepath.Join(root, "target.yml"), link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.historyStore(context.Background(), "docker", "demo"); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("symlink history = %v", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	// 旧版集中式存储迁移
	legacy, err := config.OpenData[[]HistoryRecord](historyKey("docker", "demo"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	legacyData := []HistoryRecord{{ID: "legacy-1", Time: time.Now(), Action: "deploy", Success: true}}
	if err := legacy.Set(context.Background(), legacyData); err != nil {
		t.Fatal(err)
	}
	// 运行期读取不再导入旧历史，启动阶段统一迁移。
	if _, records, err := svc.historyStore(context.Background(), "docker", "demo"); err != nil || len(records) != 0 {
		t.Fatal("运行期迁移了旧历史")
	}
	file := os.Getenv("ISRVD_CONFIG")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	legacyConfig := strings.Replace(string(data), fmt.Sprintf("version: %d", config.SchemaVersion), "version: 2", 1)
	legacyConfig += fmt.Sprintf("docker:\n  containerRoot: %q\n", root)
	if err := os.WriteFile(file, []byte(legacyConfig), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	store, records, err := svc.historyStore(context.Background(), "docker", "demo")
	if err != nil || store == nil || len(records) != 1 || records[0].ID != "legacy-1" {
		t.Fatalf("legacy migration = %+v, %v", records, err)
	}
	if _, _, err := svc.historyVersionStore(context.Background(), "docker", "demo", "bad/id"); err == nil {
		t.Fatal("invalid version id accepted")
	}
	if _, _, err := svc.historyVersionStore(context.Background(), "docker", "demo", "legacy-1"); err != nil {
		t.Fatalf("historyVersionStore: %v", err)
	}
	// 版本文件读取一致性检查
	versionStore, _, err := svc.historyVersionStore(context.Background(), "docker", "demo", "legacy-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := versionStore.Set(context.Background(), &HistoryRecord{ID: "other", Snapshot: "encrypted"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.historyVersionStore(context.Background(), "docker", "demo", "legacy-1"); err == nil || !strings.Contains(err.Error(), "ID 不匹配") {
		t.Fatalf("mismatched version = %v", err)
	}
}

func TestHistoryProjectNameAndFinish(t *testing.T) {
	svc, root := newHistoryService(t)
	ctx := context.Background()
	if _, err := svc.historyProjectName(ctx, "unknown", "demo"); err == nil {
		t.Fatal("unknown target accepted")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.historyProjectName(cancelled, "docker", "demo"); err == nil {
		t.Fatal("canceled context accepted")
	}
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte("name: demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.historyProjectName(ctx, "docker", "demo"); err != nil || got != "demo" {
		t.Fatalf("docker project name = %q, %v", got, err)
	}
	if _, err := svc.historyProjectName(ctx, "swarm", "demo"); err == nil || !strings.Contains(err.Error(), "Swarm 不可用") {
		t.Fatalf("swarm without client = %v", err)
	}
	// 失败部署不采集快照，成功部署采集失败时仅记录元数据
	svc.historyFinish(ctx, "docker", "demo", "deploy", false)
	svc.historyFinish(ctx, "swarm", "demo", "deploy", false)
	records, err := svc.historyList(context.Background(), "docker", "demo")
	if err != nil || len(records) != 1 || records[0].Action != "deploy" || records[0].Success || records[0].HasSnapshot {
		t.Fatalf("failure history = %+v, %v", records, err)
	}
	svc.historyFinish(ctx, "docker", "demo", "deploy", true)
	records, err = svc.historyList(context.Background(), "docker", "demo")
	if err != nil || len(records) != 2 {
		t.Fatalf("successful history = %+v, %v", records, err)
	}
}

func TestComposeServiceHelpersAndPreview(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		req  RedeployRequest
		want string
	}{
		{RedeployRequest{ServiceName: "web"}, "image 不能为空"},
		{RedeployRequest{ServiceName: "web", Image: "nginx", Content: new("x")}, "不能同时提交 content"},
		{RedeployRequest{ServiceName: "web", Image: "nginx", EnvContent: new("")}, "不能同时提交 envContent"},
		{RedeployRequest{Content: new("")}, "不能为空字符串"},
		{RedeployRequest{}, "至少需提交一项"},
	} {
		if err := tt.req.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("Validate(%+v) = %v", tt.req, err)
		}
	}
	if err := (RedeployRequest{Content: new("name: demo\n")}).Validate(); err != nil {
		t.Fatalf("valid request = %v", err)
	}
	if cleanup, cancel := cleanupContext(ctx); cleanup == nil || cancel == nil {
		t.Fatal("cleanupContext returned nil")
	} else if _, ok := cleanup.Deadline(); !ok {
		t.Fatal("cleanup context has no deadline")
	} else {
		cancel()
	}
	if err := compose.ProjectNameValidate("../escape"); err == nil {
		t.Fatal("invalid project name accepted")
	}
	if err := compose.ProjectNameValidate("demo"); err != nil {
		t.Fatal(err)
	}
	if (&Service{}).CheckAvailability(ctx) {
		t.Fatal("nil docker reported as available")
	}
	locked := new(Service)
	if err := locked.beginDeployment(ctx); err != nil {
		t.Fatalf("beginDeployment: %v", err)
	}
	if err := locked.beginDeployment(ctx); err == nil || !strings.Contains(err.Error(), "正在执行") {
		t.Fatalf("deployment lock = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := new(Service).beginDeployment(cancelled); err == nil {
		t.Fatal("canceled deployment accepted")
	}
	svc, _ := newHistoryService(t)
	if !svc.CheckAvailability(ctx) {
		t.Fatal("fake docker reported as unavailable")
	}
	dir := t.TempDir()
	content := "name: demo\nservices:\n  web:\n    image: nginx:1\n"
	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, compose.EnvFileName), []byte("KEY=one\n"), 0644); err != nil {
		t.Fatal(err)
	}
	detail, err := inspectComposeConfig(dir, "demo", false, func(string) (string, error) { return "runtime", nil })
	if err != nil || detail.Content != content || detail.Source != "file" || detail.FileModTime == 0 || detail.EnvContent != "KEY=one\n" || !detail.envExists {
		t.Fatalf("inspectComposeConfig = %+v, %v", detail, err)
	}
	runtimeDetail, err := inspectComposeConfig(dir, "demo", true, func(string) (string, error) { return "runtime", nil })
	if err != nil || runtimeDetail.Source != "runtime" || runtimeDetail.Content != "runtime" {
		t.Fatalf("runtime inspect = %+v, %v", runtimeDetail, err)
	}
	if _, err := inspectComposeConfig(dir, "demo", true, func(string) (string, error) { return "", errors.New("runtime failed") }); err == nil {
		t.Fatal("runtime error ignored")
	}
	if composeFileModTime(filepath.Join(dir, "missing")) != 0 || composeFileModTime(dir) != 0 {
		t.Fatal("composeFileModTime mismatch")
	}
	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if e1, e2 := detail.restore(dir); e1 != nil || e2 != nil {
		t.Fatalf("restore = %v, %v", e1, e2)
	}
	data, err := os.ReadFile(filepath.Join(dir, compose.ComposeFileName))
	if err != nil || string(data) != content {
		t.Fatalf("restored content = %q, %v", data, err)
	}
	runtimeDetail.envExists = false
	if _, err := runtimeDetail.restore(dir); err != nil {
		t.Fatalf("runtime restore: %v", err)
	}
	if got := rollbackResult(ctx, "容器", nil); !strings.Contains(got, "回滚成功") {
		t.Fatalf("rollbackResult = %q", got)
	}
	if got := rollbackResult(ctx, "容器", errors.New("failed")); !strings.Contains(got, "回滚失败") {
		t.Fatalf("rollbackResult error = %q", got)
	}
	if got := wrapRedeployError(ctx, errors.New("deploy failed"), "a", "b"); !strings.Contains(got.Error(), "deploy failed") || !strings.Contains(got.Error(), "回滚") {
		t.Fatalf("wrapRedeployError = %v", got)
	}
}

func TestHistoryRecordJSONContract(t *testing.T) {
	record := HistoryRecord{ID: "id", Time: time.Unix(100, 0), Action: "deploy", Success: true, Snapshot: "secret", HasSnapshot: true}
	data, err := json.Marshal(record)
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatalf("snapshot leaked into JSON: %q, %v", data, err)
	}
}
