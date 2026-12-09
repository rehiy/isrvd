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

	"github.com/compose-spec/compose-go/v2/types"
	dockerswarm "github.com/docker/docker/api/types/swarm"

	pkgCompose "isrvd/pkgs/compose"
	"isrvd/pkgs/docker"
	"isrvd/pkgs/swarm"
	"isrvd/server/config"
)

// composeSwarmFake 是有状态的伪 Swarm Engine，覆盖部署、反解与协调流程。
type composeSwarmFake struct {
	t      *testing.T
	server *httptest.Server
	mu     sync.Mutex
	holder sync.Mutex // 保护 serve 执行期间的状态访问

	services map[string]dockerswarm.Service // by ID
	byName   map[string]string              // name -> ID
	networks map[string]string              // name -> ID
	nextID   int
	fails    map[string]int
	requests []string

	failCreateName         string // 仅对指定服务名的创建注入错误
	failRemoveName         string // 仅对指定服务名的移除注入错误
	createCount            int    // 本轮服务创建调用序号
	failCreateAt           int    // 第 N 次服务创建注入错误（与服务名无关）
	failRemoveAll          bool   // 所有服务移除注入错误
	applyBeforeFail        bool   // update 返回错误时仍然提交 spec
	badConfirmation        bool   // 更新后的服务丢失 token / PreviousSpec
	failPreviousSpecUpdate bool   // 回滚服务更新（registryAuthFrom=previous-spec）失败
}

func newComposeSwarmFake(t *testing.T) (*Service, *composeSwarmFake, string) {
	t.Helper()
	root := t.TempDir()
	configPath := filepath.Join(root, "config.yml")
	if err := os.WriteFile(configPath, []byte("server:\n  rootDirectory: "+root+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ISRVD_CONFIG", configPath)
	t.Setenv("ISRVD_MODE", "server")
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })

	f := &composeSwarmFake{
		t:        t,
		services: map[string]dockerswarm.Service{},
		byName:   map[string]string{},
		networks: map[string]string{},
		fails:    map[string]int{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	dockerClient, err := docker.NewDockerService(&docker.DockerConfig{
		Host: strings.Replace(f.server.URL, "http://", "tcp://", 1), ContainerRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dockerClient.Close() })
	svc, err := NewService(dockerClient, swarm.NewSwarmService(dockerClient.Client(), nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	return svc, f, root
}

func (f *composeSwarmFake) fail(op string, times int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails[op] = times
}

func (f *composeSwarmFake) failCreateFor(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failCreateName = name
}

func (f *composeSwarmFake) failRemoveFor(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failRemoveName = name
}

func (f *composeSwarmFake) armCreateFailure(nth int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCount = 0
	f.failCreateAt = nth
}

func (f *composeSwarmFake) option(name string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch name {
	case "failRemoveAll":
		f.failRemoveAll = on
	case "applyBeforeFail":
		f.applyBeforeFail = on
	case "badConfirmation":
		f.badConfirmation = on
	case "failPreviousSpecUpdate":
		f.failPreviousSpecUpdate = on
	}
}

func (f *composeSwarmFake) consume(op string) bool {
	if f.fails[op] <= 0 {
		return false
	}
	f.fails[op]--
	return true
}

func (f *composeSwarmFake) addService(spec dockerswarm.ServiceSpec) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.addServiceLocked(spec)
}

func (f *composeSwarmFake) addServiceLocked(spec dockerswarm.ServiceSpec) string {
	f.nextID++
	id := fmt.Sprintf("svc%d", f.nextID)
	f.services[id] = dockerswarm.Service{ID: id, Spec: spec, Version: dockerswarm.Version{Index: 1}}
	if spec.Name != "" {
		f.byName[spec.Name] = id
	}
	return id
}

func (f *composeSwarmFake) lookup(id string) (string, dockerswarm.Service, bool) {
	if real, ok := f.byName[id]; ok {
		id = real
	}
	svc, ok := f.services[id]
	return id, svc, ok
}

func (f *composeSwarmFake) list(filter string) []dockerswarm.Service {
	var out []dockerswarm.Service
	key, value, hasFilter := strings.Cut(filter, "=")
	for _, svc := range f.services {
		if hasFilter && svc.Spec.Labels[key] != value {
			continue
		}
		out = append(out, svc)
	}
	return out
}

func (f *composeSwarmFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.services)
}

func (f *composeSwarmFake) clearServices() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.services = map[string]dockerswarm.Service{}
	f.byName = map[string]string{}
}

func (f *composeSwarmFake) oldServices() map[string]dockerswarm.Service {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]dockerswarm.Service, len(f.services))
	for _, svc := range f.services {
		out[svc.Spec.Name] = svc
	}
	return out
}

