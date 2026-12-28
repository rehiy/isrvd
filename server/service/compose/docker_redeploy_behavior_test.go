package compose

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"isrvd/pkgs/compose"
)

const dockerRedeployContent = "name: demo\nservices:\n  web:\n    image: nginx:1\n"

func prepareDockerProject(t *testing.T, root, content string) string {
	t.Helper()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, compose.ComposeFileName)
}

func TestDockerRedeployFullFlow(t *testing.T) {
	svc, root, fake := newComposeEngineService(t)
	ctx := t.Context()
	composeFile := prepareDockerProject(t, root, dockerRedeployContent)
	fake.set("POST", "/containers/create", `{"Id":"cid1"}`, 0)

	result, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")})
	if err != nil || result.ProjectName != "demo" || len(result.Items) != 1 {
		t.Fatalf("redeploy = %+v (%v)", result, err)
	}
	data, err := os.ReadFile(composeFile)
	if err != nil || string(data) != dockerRedeployContent {
		t.Fatalf("compose file = %q (%v)", data, err)
	}
	calls := strings.Join(fake.calls(), ",")
	for _, want := range []string{"POST /containers/create", "POST /containers/cid1/start"} {
		if !strings.Contains(calls, want) {
			t.Fatalf("missing call %q in %s", want, calls)
		}
	}

	// Content replacement, image-only update and forcePull all follow the same recreate path.
	unchanged := dockerRedeployContent
	changed := strings.Replace(dockerRedeployContent, "nginx:1", "nginx:2", 1)
	for _, req := range []RedeployRequest{
		{Content: &unchanged},
		{ServiceName: "web", Image: "nginx:3"},
		{Content: &changed, ForcePull: true},
	} {
		if _, err := svc.DockerRedeploy(ctx, "demo", req); err != nil {
			t.Fatalf("redeploy %+v: %v", req, err)
		}
	}
	if got, _ := os.ReadFile(composeFile); string(got) != changed {
		t.Fatalf("compose file after content update = %q", got)
	}
}

func TestDockerRedeployValidationAndFailures(t *testing.T) {
	svc, root, fake := newComposeEngineService(t)
	ctx := t.Context()
	fake.set("POST", "/containers/create", `{"Id":"cid1"}`, 0)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.DockerRedeploy(canceled, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil {
		t.Fatal("canceled context should stop redeploy")
	}
	if _, err := svc.DockerRedeploy(ctx, "Bad Name", RedeployRequest{EnvContent: new("A=B")}); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{}); err == nil || !strings.Contains(err.Error(), "至少需提交一项") {
		t.Fatalf("invalid request = %v", err)
	}

	prepareDockerProject(t, root, dockerRedeployContent)
	other := strings.Replace(dockerRedeployContent, "name: demo", "name: other", 1)
	if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{Content: &other}); err == nil || !strings.Contains(err.Error(), "项目名必须为 demo") {
		t.Fatalf("mismatched project = %v", err)
	}
	badSpec := "name: demo\nservices:\n  web:\n    build: .\n"
	badSpecContent := badSpec
	if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{Content: &badSpecContent}); err == nil || !strings.Contains(err.Error(), "预检失败") {
		t.Fatalf("invalid spec = %v", err)
	}

	for _, tt := range []struct {
		name   string
		method string
		path   string
		want   string
	}{
		{name: "container list", method: "GET", path: "/containers/json", want: "list failed"},
		{name: "network inspect", method: "GET", path: "/networks/demo_default", want: "检查网络"},
		{name: "container create", method: "POST", path: "/containers/create", want: "回滚"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake.failWith(tt.method, tt.path, tt.want)
			defer fake.clear(tt.method, tt.path)
			if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}

	// A failing image pull is reported before any destructive action.
	fake.failWith("GET", "/images/nginx:1/json", "image missing")
	fake.failWith("POST", "/images/create", "pull failed")
	if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil || !strings.Contains(err.Error(), "拉取失败") {
		t.Fatalf("image pull failure = %v", err)
	}
	fake.clear("GET", "/images/nginx:1/json")
	fake.clear("POST", "/images/create")

	// An occupied container name must be rejected before any destructive action.
	fake.set("GET", "/containers/web/json", inspectJSON(t, sampleInspect("cid-old", "demo-web-1", "demo")), 0)
	if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("occupied name = %v", err)
	}
	fake.set("GET", "/containers/web/json", `{"message":"No such container"}`, 404)
}

