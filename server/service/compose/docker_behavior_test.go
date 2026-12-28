package compose

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"

	"isrvd/pkgs/compose"
	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

type composeEngine struct {
	mu       sync.Mutex
	replies  map[string]string
	statuses map[string]int
	fail     map[string]string
	requests []string
	bodies   map[string]string
}

func (f *composeEngine) set(method, path, body string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[method+" "+path] = body
	if status != 0 {
		f.statuses[method+" "+path] = status
	}
}

func (f *composeEngine) failWith(method, path, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[method+" "+path] = message
}

func (f *composeEngine) clear(method, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.fail, method+" "+path)
}

func (f *composeEngine) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.requests...)
}

func (f *composeEngine) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			path = path[i+1:]
		}
	}
	if path == "/_ping" {
		w.Header().Set("API-Version", "1.51")
		w.WriteHeader(http.StatusOK)
		return
	}
	key := r.Method + " " + path
	var requestBody []byte
	if key == "POST /containers/create" {
		requestBody, _ = io.ReadAll(r.Body)
	}
	f.mu.Lock()
	f.requests = append(f.requests, key)
	if len(requestBody) > 0 {
		if f.bodies == nil {
			f.bodies = map[string]string{}
		}
		f.bodies[key] = string(requestBody)
	}
	message, failing := f.fail[key]
	body, ok := f.replies[key]
	status := f.statuses[key]
	f.mu.Unlock()
	if failing {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"`+message+`"}`)
		return
	}
	if status == 0 {
		status = http.StatusOK
	}
	if !ok {
		switch {
		case strings.HasSuffix(path, "/containers/json") || path == "/containers/json":
			body = `[]`
		case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json") && r.Method == http.MethodGet:
			status, body = http.StatusNotFound, `{"message":"No such container"}`
		case strings.HasPrefix(path, "/networks/") && r.Method == http.MethodGet:
			body = `{"Name":"net","Id":"net-id"}`
		case strings.HasPrefix(path, "/volumes/"):
			body = `{"Name":"vol","Labels":{"com.docker.volume.anonymous":""}}`
		case strings.HasPrefix(path, "/images/"):
			body = `{"Id":"sha256:image","Config":{}}`
		default:
			body = `{}`
		}
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func newComposeEngineService(t *testing.T) (*Service, string, *composeEngine) {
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
	f := &composeEngine{replies: map[string]string{}, statuses: map[string]int{}, fail: map[string]string{}}
	engine := httptest.NewServer(http.HandlerFunc(f.serveHTTP))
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
	return svc, root, f
}

func inspectJSON(t *testing.T, info container.InspectResponse) string {
	t.Helper()
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func sampleInspect(id, name, project string) container.InspectResponse {
	labels := map[string]string{}
	if project != "" {
		labels[compose.ComposeProjectLabel] = project
		labels[compose.ComposeServiceLabel] = "web"
		labels[compose.ComposeContainerNumberLabel] = "1"
	}
	return container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{
			ID: id, Name: "/" + name, Image: "sha256:image", Created: "2026-01-01T00:00:00Z",
			State: &container.State{Running: true}, HostConfig: &container.HostConfig{},
		},
		Config: &container.Config{Labels: labels, Image: "nginx:1"},
		Mounts: []container.MountPoint{},
	}
}

func TestDockerInspectSources(t *testing.T) {
	svc, root, fake := newComposeEngineService(t)
	ctx := context.Background()
	if _, err := svc.DockerInspect(ctx, "../escape", false); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, err := (&Service{}).DockerInspect(ctx, "demo", false); err == nil || !strings.Contains(err.Error(), "容器数据根目录") {
		t.Fatalf("missing root = %v", err)
	}
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	content := "name: demo\nservices:\n  web:\n    image: nginx:1\n"
	if err := os.WriteFile(filepath.Join(dir, compose.ComposeFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if detail, err := svc.DockerInspect(ctx, "demo", false); err != nil || detail.Content != content || detail.Source != "file" || detail.ProjectName != "demo" {
		t.Fatalf("file inspect = %+v, %v", detail, err)
	}
	// 强制运行态：带项目标签的容器列表；Swarm 任务的调度地址不写成固定 IP
	info := sampleInspect("c1", "demo-web-1", "demo")
	info.HostConfig.NetworkMode = "custom"
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"custom": {
			NetworkID: "local-id", IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "192.0.2.2"},
			IPAddress: "192.0.2.2", GlobalIPv6Address: "2001:db8::2",
		},
	}}
	task := sampleInspect("c3", "demo-worker-1", "demo")
	task.Config.Labels[compose.ComposeServiceLabel] = "worker"
	task.Config.Labels["com.docker.swarm.service.id"] = "service"
	task.HostConfig.NetworkMode = "overlay"
	task.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"overlay": {
			NetworkID: "swarm-id", IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "198.51.100.2"},
			IPAddress: "198.51.100.2", Aliases: []string{"worker-alias"},
		},
	}}
	fake.set(http.MethodGet, "/containers/json", `[{"Id":"c1","Names":["/demo-web-1"]},{"Id":"c3","Names":["/demo-worker-1"]}]`, 0)
	fake.set(http.MethodGet, "/containers/c1/json", inspectJSON(t, info), 0)
	fake.set(http.MethodGet, "/containers/c3/json", inspectJSON(t, task), 0)
	fake.set(http.MethodGet, "/images/sha256:image/json", `{"Id":"sha256:image","Config":{"Image":"nginx:1"}}`, 0)
	runtime, err := svc.DockerInspect(ctx, "demo", true)
	if err != nil || runtime == nil || !strings.HasPrefix(runtime.Content, generatedHeader) || runtime.Source != "runtime" {
		t.Fatalf("runtime inspect = %+v, %v", runtime, err)
	}
	if !strings.Contains(runtime.Content, "ipv4_address: 192.0.2.2") || !strings.Contains(runtime.Content, "worker-alias") ||
		strings.Contains(runtime.Content, "ipv6_address:") || strings.Contains(runtime.Content, "198.51.100.2") {
		t.Fatalf("unexpected runtime addresses:\n%s", runtime.Content)
	}
	// 单容器反推（无项目标签）
	standalone := sampleInspect("c2", "demo", "")
	standalone.HostConfig.NetworkMode = info.HostConfig.NetworkMode
	standalone.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"custom": info.NetworkSettings.Networks["custom"],
	}}
	fake.set(http.MethodGet, "/containers/json", `[]`, 0)
	fake.set(http.MethodGet, "/containers/demo/json", inspectJSON(t, standalone), 0)
	if detail, err := svc.DockerInspect(ctx, "demo", true); err != nil || detail.standaloneID != "c2" || !strings.Contains(detail.Content, "ipv4_address: 192.0.2.2") {
		t.Fatalf("standalone inspect = %+v, %v", detail, err)
	}
	if err := os.Remove(filepath.Join(dir, compose.ComposeFileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DockerRedeploy(ctx, "demo", RedeployRequest{ServiceName: "demo", Image: "nginx:2"}); err == nil || !strings.Contains(err.Error(), "ipv4_address") {
		t.Fatalf("redeploy from runtime should reject a fixed IP: %v", err)
	}
	if calls := strings.Join(fake.calls(), ","); strings.Contains(calls, "DELETE /containers/") || strings.Contains(calls, "POST /containers/create") {
		t.Fatalf("redeploy modified Docker resources despite the fixed IP: %s", calls)
	}
	fake.set(http.MethodGet, "/containers/demo/json", `{}`, http.StatusNotFound)
	if _, err := svc.DockerInspect(ctx, "demo", true); err == nil || !strings.Contains(err.Error(), "读取运行态失败") {
		t.Fatalf("missing runtime = %v", err)
	}
}

func TestDockerInspectOverlayAddresses(t *testing.T) {
	svc, root, fake := newComposeEngineService(t)
	ctx := t.Context()
	fake.set(http.MethodGet, "/networks/overlay-id", `{"Id":"overlay-id","Name":"ovnet","Driver":"overlay","Scope":"swarm","Attachable":true}`, 0)
	fake.set(http.MethodGet, "/containers/json", `[{"Id":"c1"},{"Id":"c2"}]`, 0)
	for id, suffix := range map[string]string{"c1": "2", "c2": "3"} {
		info := sampleInspect(id, "demo-"+id, "demo")
		info.Config.Labels[compose.ComposeServiceLabel] = id
		info.HostConfig.NetworkMode = "ovnet"
		ipv4, ipv6 := "192.0.2."+suffix, "2001:db8::"+suffix
		info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"ovnet": {
				NetworkID: "overlay-id", Aliases: []string{"demo-" + id, "alias-" + id},
				IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: ipv4, IPv6Address: ipv6},
				IPAddress:  ipv4, GlobalIPv6Address: ipv6,
			},
		}}
		fake.set(http.MethodGet, "/containers/"+id+"/json", inspectJSON(t, info), 0)
	}
	path := prepareDockerProject(t, root, dockerRedeployContent)
	detail, err := svc.DockerInspect(ctx, "demo", true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(detail.Content, "ipv4_address") || strings.Contains(detail.Content, "ipv6_address") ||
		!strings.Contains(detail.Content, "alias-c1") || !strings.Contains(detail.Content, "alias-c2") {
		t.Fatalf("unexpected overlay config:\n%s", detail.Content)
	}
	if calls := strings.Join(fake.calls(), ","); strings.Count(calls, "GET /networks/overlay-id") != 1 {
		t.Fatalf("expected one lookup for the shared network: %s", calls)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != dockerRedeployContent {
		t.Fatalf("runtime inspection changed compose.yml: %q, %v", data, err)
	}
	project, err := compose.ProjectLoadContent(ctx, detail.Content, root, "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dockerCreateSpecs(project); err != nil {
		t.Fatalf("overlay runtime config failed preflight: %v", err)
	}
}

func TestDockerInspectStandaloneMixedNetworks(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	ctx := t.Context()
	fake.set(http.MethodGet, "/networks/overlay-id", `{"Id":"overlay-id","Name":"ovnet","Driver":"overlay","Scope":"swarm","Attachable":true}`, 0)
	fake.set(http.MethodGet, "/networks/bridge-id", `{"Id":"bridge-id","Name":"lan","Driver":"bridge","Scope":"local"}`, 0)
	single := sampleInspect("c3", "solo", "")
	single.HostConfig.NetworkMode = "ovnet"
	ep := &network.EndpointSettings{NetworkID: "overlay-id", IPAddress: "192.0.2.3", IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "192.0.2.3"}}
	single.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"ovnet": ep,
		"lan":   {NetworkID: "bridge-id", IPAddress: "198.51.100.3", IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "198.51.100.3"}},
	}}
	inspect := func() string {
		t.Helper()
		fake.set(http.MethodGet, "/containers/solo/json", inspectJSON(t, single), 0)
		result, err := svc.DockerInspect(ctx, "solo", false)
		if err != nil {
			t.Fatal(err)
		}
		return result.Content
	}
	if content := inspect(); strings.Contains(content, "192.0.2.3") || !strings.Contains(content, "ovnet:") || !strings.Contains(content, "ipv4_address: 198.51.100.3") {
		t.Fatalf("unexpected mixed network config:\n%s", content)
	}
	ep.IPAddress = "192.0.2.4"
	if content := inspect(); !strings.Contains(content, "ipv4_address: 192.0.2.3") {
		t.Fatalf("address differing from runtime was dropped:\n%s", content)
	}
	single.State.Running = false
	ep.IPAddress = ""
	if content := inspect(); !strings.Contains(content, "ipv4_address: 192.0.2.3") {
		t.Fatalf("stopped container lost configured address:\n%s", content)
	}
	single.State.Running = true
	ep.IPAddress = "192.0.2.3"
	fake.failWith(http.MethodGet, "/networks/overlay-id", "network unavailable")
	if content := inspect(); !strings.Contains(content, "ipv4_address: 192.0.2.3") {
		t.Fatalf("unresolved network lost configured address:\n%s", content)
	}
}

func TestDockerRollbackPreservesOriginalEndpoint(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	old := sampleInspect("old-id", "web", "demo")
	old.HostConfig.NetworkMode = "overlay"
	old.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"overlay": {
			NetworkID: "swarm-id", IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "198.51.100.2"},
			IPAddress: "198.51.100.3", Aliases: []string{"old-alias"},
		},
	}}
	fake.set(http.MethodPost, "/containers/create", `{"Id":"restored-id"}`, 0)
	if err := svc.dockerRestore(t.Context(), []container.InspectResponse{old}); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	body := fake.bodies["POST /containers/create"]
	if !strings.Contains(body, `"IPv4Address":"198.51.100.2"`) || !strings.Contains(body, `"Aliases":["old-alias"]`) || strings.Contains(body, "198.51.100.3") {
		t.Fatalf("rollback did not use the original endpoint configuration: %s", body)
	}
}

func TestDockerNameChecksAndServiceCreation(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	ctx := context.Background()
	specs := []compose.DockerCreateSpec{{Name: "demo-web-1", Config: &container.Config{}, HostConfig: &container.HostConfig{}, NetworkingConfig: &network.NetworkingConfig{}}}
	if err := svc.dockerCheckNames(ctx, specs, nil); err != nil {
		t.Fatalf("name available: %v", err)
	}
	fake.set(http.MethodGet, "/containers/demo-web-1/json", `{"Id":"existing"}`, 0)
	if err := svc.dockerCheckNames(ctx, specs, nil); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("occupied name = %v", err)
	}
	fake.failWith(http.MethodGet, "/containers/demo-web-1/json", "inspect failed")
	if err := svc.dockerCheckNames(ctx, specs, nil); err == nil {
		t.Fatal("inspect error ignored")
	}
	if err := svc.dockerCheckNames(ctx, specs, []container.InspectResponse{sampleInspect("c1", "demo-web-1", "demo")}); err != nil {
		t.Fatalf("owned name = %v", err)
	}
	fake.set(http.MethodPost, "/containers/create", `{"Id":"new-container"}`, 0)
	items, err := svc.dockerServicesCreate(ctx, specs)
	if err != nil || len(items) != 1 || !strings.Contains(items[0], "demo-web-1") {
		t.Fatalf("dockerServicesCreate = %+v, %v", items, err)
	}
	fake.failWith(http.MethodPost, "/containers/create", "create failed")
	if _, err := svc.dockerServicesCreate(ctx, specs); err == nil || !strings.Contains(err.Error(), "创建容器") {
		t.Fatalf("create failure = %v", err)
	}
	fake.clear(http.MethodPost, "/containers/create")
	fake.failWith(http.MethodPost, "/containers/new-container/start", "start failed")
	if _, err := svc.dockerServicesCreate(ctx, specs); err == nil {
		t.Fatal("start failure ignored")
	}
	if calls := strings.Join(fake.calls(), ","); !strings.Contains(calls, "DELETE /containers/new-container") {
		t.Fatalf("created container was not cleaned up: %s", calls)
	}
}

func TestDockerPreviousContainersAndRollback(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	ctx := context.Background()
	info := sampleInspect("c1", "demo-web-1", "demo")
	oneoff := sampleInspect("c2", "demo-run-1", "demo")
	oneoff.Config.Labels[compose.ComposeOneoffLabel] = "true"
	wrong := sampleInspect("c3", "other", "other")
	fake.set(http.MethodGet, "/containers/json", `[{"Id":"c1"},{"Id":"c2"},{"Id":"c3"}]`, 0)
	for _, item := range []container.InspectResponse{info, oneoff, wrong} {
		fake.set(http.MethodGet, "/containers/"+item.ID+"/json", inspectJSON(t, item), 0)
	}
	previous, err := svc.dockerPreviousContainers(ctx, &ConfigDetail{ProjectName: "demo"})
	if err != nil || len(previous) != 1 || previous[0].ID != "c1" {
		t.Fatalf("dockerPreviousContainers = %+v, %v", previous, err)
	}
	// standaloneID 追加与不完整 inspect 拒绝
	if got, err := svc.dockerPreviousContainers(ctx, &ConfigDetail{ProjectName: "demo", standaloneID: "c3"}); err != nil || len(got) != 2 {
		t.Fatalf("standalone append = %+v, %v", got, err)
	}
	fake.set(http.MethodGet, "/containers/c1/json", `{"Id":"c1","Config":{"Labels":{"com.docker.compose.project":"demo"}}}`, 0)
	if _, err := svc.dockerPreviousContainers(ctx, &ConfigDetail{ProjectName: "demo"}); err == nil || !strings.Contains(err.Error(), "数据不完整") {
		t.Fatalf("incomplete inspect = %v", err)
	}
	fake.set(http.MethodGet, "/containers/c1/json", `{"Id":"c1","Config":null}`, 0)
	if _, err := svc.dockerPreviousContainers(ctx, &ConfigDetail{ProjectName: "demo"}); err == nil || !strings.Contains(err.Error(), "数据不完整") {
		t.Fatalf("missing inspect config = %v", err)
	}
	fake.failWith(http.MethodGet, "/containers/json", "list failed")
	if _, err := svc.dockerPreviousContainers(ctx, &ConfigDetail{ProjectName: "demo"}); err == nil {
		t.Fatal("list error ignored")
	}
	fake.clear(http.MethodGet, "/containers/json")
	removed, err := svc.dockerRemovePrevious(ctx, previous)
	if err != nil || len(removed) != 1 {
		t.Fatalf("dockerRemovePrevious = %+v, %v", removed, err)
	}
	fake.failWith(http.MethodDelete, "/containers/c1", "remove failed")
	fake.set(http.MethodGet, "/containers/c1/json", `{}`, http.StatusNotFound)
	if _, err := svc.dockerRemovePrevious(ctx, previous); err == nil || !strings.Contains(err.Error(), "移除容器") || !strings.Contains(strings.Join(fake.calls(), ","), "GET /containers/c1/json") {
		t.Fatalf("already removed = %v", err)
	}
	fake.set(http.MethodGet, "/containers/c1/json", inspectJSON(t, info), 0)
	if _, err := svc.dockerRemovePrevious(ctx, previous); err == nil || !strings.Contains(err.Error(), "移除容器") {
		t.Fatalf("remove failure = %v", err)
	}
	// 恢复容器：运行 + 暂停 + 匿名卷
	fake.clear(http.MethodDelete, "/containers/c1")
	fake.set(http.MethodPost, "/containers/create", `{"Id":"new-container"}`, 0)
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{"demo_default": {Aliases: []string{"web"}}}}
	info.Mounts = []container.MountPoint{{Type: mount.TypeVolume, Name: "volume-1", Destination: "/data", RW: true}}
	info.HostConfig = &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Target: "/data"}}}
	if err := svc.dockerRestore(ctx, []container.InspectResponse{info}); err != nil {
		t.Fatalf("dockerRestore: %v", err)
	}
	if calls := strings.Join(fake.calls(), ","); !strings.Contains(calls, "POST /containers/new-container/start") {
		t.Fatalf("restored container was not started: %s", calls)
	}
	if err := svc.dockerRestore(ctx, nil); err != nil {
		t.Fatal(err)
	}
	fake.failWith(http.MethodPost, "/containers/create", "create failed")
	if err := svc.dockerRestore(ctx, []container.InspectResponse{info}); err == nil || !strings.Contains(err.Error(), "恢复容器") {
		t.Fatalf("restore failure = %v", err)
	}
}

func TestDockerVolumesAndNetworks(t *testing.T) {
	svc, _, fake := newComposeEngineService(t)
	ctx := context.Background()
	spec := compose.DockerCreateSpec{
		Name: "demo-web-1",
		Config: &container.Config{Labels: map[string]string{
			compose.ComposeServiceLabel: "web", compose.ComposeContainerNumberLabel: "1",
		}},
		HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Target: "/data"}}},
	}
	previous := []container.InspectResponse{sampleInspect("c1", "demo-web-1", "demo")}
	previous[0].Config.Labels[compose.ComposeServiceLabel] = "web"
	previous[0].Mounts = []container.MountPoint{{Type: mount.TypeVolume, Name: "volume-1", Destination: "/data", RW: true}}
	if index := dockerPreviousService(spec, previous); index != 0 {
		t.Fatalf("same-name match = %d", index)
	}
	renamed := previous[0]
	renamed.Name = "/renamed"
	if index := dockerPreviousService(spec, []container.InspectResponse{renamed}); index != 0 {
		t.Fatalf("service-label match = %d", index)
	}
	if index := dockerPreviousService(spec, []container.InspectResponse{renamed, renamed}); index != -1 {
		t.Fatalf("ambiguous match = %d", index)
	}
	if index := dockerPreviousService(spec, nil); index != -1 {
		t.Fatalf("empty previous = %d", index)
	}
	if err := svc.dockerReuseAnonymousVolumes(ctx, []compose.DockerCreateSpec{spec}, previous); err != nil {
		t.Fatal(err)
	}
	if spec.HostConfig.Mounts[0].Source != "volume-1" {
		t.Fatalf("anonymous volume was not reused: %+v", spec.HostConfig.Mounts)
	}
	fake.failWith(http.MethodGet, "/volumes/volume-1", "volume failed")
	spec.HostConfig.Mounts[0].Source = ""
	if err := svc.dockerReuseAnonymousVolumes(ctx, []compose.DockerCreateSpec{spec}, previous); err == nil || !strings.Contains(err.Error(), "数据卷失败") {
		t.Fatalf("volume error = %v", err)
	}
	fake.clear(http.MethodGet, "/volumes/volume-1")
	fake.set(http.MethodGet, "/volumes/volume-1", `{"Name":"volume-1","Labels":{}}`, 0)
	spec.HostConfig.Mounts[0].Source = ""
	if err := svc.dockerReuseAnonymousVolumes(ctx, []compose.DockerCreateSpec{spec}, previous); err != nil || spec.HostConfig.Mounts[0].Source != "" {
		t.Fatalf("non-anonymous volume reused: %+v, %v", spec.HostConfig.Mounts, err)
	}
	info := previous[0]
	info.HostConfig = &container.HostConfig{Binds: []string{"/data"}, Mounts: []mount.Mount{{Type: mount.TypeVolume, Target: "/cache"}}}
	if host := restoreDockerVolumes(info); host.Binds[0] != "volume-1:/data" || len(host.Mounts) != 1 || host.Mounts[0].Source != "" {
		t.Fatalf("restoreDockerVolumes = %+v", host)
	}
	info.HostConfig = &container.HostConfig{}
	info.Mounts = append(info.Mounts, container.MountPoint{Type: mount.TypeBind, Destination: "/bind"})
	if host := restoreDockerVolumes(info); len(host.Mounts) != 1 {
		t.Fatalf("bind-only volumes = %+v", host.Mounts)
	}
	// 网络确保与回滚
	content := "name: demo\nservices:\n  web:\n    image: nginx\n    networks:\n      - frontend\nnetworks:\n  frontend:\n    driver: bridge\n"
	project, err := compose.ProjectLoadContent(ctx, content, t.TempDir(), "demo", new(""))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := svc.ensureNetworks(ctx, project, "bridge")
	if err != nil || len(ids) != 0 {
		t.Fatalf("existing networks = %+v, %v", ids, err)
	}
	fake.set(http.MethodGet, "/networks/demo_frontend", `{}`, http.StatusNotFound)
	fake.set(http.MethodPost, "/networks/create", `{"Id":"net-id"}`, 0)
	if created, err := svc.ensureNetworks(ctx, project, "bridge"); err != nil || len(created) != 1 || created[0] != "net-id" {
		t.Fatalf("created networks = %+v, %v", created, err)
	}
	fake.failWith(http.MethodPost, "/networks/create", "create failed")
	if _, err := svc.ensureNetworks(ctx, project, "bridge"); err == nil || !strings.Contains(err.Error(), "创建网络") {
		t.Fatalf("network create failure = %v", err)
	}
	fake.clear(http.MethodPost, "/networks/create")
	fake.failWith(http.MethodGet, "/networks/demo_frontend", "inspect failed")
	if _, err := svc.ensureNetworks(ctx, project, "bridge"); err == nil || !strings.Contains(err.Error(), "检查网络") {
		t.Fatalf("network inspect failure = %v", err)
	}
	var resultErr error
	svc.rollbackNetworks(ctx, nil, &resultErr)
	fake.failWith(http.MethodDelete, "/networks/net-id", "remove failed")
	resultErr = fmt.Errorf("deploy failed")
	svc.rollbackNetworks(ctx, []string{"net-id"}, &resultErr)
	if resultErr == nil || !strings.Contains(resultErr.Error(), "清理网络") {
		t.Fatalf("rollbackNetworks = %v", resultErr)
	}
}

func TestVolumeInspectContract(t *testing.T) {
	var v volume.Volume
	if err := json.Unmarshal([]byte(`{"Name":"v","Labels":{"com.docker.volume.anonymous":""}}`), &v); err != nil || v.Name != "v" {
		t.Fatalf("volume decode = %+v, %v", v, err)
	}
}