func (f *composeSwarmFake) setVersion(name string, index uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, svc, ok := f.lookup(name)
	if ok {
		svc.Version.Index = index
		f.services[id] = svc
	}
}

func (f *composeSwarmFake) setLabel(name, key, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, svc, ok := f.lookup(name)
	if ok {
		if svc.Spec.Labels == nil {
			svc.Spec.Labels = map[string]string{}
		}
		svc.Spec.Labels[key] = value
		f.services[id] = svc
	}
}

func (f *composeSwarmFake) writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		f.t.Error(err)
	}
}

func (f *composeSwarmFake) notFound(w http.ResponseWriter, what string) {
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, `{"message":"`+what+` not found"}`)
}

func (f *composeSwarmFake) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			path = path[i+1:]
		}
	}
	if path == "/_ping" {
		w.Header().Set("API-Version", "1.51")
		w.Header().Set("OSType", "linux")
		return
	}
	f.holder.Lock()
	defer f.holder.Unlock()
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+path)
	f.mu.Unlock()

	switch {
	case path == "/services" && r.Method == http.MethodGet:
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.consume("list") {
			http.Error(w, `{"message":"list failed"}`, http.StatusInternalServerError)
			return
		}
		filter := ""
		var args map[string][]string
		if err := json.Unmarshal([]byte(r.URL.Query().Get("filters")), &args); err == nil {
			if labels := args["label"]; len(labels) > 0 {
				filter = labels[0]
			}
		}
		f.writeJSON(w, f.list(filter))
	case path == "/services/create" && r.Method == http.MethodPost:
		var spec dockerswarm.ServiceSpec
		if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.createCount++
		if f.consume("create") || (f.failCreateName != "" && spec.Name == f.failCreateName) || (f.failCreateAt > 0 && f.createCount == f.failCreateAt) {
			http.Error(w, `{"message":"create failed"}`, http.StatusInternalServerError)
			return
		}
		f.writeJSON(w, map[string]string{"ID": f.addServiceLocked(spec)})
	case strings.HasPrefix(path, "/services/") && strings.HasSuffix(path, "/update") && r.Method == http.MethodPost:
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/services/"), "/update")
		var spec dockerswarm.ServiceSpec
		if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		realID, current, ok := f.lookup(id)
		if !ok {
			f.notFound(w, "service")
			return
		}
		failing := f.consume("update")
		if f.failPreviousSpecUpdate && strings.Contains(r.URL.RawQuery, "previous-spec") {
			failing = true
		}
		if failing && !f.applyBeforeFail {
			http.Error(w, `{"message":"update failed"}`, http.StatusInternalServerError)
			return
		}
		previous := current.Spec
		current.PreviousSpec = &previous
		current.Spec = spec
		if f.badConfirmation {
			delete(current.Spec.Labels, swarmUpdateTokenLabel)
			current.PreviousSpec = nil
		}
		current.Version.Index++
		f.services[realID] = current
		if failing {
			http.Error(w, `{"message":"update failed"}`, http.StatusInternalServerError)
			return
		}
		f.writeJSON(w, map[string]any{"Warnings": []string{}})
	case strings.HasPrefix(path, "/services/"):
		id := strings.TrimPrefix(path, "/services/")
		f.mu.Lock()
		defer f.mu.Unlock()
		realID, current, ok := f.lookup(id)
		switch r.Method {
		case http.MethodGet:
			if f.consume("inspect") {
				http.Error(w, `{"message":"inspect failed"}`, http.StatusInternalServerError)
				return
			}
			if !ok {
				f.notFound(w, "service")
				return
			}
			f.writeJSON(w, current)
		case http.MethodDelete:
			if f.consume("remove") || f.failRemoveAll || (f.failRemoveName != "" && current.Spec.Name == f.failRemoveName) {
				http.Error(w, `{"message":"remove failed"}`, http.StatusInternalServerError)
				return
			}
			delete(f.services, realID)
			delete(f.byName, current.Spec.Name)
			w.WriteHeader(http.StatusNoContent)
		default:
			f.writeJSON(w, map[string]any{})
		}
	case path == "/networks/create" && r.Method == http.MethodPost:
		var req struct{ Name string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.consume("networkCreate") {
			http.Error(w, `{"message":"network create failed"}`, http.StatusInternalServerError)
			return
		}
		f.nextID++
		id := fmt.Sprintf("net%d", f.nextID)
		f.networks[req.Name] = id
		f.writeJSON(w, map[string]string{"Id": id})
	case strings.HasPrefix(path, "/networks/"):
		name := strings.TrimPrefix(path, "/networks/")
		f.mu.Lock()
		defer f.mu.Unlock()
		id, ok := f.networks[name]
		if r.Method == http.MethodDelete {
			for networkName, networkID := range f.networks {
				if networkID == name || networkName == name {
					delete(f.networks, networkName)
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.consume("networkInspect") {
			http.Error(w, `{"message":"network inspect failed"}`, http.StatusInternalServerError)
			return
		}
		if !ok {
			f.notFound(w, "network")
			return
		}
		f.writeJSON(w, map[string]string{"Id": id, "Name": name})
	default:
		f.writeJSON(w, map[string]any{})
	}
}

const swarmComposeContent = "name: demo\nservices:\n  app:\n    image: alpine:3.20\n"

func TestSwarmServiceSpecMatchesAndUpdateConfirmed(t *testing.T) {
	project := &types.Project{Name: "demo", Services: types.Services{
		"app": {Name: "app", Image: "alpine:3.20"},
	}}
	spec, err := pkgCompose.ServiceToSwarmSpec(project, project.Services["app"])
	if err != nil {
		t.Fatal(err)
	}
	if swarmServiceSpecMatches(nil, "app", spec) || swarmServiceSpecMatches(project, "missing", spec) {
		t.Fatal("nil project or unknown service must not match")
	}
	if !swarmServiceSpecMatches(project, "app", spec) {
		t.Fatal("identical spec should match")
	}
	if swarmServiceSpecMatches(project, "app", dockerswarm.ServiceSpec{}) {
		t.Fatal("different spec should not match")
	}
	broken := &types.Project{Name: "demo", Services: types.Services{"app": {Name: "app"}}}
	if swarmServiceSpecMatches(broken, "app", spec) {
		t.Fatal("invalid original service should not match")
	}
	after := dockerswarm.Service{Spec: spec}
	if swarmUpdateConfirmed(spec, after, "token") {
		t.Fatal("missing PreviousSpec must not confirm")
	}
	after.Spec.Labels[swarmUpdateTokenLabel] = "token"
	after.PreviousSpec = &spec
	if !swarmUpdateConfirmed(spec, after, "token") || swarmUpdateConfirmed(spec, after, "other") {
		t.Fatalf("confirmation mismatch: %+v", after)
	}
	mutated := spec
	mutated.Name = "changed"
	after.PreviousSpec = &mutated
	if swarmUpdateConfirmed(spec, after, "token") {
		t.Fatal("changed previous spec must not confirm")
	}
}

func TestSwarmProjectNameBranches(t *testing.T) {
	svc, fake, root := newComposeSwarmFake(t)
	ctx := t.Context()
	if _, err := (&Service{}).swarmProjectName(ctx, "demo", root); err == nil || !strings.Contains(err.Error(), "Swarm 不可用") {
		t.Fatalf("nil swarm = %v", err)
	}
	if name, err := svc.swarmProjectName(ctx, "absent", root); err != nil || name != "absent" {
		t.Fatalf("not found name = %q (%v)", name, err)
	}
	if err := os.MkdirAll(filepath.Join(root, "demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo", pkgCompose.ComposeFileName), []byte(swarmComposeContent), 0644); err != nil {
		t.Fatal(err)
	}
	if name, err := svc.swarmProjectName(ctx, "demo", root); err != nil || name != "demo" {
		t.Fatalf("file name = %q (%v)", name, err)
	}
	fake.addService(dockerswarm.ServiceSpec{Annotations: dockerswarm.Annotations{Name: "standalone"}})
	if name, err := svc.swarmProjectName(ctx, "standalone", ""); err != nil || name != "standalone" {
		t.Fatalf("unlabeled service = %q (%v)", name, err)
	}
	fake.addService(dockerswarm.ServiceSpec{Annotations: dockerswarm.Annotations{
		Name: "labeled", Labels: map[string]string{pkgCompose.ComposeProjectLabel: "project-x"},
	}})
	if name, err := svc.swarmProjectName(ctx, "labeled", ""); err != nil || name != "project-x" {
		t.Fatalf("labeled service = %q (%v)", name, err)
	}
	fake.addService(dockerswarm.ServiceSpec{Annotations: dockerswarm.Annotations{
		Name: "bad-label", Labels: map[string]string{pkgCompose.ComposeProjectLabel: "not valid!"},
	}})
	if _, err := svc.swarmProjectName(ctx, "bad-label", ""); err == nil {
		t.Fatal("invalid project label accepted")
	}
	fake.fail("inspect", 1)
	if _, err := svc.swarmProjectName(ctx, "labeled", ""); err == nil {
		t.Fatal("inspect error should propagate")
	}
}

func TestSwarmDeployBranches(t *testing.T) {
	ctx := t.Context()
	if _, err := (&Service{}).SwarmDeploy(ctx, DeployRequest{Content: swarmComposeContent}); err == nil || !strings.Contains(err.Error(), "Swarm 不可用") {
		t.Fatalf("nil swarm = %v", err)
	}
	svc, fake, root := newComposeSwarmFake(t)
	result, err := svc.SwarmDeploy(ctx, DeployRequest{Content: swarmComposeContent})
	if err != nil || result.ProjectName != "demo" || len(result.Items) != 1 || fake.count() != 1 {
		t.Fatalf("deploy = %+v (%v), services = %d", result, err, fake.count())
	}
	if _, err := os.Stat(filepath.Join(root, "demo", pkgCompose.ComposeFileName)); err != nil {
		t.Fatalf("compose file missing: %v", err)
	}
	if _, err := svc.SwarmDeploy(ctx, DeployRequest{Content: swarmComposeContent}); err == nil {
		t.Fatal("duplicate project should fail")
	}

	if err := os.RemoveAll(filepath.Join(root, "demo")); err != nil {
		t.Fatal(err)
	}
	fake.fail("inspect", 1)
	if _, err := svc.SwarmDeploy(ctx, DeployRequest{Content: swarmComposeContent}); err == nil {
		t.Fatal("inspect failure should stop deploy")
	}

	badSpec := "name: bad\nservices:\n  app:\n    build: .\n"
	if _, err := svc.SwarmDeploy(ctx, DeployRequest{Content: badSpec}); err == nil || !strings.Contains(err.Error(), "缺少 image") {
		t.Fatalf("invalid spec = %v", err)
	}

	fake.clearServices()
	fake.fail("create", 1)
	if _, err := svc.SwarmDeploy(ctx, DeployRequest{Content: swarmComposeContent}); err == nil || !strings.Contains(err.Error(), "创建服务") {
		t.Fatalf("create failure = %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.SwarmDeploy(canceled, DeployRequest{Content: swarmComposeContent}); err == nil {
		t.Fatal("canceled context should stop deploy")
	}
}

func TestSwarmServicesCreateRollbackBranches(t *testing.T) {
	svc, fake, _ := newComposeSwarmFake(t)
	ctx := t.Context()
	project := &types.Project{Name: "demo", Networks: types.Networks{"net1": {}}, Services: types.Services{
		"one": {Name: "one", Image: "alpine", Networks: map[string]*types.ServiceNetworkConfig{"net1": nil}},
		"two": {Name: "two", Image: "alpine", Networks: map[string]*types.ServiceNetworkConfig{"net1": nil}},
	}}
	fake.armCreateFailure(2)
	if _, err := svc.swarmServicesCreate(ctx, project); err == nil || !strings.Contains(err.Error(), "状态可能未知") {
		t.Fatalf("create rollback = %v", err)
	}
	if fake.count() != 0 {
		t.Fatalf("created services were not rolled back: %d", fake.count())
	}
	fake.armCreateFailure(2)
	fake.option("failRemoveAll", true)
	if _, err := svc.swarmServicesCreate(ctx, project); err == nil || !strings.Contains(err.Error(), "清理已创建服务失败") {
		t.Fatalf("failed rollback = %v, requests = %v", err, fake.requests)
	}
	fake.option("failRemoveAll", false)
	fake.armCreateFailure(0)
	fake.fail("networkCreate", 1)
	if _, err := svc.swarmServicesCreate(ctx, project); err == nil || !strings.Contains(err.Error(), "创建网络") {
		t.Fatalf("network failure = %v", err)
	}
	if id, name, err := svc.swarmServiceCreate(ctx, project, project.Services["one"]); err != nil || id == "" || name != "one" {
		t.Fatalf("swarmServiceCreate = %q %q (%v)", id, name, err)
	}
}

func TestSwarmInspectBranches(t *testing.T) {
	ctx := t.Context()
	if _, err := (&Service{}).SwarmInspect(ctx, "demo", false); err == nil || !strings.Contains(err.Error(), "Swarm 不可用") {
		t.Fatalf("nil swarm = %v", err)
	}
	svc, fake, root := newComposeSwarmFake(t)
	if _, err := svc.SwarmInspect(ctx, "Bad Name", false); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, err := svc.SwarmInspect(ctx, "demo", true); err == nil || !strings.Contains(err.Error(), "没有可读取的服务") {
		t.Fatalf("runtime without services = %v", err)
	}

	spec := dockerswarm.ServiceSpec{
		Annotations: dockerswarm.Annotations{Name: "app", Labels: map[string]string{
			pkgCompose.ComposeProjectLabel: "demo", pkgCompose.ComposeServiceLabel: "app",
		}},
		TaskTemplate: dockerswarm.TaskSpec{ContainerSpec: &dockerswarm.ContainerSpec{Image: "alpine:3.20"}},
	}
	fake.addService(spec)
	detail, err := svc.SwarmInspect(ctx, "demo", true)
	if err != nil || detail.Source != "runtime" || !strings.Contains(detail.Content, "alpine:3.20") {
		t.Fatalf("runtime detail = %+v (%v)", detail, err)
	}
	if detail.standaloneID != "" {
		t.Fatalf("unexpected standalone id %q", detail.standaloneID)
	}

	fake.fail("list", 1)
	if _, err := svc.SwarmInspect(ctx, "demo", true); err == nil {
		t.Fatal("service list error should propagate")
	}
	if err := os.MkdirAll(filepath.Join(root, "demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo", pkgCompose.ComposeFileName), []byte(swarmComposeContent), 0644); err != nil {
		t.Fatal(err)
	}
	fake.fail("inspect", 1)
	if _, err := svc.SwarmInspect(ctx, "demo", true); err == nil || !strings.Contains(err.Error(), "读取运行态失败") {
		t.Fatalf("inspect error = %v", err)
	}

	// A standalone service (no project label) is used when inspected by its own name.
	standalone := dockerswarm.ServiceSpec{
		Annotations:  dockerswarm.Annotations{Name: "demo"},
		TaskTemplate: dockerswarm.TaskSpec{ContainerSpec: &dockerswarm.ContainerSpec{Image: "busybox"}},
	}
	fake.addService(standalone)
	detail, err = svc.SwarmInspect(ctx, "demo", true)
	if err != nil || detail.standaloneID == "" || !strings.Contains(detail.Content, "busybox") {
		t.Fatalf("standalone detail = %+v (%v)", detail, err)
	}

	// Reading the persisted compose file skips runtime reconstruction.
	if err := os.MkdirAll(filepath.Join(root, "demo"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "demo", pkgCompose.ComposeFileName), []byte(swarmComposeContent), 0644); err != nil {
		t.Fatal(err)
	}
	detail, err = svc.SwarmInspect(ctx, "demo", false)
	if err != nil || detail.Source != "file" || detail.Content != swarmComposeContent {
		t.Fatalf("file detail = %+v (%v)", detail, err)
	}
}

const swarmTwoServiceContent = "name: demo\nservices:\n  app:\n    image: alpine:3.20\n  web:\n    image: nginx:1.27\n"

func swarmTestProject(t *testing.T, content string) *types.Project {
	t.Helper()
	project, err := pkgCompose.ProjectLoadContent(t.Context(), content, "", "", new(""))
	if err != nil {
		t.Fatal(err)
	}
	return project
}

func addSwarmProjectServices(t *testing.T, fake *composeSwarmFake, project *types.Project) {
	t.Helper()
	for _, service := range project.Services {
		spec, err := pkgCompose.ServiceToSwarmSpec(project, service)
		if err != nil {
			t.Fatal(err)
		}
		fake.addService(spec)
	}
}

func prepareSwarmRedeploy(t *testing.T, fake *composeSwarmFake, root, content string) {
	t.Helper()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pkgCompose.ComposeFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	fake.clearServices()
	addSwarmProjectServices(t, fake, swarmTestProject(t, content))
}

func newSwarmReconcileFixture(t *testing.T, content string) (*Service, *composeSwarmFake, *types.Project, map[string]dockerswarm.Service) {
	t.Helper()
	svc, fake, _ := newComposeSwarmFake(t)
	project := swarmTestProject(t, content)
	addSwarmProjectServices(t, fake, project)
	return svc, fake, project, fake.oldServices()
}

func TestSwarmRedeployBranches(t *testing.T) {
	ctx := t.Context()
	unchanged := swarmComposeContent
	if _, err := (&Service{}).SwarmRedeploy(ctx, "demo", RedeployRequest{}); err == nil || !strings.Contains(err.Error(), "Swarm 不可用") {
		t.Fatalf("nil swarm = %v", err)
	}
	svc, fake, root := newComposeSwarmFake(t)
	prepareSwarmRedeploy(t, fake, root, swarmComposeContent)

	if _, err := svc.SwarmRedeploy(ctx, "Bad Name", RedeployRequest{EnvContent: new("A=B")}); err == nil {
		t.Fatal("invalid project name accepted")
	}
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{}); err == nil || !strings.Contains(err.Error(), "至少需提交一项") {
		t.Fatalf("invalid request = %v", err)
	}
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{ServiceName: "app"}); err == nil || !strings.Contains(err.Error(), "image 不能为空") {
		t.Fatalf("missing image = %v", err)
	}
	other := "name: other\nservices:\n  app:\n    image: alpine:3.20\n"
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{Content: &other}); err == nil || !strings.Contains(err.Error(), "项目名必须为 demo") {
		t.Fatalf("mismatched project name = %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.SwarmRedeploy(canceled, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil {
		t.Fatal("canceled context should stop redeploy")
	}

	// Unchanged env-only redeploy keeps the existing service untouched.
	result, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")})
	if err != nil || len(result.Items) != 1 || fake.count() != 1 {
		t.Fatalf("env redeploy = %+v (%v), services = %d", result, err, fake.count())
	}

	// Content, image and forcePull paths all perform a confirmed service update.
	changed := strings.Replace(swarmComposeContent, "alpine:3.20", "alpine:3.21", 1)
	for _, req := range []RedeployRequest{
		{Content: &unchanged},
		{ServiceName: "app", Image: "busybox:1.36"},
		{Content: &unchanged, ForcePull: true},
		{Content: &changed},
	} {
		if _, err := svc.SwarmRedeploy(ctx, "demo", req); err != nil {
			t.Fatalf("redeploy %+v: %v", req, err)
		}
	}
	if got := len(fake.oldServices()); got != 1 {
		t.Fatalf("services after redeploy = %d", got)
	}

	// Adding and removing services exercise create and remove coordination.
	two := swarmTwoServiceContent
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{Content: &two}); err != nil || fake.count() != 2 {
		t.Fatalf("create service redeploy = %v, services = %d", err, fake.count())
	}
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{Content: &unchanged}); err != nil || fake.count() != 1 {
		t.Fatalf("remove service redeploy = %v, services = %d", err, fake.count())
	}

	// Inspecting an old service fails with a non-404 error.
	fake.fail("inspect", 1)
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil {
		t.Fatal("inspect failure should stop redeploy")
	}

	// A service whose project label differs cannot be confirmed as project-owned.
	fake.setLabel("app", pkgCompose.ComposeProjectLabel, "other")
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{EnvContent: new("A=B")}); err == nil || !strings.Contains(err.Error(), "无法确认服务") {
		t.Fatalf("label mismatch = %v", err)
	}
	fake.setLabel("app", pkgCompose.ComposeProjectLabel, "demo")

	// Reconciliation failure restores the original compose file.
	prepareSwarmRedeploy(t, fake, root, swarmComposeContent)
	fake.failCreateFor("web")
	if _, err := svc.SwarmRedeploy(ctx, "demo", RedeployRequest{Content: &two}); err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("failed redeploy = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "demo", pkgCompose.ComposeFileName))
	if err != nil || string(data) != swarmComposeContent {
		t.Fatalf("compose file after rollback = %q (%v)", data, err)
	}
}