func TestDockerDeployValidatesWithAttachmentEnv(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	fake.set("POST", "/containers/create", `{"Id":"cid1"}`, 0)
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	env, err := writer.Create(compose.EnvFileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Write([]byte("ISRVD_TEST_NETWORK_INTERFACE=\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	content := dockerRedeployContent + "    networks:\n      default:\n        interface_name: ${ISRVD_TEST_NETWORK_INTERFACE-eth1}\n"
	if _, err := svc.DockerDeploy(t.Context(), DeployRequest{Content: content, InitFile: &archive}); err != nil {
		t.Fatal(err)
	}
}

func TestDockerNetworkPreflightBeforeSideEffects(t *testing.T) {
	svc, root, fake := newComposeEngineService(t)
	ctx := t.Context()
	cases := []struct{ yaml, want string }{
		{"    networks: [first, second]\nnetworks: {first: {}, second: {}}\n", "仅支持连接一个网络"},
		{"    networks: {default: {aliases: [extra]}}\nnetworks: {default: {name: bridge, external: true}}\n", "aliases"},
		{"networks: {default: {ipam: {config: [{subnet: 192.0.2.0/24}]}}}\n", "ipam"},
		{"    networks: {default: {ipv4_address: '192.0.2.2'}}\n", "ipv4_address"},
		{"    networks: {default: {ipv6_address: '2001:db8::2'}}\n", "ipv6_address"},
	}
	for _, tc := range cases {
		content := dockerRedeployContent + tc.yaml
		if _, err := svc.DockerDeploy(ctx, DeployRequest{Content: content, ForcePull: true}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("deploy preflight = %v, want %q", err, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "demo")); !os.IsNotExist(err) {
		t.Fatalf("failed deployment left an installation directory: %v", err)
	}
	path := prepareDockerProject(t, root, dockerRedeployContent)
	for _, tc := range cases {
		content := dockerRedeployContent + tc.yaml
		req := RedeployRequest{Content: &content, EnvContent: new("A=B"), ForcePull: true}
		if _, err := svc.DockerRedeploy(ctx, "demo", req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("redeploy preflight = %v, want %q", err, tc.want)
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != dockerRedeployContent {
		t.Fatalf("redeploy preflight changed Compose file: %q (%v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), compose.EnvFileName)); !os.IsNotExist(err) {
		t.Fatalf("redeploy preflight touched .env: %v", err)
	}
	if calls := fake.calls(); len(calls) != 0 {
		t.Fatalf("network preflight unexpectedly called Docker: %v", calls)
	}
}

func TestComposeServiceMiscHelpers(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	ctx := t.Context()
	if err := ProjectNameValidate("demo"); err != nil {
		t.Fatalf("valid project name = %v", err)
	}
	if err := ProjectNameValidate("Bad Name"); err == nil {
		t.Fatal("invalid project name accepted")
	}
	project := swarmTestProject(t, dockerRedeployContent)
	if err := svc.imagesEnsure(ctx, project, false); err != nil {
		t.Fatalf("imagesEnsure = %v", err)
	}
	fake.failWith("GET", "/images/nginx:1/json", "image missing")
	fake.failWith("POST", "/images/create", "pull failed")
	if err := svc.imagesEnsure(ctx, project, false); err == nil || !strings.Contains(err.Error(), "拉取失败") {
		t.Fatalf("imagesEnsure failure = %v", err)
	}
	noImage := &types.Project{Name: "demo", Services: types.Services{"web": {Name: "web"}}}
	if err := svc.imagesEnsure(ctx, noImage, false); err != nil {
		t.Fatalf("imagesEnsure without image = %v", err)
	}
}

func TestDockerDeployBranches(t *testing.T) {
	ctx := t.Context()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := (&Service{}).DockerDeploy(canceled, DeployRequest{Content: dockerRedeployContent}); err == nil {
		t.Fatal("canceled context should stop deploy")
	}
	svc, root, fake := newComposeEngineService(t)
	fake.set("POST", "/containers/create", `{"Id":"cid1"}`, 0)

	result, err := svc.DockerDeploy(ctx, DeployRequest{Content: dockerRedeployContent})
	if err != nil || result.ProjectName != "demo" || len(result.Items) != 1 {
		t.Fatalf("deploy = %+v (%v)", result, err)
	}
	if _, err := os.Stat(filepath.Join(root, "demo", compose.ComposeFileName)); err != nil {
		t.Fatalf("compose file missing: %v", err)
	}
	if _, err := svc.DockerDeploy(ctx, DeployRequest{Content: dockerRedeployContent}); err == nil {
		t.Fatal("duplicate project should fail")
	}
	if err := os.RemoveAll(filepath.Join(root, "demo")); err != nil {
		t.Fatal(err)
	}

	bad := "name: bad\nservices:\n  web:\n    build: .\n"
	if _, err := svc.DockerDeploy(ctx, DeployRequest{Content: bad}); err == nil || !strings.Contains(err.Error(), "预检失败") {
		t.Fatalf("invalid spec = %v", err)
	}
	for _, tt := range []struct {
		name   string
		setup  func()
		clear  func()
		method string
		path   string
		want   string
	}{
		{name: "occupied name", setup: func() {
			fake.set("GET", "/containers/web/json", inspectJSON(t, sampleInspect("cid-old", "web", "demo")), 0)
		}, clear: func() { fake.set("GET", "/containers/web/json", `{"message":"No such container"}`, 404) }, want: "已被占用"},
		{name: "image pull", setup: func() {
			fake.failWith("GET", "/images/nginx:1/json", "image missing")
			fake.failWith("POST", "/images/create", "pull failed")
		}, clear: func() {
			fake.clear("GET", "/images/nginx:1/json")
			fake.clear("POST", "/images/create")
		}, want: "拉取失败"},
		{name: "network inspect", setup: func() { fake.failWith("GET", "/networks/demo_default", "network failed") }, clear: func() { fake.clear("GET", "/networks/demo_default") }, want: "检查网络"},
		{name: "container create", setup: func() { fake.failWith("POST", "/containers/create", "create failed") }, clear: func() { fake.clear("POST", "/containers/create") }, want: "创建容器"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.setup()
			defer tt.clear()
			if _, err := svc.DockerDeploy(ctx, DeployRequest{Content: dockerRedeployContent}); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if _, err := os.Stat(filepath.Join(root, "demo", compose.ComposeFileName)); err == nil {
				t.Fatal("failed deploy left a compose file behind")
			}
		})
	}
}

func TestDockerProjectNameBranches(t *testing.T) {
	svc, root, fake := newComposeEngineService(t)
	ctx := t.Context()
	if got := svc.dockerProjectName(ctx, "absent", root); got != "absent" {
		t.Fatalf("fallback name = %q", got)
	}
	prepareDockerProject(t, root, dockerRedeployContent)
	if got := svc.dockerProjectName(ctx, "demo", root); got != "demo" {
		t.Fatalf("file name = %q", got)
	}
	fake.set("GET", "/containers/json", "["+inspectJSON(t, sampleInspect("cid1", "web", "demo"))+"]", 0)
	if got := svc.dockerProjectName(ctx, "demo", root); got != "demo" {
		t.Fatalf("label-list name = %q", got)
	}
	fake.set("GET", "/containers/json", `[]`, 0)
	fake.set("GET", "/containers/web/json", inspectJSON(t, sampleInspect("cid2", "web", "demo")), 0)
	if got := svc.dockerProjectName(ctx, "web", root); got != "demo" {
		t.Fatalf("label-inspect name = %q", got)
	}
	fake.set("GET", "/containers/web/json", inspectJSON(t, sampleInspect("cid2", "web", "bad name!")), 0)
	if got := svc.dockerProjectName(ctx, "web", root); got != "web" {
		t.Fatalf("invalid label name = %q", got)
	}
	fake.set("GET", "/containers/web/json", inspectJSON(t, sampleInspect("cid2", "other", "demo")), 0)
	if got := svc.dockerProjectName(ctx, "web", root); got != "web" {
		t.Fatalf("mismatched container name = %q", got)
	}
	fake.set("GET", "/containers/web/json", `{"Id":"cid2","Name":"/web","Config":null}`, 0)
	if got := svc.dockerProjectName(ctx, "web", root); got != "web" {
		t.Fatalf("missing inspect config = %q", got)
	}
}