func TestSwarmServicesReconcileBranches(t *testing.T) {
	ctx := t.Context()
	for _, tt := range []struct {
		name    string
		content string
		setup   func(*Service, *composeSwarmFake, *types.Project, map[string]dockerswarm.Service)
		project *types.Project
		force   bool
		want    string
		items   int
		count   int
	}{
		{name: "unchanged", setup: func(*Service, *composeSwarmFake, *types.Project, map[string]dockerswarm.Service) {}, items: 1, count: 1},
		{name: "force pull update", setup: func(*Service, *composeSwarmFake, *types.Project, map[string]dockerswarm.Service) {}, force: true, items: 1, count: 1},
		{name: "update failure", force: true, setup: func(_ *Service, f *composeSwarmFake, _ *types.Project, _ map[string]dockerswarm.Service) {
			f.fail("update", 1)
		}, want: "更新服务 app 失败", count: 1},
		{name: "confirmed update failure", force: true, setup: func(_ *Service, f *composeSwarmFake, _ *types.Project, _ map[string]dockerswarm.Service) {
			f.fail("update", 1)
			f.option("applyBeforeFail", true)
		}, want: "先前已确认的服务变更已回滚", count: 1},
		{name: "first inspect failure", force: true, setup: func(_ *Service, f *composeSwarmFake, _ *types.Project, _ map[string]dockerswarm.Service) {
			f.fail("inspect", 1)
		}, want: "更新后首次读取失败", count: 1},
		{name: "repeated inspect failure", force: true, setup: func(_ *Service, f *composeSwarmFake, _ *types.Project, _ map[string]dockerswarm.Service) {
			f.fail("inspect", 2)
		}, want: "此服务状态未知", count: 1},
		{name: "bad confirmation", force: true, setup: func(_ *Service, f *composeSwarmFake, _ *types.Project, _ map[string]dockerswarm.Service) {
			f.option("badConfirmation", true)
		}, want: "更新后状态已变化", count: 1},
		{name: "invalid spec", setup: func(_ *Service, _ *composeSwarmFake, p *types.Project, _ map[string]dockerswarm.Service) {
			p.Services["broken"] = types.ServiceConfig{Name: "broken"}
		}, want: "缺少 image", count: 1},
		{name: "conflicting service", setup: func(_ *Service, f *composeSwarmFake, p *types.Project, _ map[string]dockerswarm.Service) {
			p.Services["web"] = types.ServiceConfig{Name: "web", Image: "nginx"}
			f.addService(dockerswarm.ServiceSpec{Annotations: dockerswarm.Annotations{Name: "web"}})
		}, want: "已存在，请先移除", count: 2},
		{name: "inspect error", setup: func(_ *Service, f *composeSwarmFake, p *types.Project, _ map[string]dockerswarm.Service) {
			p.Services["web"] = types.ServiceConfig{Name: "web", Image: "nginx"}
			f.fail("inspect", 1)
		}, want: "inspect failed", count: 1},
		{name: "network create failure", setup: func(_ *Service, f *composeSwarmFake, _ *types.Project, _ map[string]dockerswarm.Service) {
			f.fail("networkCreate", 1)
		}, want: "创建网络", count: 1},
		{name: "create success", setup: func(_ *Service, _ *composeSwarmFake, p *types.Project, _ map[string]dockerswarm.Service) {
			p.Services["web"] = types.ServiceConfig{Name: "web", Image: "nginx"}
		}, items: 2, count: 2},
		{name: "create failure", setup: func(_ *Service, f *composeSwarmFake, p *types.Project, _ map[string]dockerswarm.Service) {
			p.Services["web"] = types.ServiceConfig{Name: "web", Image: "nginx"}
			f.failCreateFor("web")
		}, want: "创建服务 web 失败", count: 1},
		{name: "rollback update failure", force: true, setup: func(_ *Service, f *composeSwarmFake, p *types.Project, _ map[string]dockerswarm.Service) {
			p.Services["web"] = types.ServiceConfig{Name: "web", Image: "nginx"}
			f.failCreateFor("web")
			f.option("failPreviousSpecUpdate", true)
		}, want: "部分回滚失败", count: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc, fake, project, old := newSwarmReconcileFixture(t, swarmComposeContent)
			tt.setup(svc, fake, project, old)
			items, err := svc.swarmServicesReconcile(ctx, project, project, old, tt.force)
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("error = %v, want %q", err, tt.want)
				}
			} else if err != nil || len(items) != tt.items {
				t.Fatalf("items = %v (%v), want %d", items, err, tt.items)
			}
			if got := fake.count(); got != tt.count {
				t.Fatalf("services = %d, want %d", got, tt.count)
			}
		})
	}
}

func TestSwarmServicesReconcileRemovalBranches(t *testing.T) {
	ctx := t.Context()
	for _, tt := range []struct {
		name  string
		setup func(*composeSwarmFake)
		want  string
		count int
	}{
		{name: "success", setup: func(*composeSwarmFake) {}, count: 1},
		{name: "inspect failure", setup: func(f *composeSwarmFake) { f.fail("inspect", 1) }, want: "移除服务 web 前读取失败", count: 2},
		{name: "version changed", setup: func(f *composeSwarmFake) { f.setVersion("web", 42) }, want: "状态已变化", count: 2},
		{name: "remove failure", setup: func(f *composeSwarmFake) { f.fail("remove", 1) }, want: "移除服务 web 失败", count: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc, fake, _, _ := newSwarmReconcileFixture(t, swarmTwoServiceContent)
			old := fake.oldServices()
			project := swarmTestProject(t, swarmComposeContent)
			tt.setup(fake)
			items, err := svc.swarmServicesReconcile(ctx, project, swarmTestProject(t, swarmTwoServiceContent), old, false)
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("error = %v, want %q", err, tt.want)
				}
			} else if err != nil || len(items) != 1 {
				t.Fatalf("items = %v (%v)", items, err)
			}
			if got := fake.count(); got != tt.count {
				t.Fatalf("services = %d, want %d", got, tt.count)
			}
		})
	}
}

func TestSwarmServicesReconcileRemovalRollbackFailure(t *testing.T) {
	svc, fake, _, _ := newSwarmReconcileFixture(t, "name: demo\nservices:\n  app:\n    image: alpine\n  db:\n    image: postgres\n  web:\n    image: nginx\n")
	old := fake.oldServices()
	project := swarmTestProject(t, swarmComposeContent)
	fake.failRemoveFor("web")
	fake.failCreateFor("db")
	// "db" is removed first, then "web" fails; rollback tries to recreate "db".
	if _, err := svc.swarmServicesReconcile(t.Context(), project, project, old, false); err == nil || !strings.Contains(err.Error(), "部分回滚失败") {
		t.Fatalf("removal rollback = %v", err)
	}
}
