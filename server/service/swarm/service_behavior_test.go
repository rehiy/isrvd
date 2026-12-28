package swarm

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"

	"isrvd/pkgs/docker"
	pkgSwarm "isrvd/pkgs/swarm"
)

type serviceFake struct {
	server   *httptest.Server
	mu       sync.Mutex
	replies  map[string]string
	fail     map[string]string
	requests map[string]int
}

func newServiceFake(t *testing.T) (*Service, *serviceFake) {
	t.Helper()
	f := &serviceFake{replies: map[string]string{}, fail: map[string]string{}, requests: map[string]int{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	cli, err := client.NewClientWithOpts(
		client.WithHost("tcp://"+strings.TrimPrefix(f.server.URL, "http://")),
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return &Service{svc: pkgSwarm.NewSwarmService(cli, func(string) string { return "" })}, f
}

func (f *serviceFake) reply(method, path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[method+" "+path] = body
}

func (f *serviceFake) failWith(method, path, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[method+" "+path] = message
}

func (f *serviceFake) clear(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.fail, key)
}

func (f *serviceFake) requestCount(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[method+" "+path]
}

func (f *serviceFake) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			path = path[i+1:]
		}
	}
	if path == "/_ping" {
		w.Header().Set("API-Version", "1.44")
		w.WriteHeader(http.StatusOK)
		return
	}
	key := r.Method + " " + path
	f.mu.Lock()
	f.requests[key]++
	message, failing := f.fail[key]
	body, ok := f.replies[key]
	f.mu.Unlock()
	if failing {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"`+message+`"}`)
		return
	}
	if !ok {
		body = "{}"
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

func stdcopyFrame(text string) []byte {
	buf := make([]byte, 8+len(text))
	buf[0] = 1
	binary.BigEndian.PutUint32(buf[4:], uint32(len(text)))
	copy(buf[8:], text)
	return buf
}

func TestServiceConstructorsAndAvailability(t *testing.T) {
	_, f := newServiceFake(t)
	if _, err := NewService(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "Docker 服务未初始化") {
		t.Fatalf("nil engine = %v", err)
	}
	engine, err := docker.NewDockerService(&docker.DockerConfig{Host: "tcp://" + strings.TrimPrefix(f.server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	f.failWith(http.MethodGet, "/swarm", "swarm unavailable")
	if _, err := NewService(context.Background(), engine); err == nil || !strings.Contains(err.Error(), "Swarm 不可用") {
		t.Fatalf("unavailable swarm = %v", err)
	}
	f.clear("GET /swarm")
	f.reply(http.MethodGet, "/swarm", `{"ID":"cluster","JoinTokens":{"Worker":"w","Manager":"m"}}`)
	service, err := NewService(context.Background(), engine)
	if err != nil || service == nil {
		t.Fatalf("NewService = %v, %v", service, err)
	}
	if !service.CheckAvailability(context.Background()) || (&Service{}).CheckAvailability(context.Background()) {
		t.Fatal("CheckAvailability mismatch")
	}
	var nilService *Service
	if nilService.Raw() != nil || service.Raw() == nil {
		t.Fatal("Raw() mismatch")
	}
	if tokens, err := service.JoinToken(context.Background()); err != nil || tokens["worker"] != "w" {
		t.Fatalf("JoinToken = %+v, %v", tokens, err)
	}
	f.failWith(http.MethodGet, "/swarm", "swarm failed")
	if !service.CheckAvailability(context.Background()) {
		// 详情接口失败时可用性应变为 false
	} else {
		t.Fatal("unavailable swarm reported as available")
	}
	if _, err := service.JoinToken(context.Background()); err == nil || !strings.Contains(err.Error(), "获取加入令牌失败") {
		t.Fatalf("JoinToken error = %v", err)
	}
	if _, err := service.Info(context.Background()); err == nil || !strings.Contains(err.Error(), "获取 Swarm 信息失败") {
		t.Fatalf("Info error = %v", err)
	}
}

func TestEmptyListsSkipEnrichment(t *testing.T) {
	t.Run("services", func(t *testing.T) {
		s, f := newServiceFake(t)
		f.reply(http.MethodGet, "/services", `[]`)
		if services, err := s.ServiceList(context.Background()); err != nil || services == nil || len(services) != 0 {
			t.Fatalf("ServiceList = %+v, %v", services, err)
		}
		for _, path := range []string{"/tasks", "/networks"} {
			if count := f.requestCount(http.MethodGet, path); count != 0 {
				t.Errorf("GET %s requested %d times", path, count)
			}
		}
	})

	t.Run("tasks", func(t *testing.T) {
		s, f := newServiceFake(t)
		f.reply(http.MethodGet, "/tasks", `[]`)
		if tasks, err := s.TaskList(context.Background(), "s1"); err != nil || tasks == nil || len(tasks) != 0 {
			t.Fatalf("TaskList = %+v, %v", tasks, err)
		}
		for _, path := range []string{"/services", "/nodes"} {
			if count := f.requestCount(http.MethodGet, path); count != 0 {
				t.Errorf("GET %s requested %d times", path, count)
			}
		}
	})
}

func TestServiceListInspectCreateActionAndLogs(t *testing.T) {
	s, f := newServiceFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/services", `[{"ID":"s1","Spec":{"Name":"web","Mode":{"Replicated":{"Replicas":2}},"TaskTemplate":{"ContainerSpec":{"Image":"nginx"},"Networks":[{"Target":"net-full-id-123456"},{"Target":"net-full-id-123456"}]}},"Endpoint":{"Ports":[{"Protocol":"tcp","TargetPort":80,"PublishedPort":8080,"PublishMode":"ingress"}]}}]`)
	f.reply(http.MethodGet, "/networks", `[{"ID":"net-full-id-123456","Name":"sdnet","Driver":"overlay"}]`)
	f.reply(http.MethodGet, "/tasks", `[{"ID":"t1","ServiceID":"s1","Status":{"State":"running"}}]`)
	list, err := s.ServiceList(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "web" || list[0].Image != "nginx" || list[0].RunningTasks != 1 || len(list[0].Ports) != 1 || len(list[0].Networks) != 1 || list[0].Networks[0] != "sdnet" {
		t.Fatalf("ServiceList = %+v, %v", list, err)
	}
	// 网络列表不可用时回退原始网络 ID，不影响服务列表查询
	f.failWith(http.MethodGet, "/networks", "networks failed")
	fallbackList, err := s.ServiceList(ctx)
	if err != nil || len(fallbackList) != 1 || len(fallbackList[0].Networks) != 1 || fallbackList[0].Networks[0] != "net-full-id-123456" {
		t.Fatalf("ServiceList fallback = %+v, %v", fallbackList, err)
	}
	f.clear("GET /networks")
	f.failWith(http.MethodGet, "/services", "services failed")
	if _, err := s.ServiceList(ctx); err == nil || !strings.Contains(err.Error(), "获取服务列表失败") {
		t.Fatalf("ServiceList error = %v", err)
	}
	f.clear("GET /services")
	f.reply(http.MethodGet, "/services/s1", `{"ID":"s1","Spec":{"Name":"web","TaskTemplate":{"ContainerSpec":{"Image":"nginx"}}},"Endpoint":{"VirtualIPs":[{"NetworkID":"net-full-id-123456"}]}}`)
	detail, err := s.ServiceInspect(ctx, "s1")
	if err != nil || detail == nil || detail.ID != "s1" || detail.RunningTasks != 1 || len(detail.Networks) != 1 || detail.Networks[0] != "sdnet" {
		t.Fatalf("ServiceInspect = %+v, %v", detail, err)
	}
	if _, err := s.ServiceInspect(ctx, ""); err == nil {
		t.Fatal("empty service ID accepted")
	}
	f.failWith(http.MethodGet, "/services/s1", "inspect failed")
	if _, err := s.ServiceInspect(ctx, "s1"); err == nil {
		t.Fatal("ServiceInspect error ignored")
	}
	f.clear("GET /services/s1")
	f.reply(http.MethodPost, "/services/create", `{"ID":"s2"}`)
	if _, err := s.ServiceCreate(ctx, ServiceSpec{}); err == nil || !strings.Contains(err.Error(), "服务名称不能为空") {
		t.Fatalf("empty name = %v", err)
	}
	if _, err := s.ServiceCreate(ctx, ServiceSpec{Name: "demo"}); err == nil || !strings.Contains(err.Error(), "镜像名称不能为空") {
		t.Fatalf("empty image = %v", err)
	}
	replicas := uint64(3)
	if id, err := s.ServiceCreate(ctx, ServiceSpec{Name: "demo", Image: "alpine", Replicas: &replicas}); err != nil || id != "s2" {
		t.Fatalf("ServiceCreate = %q, %v", id, err)
	}
	f.failWith(http.MethodPost, "/services/create", "create failed")
	if _, err := s.ServiceCreate(ctx, ServiceSpec{Name: "demo", Image: "alpine"}); err == nil || !strings.Contains(err.Error(), "创建服务失败") {
		t.Fatalf("create error = %v", err)
	}
	if err := s.ServiceAction(ctx, "", "scale", nil); err == nil || !strings.Contains(err.Error(), "服务 ID 不能为空") {
		t.Fatalf("empty id = %v", err)
	}
	if err := s.ServiceAction(ctx, "s1", "", nil); err == nil || !strings.Contains(err.Error(), "操作类型不能为空") {
		t.Fatalf("empty action = %v", err)
	}
	f.failWith(http.MethodDelete, "/services/s1", "remove failed")
	if err := s.ServiceAction(ctx, "s1", "remove", nil); err == nil || !strings.Contains(err.Error(), "服务操作 remove 失败") {
		t.Fatalf("action error = %v", err)
	}
	f.clear("DELETE /services/s1")
	if err := s.ServiceAction(ctx, "s1", "remove", nil); err != nil {
		t.Fatalf("ServiceAction: %v", err)
	}
	f.reply(http.MethodGet, "/services/s1/logs", string(stdcopyFrame("log line")))
	if logs, err := s.ServiceLogs(ctx, "s1", "20"); err != nil || len(logs) != 1 || logs[0] != "log line" {
		t.Fatalf("ServiceLogs = %+v, %v", logs, err)
	}
	if _, err := s.ServiceLogs(ctx, "", ""); err == nil {
		t.Fatal("empty service ID accepted")
	}
	f.failWith(http.MethodGet, "/services/s1/logs", "logs failed")
	if _, err := s.ServiceLogs(ctx, "s1", ""); err == nil || !strings.Contains(err.Error(), "获取服务日志失败") {
		t.Fatalf("logs error = %v", err)
	}
	var buf bytes.Buffer
	s.ServiceLogsStream(ctx, &buf, "s1", "")
	if !strings.Contains(buf.String(), "获取服务日志失败") {
		t.Fatalf("stream error = %q", buf.String())
	}
	f.clear("GET /services/s1/logs")
	buf.Reset()
	s.ServiceLogsStream(ctx, &buf, "s1", "")
	if !strings.Contains(buf.String(), "log line") {
		t.Fatalf("stream output = %q", buf.String())
	}
}

func TestNodeOperationsAndTasks(t *testing.T) {
	s, f := newServiceFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/services", `[{"ID":"s1","Spec":{"Name":"web"}}]`)
	f.reply(http.MethodGet, "/nodes", `[{"ID":"n1","Version":{"Index":3},"Spec":{"Role":"manager","Availability":"active"},"Description":{"Hostname":"node-1","Engine":{"EngineVersion":"28.0"},"Platform":{"OS":"linux","Architecture":"amd64"},"Resources":{"NanoCPUs":4000000000,"MemoryBytes":8192}},"Status":{"State":"ready","Addr":"10.0.0.1"},"ManagerStatus":{"Leader":true}}]`)
	nodes, err := s.NodeList(ctx)
	if err != nil || len(nodes) != 1 || nodes[0].Hostname != "node-1" || !nodes[0].Leader || nodes[0].Role != "manager" {
		t.Fatalf("NodeList = %+v, %v", nodes, err)
	}
	f.failWith(http.MethodGet, "/nodes", "nodes failed")
	if _, err := s.NodeList(ctx); err == nil || !strings.Contains(err.Error(), "获取节点列表失败") {
		t.Fatalf("NodeList error = %v", err)
	}
	f.clear("GET /nodes")
	f.reply(http.MethodGet, "/nodes/n1", `{"ID":"n1","Version":{"Index":3},"Spec":{"Role":"manager","Labels":{"role":"db"}},"Description":{"Hostname":"node-1"}}`)
	detail, err := s.NodeInspect(ctx, "n1")
	if err != nil || detail == nil || detail.Version != 3 || detail.CPUs != 0 || detail.Labels["role"] != "db" {
		t.Fatalf("NodeInspect = %+v, %v", detail, err)
	}
	if _, err := s.NodeInspect(ctx, ""); err == nil {
		t.Fatal("empty node ID accepted")
	}
	f.failWith(http.MethodGet, "/nodes/n1", "node failed")
	if _, err := s.NodeInspect(ctx, "n1"); err == nil {
		t.Fatal("NodeInspect error ignored")
	}
	f.clear("GET /nodes/n1")
	if err := s.NodeAction(ctx, "", "drain"); err == nil || !strings.Contains(err.Error(), "节点 ID 不能为空") {
		t.Fatalf("empty node id = %v", err)
	}
	if err := s.NodeAction(ctx, "n1", ""); err == nil || !strings.Contains(err.Error(), "操作类型不能为空") {
		t.Fatalf("empty node action = %v", err)
	}
	f.failWith(http.MethodDelete, "/nodes/n1", "remove failed")
	if err := s.NodeAction(ctx, "n1", "remove"); err == nil || !strings.Contains(err.Error(), "节点操作 remove 失败") {
		t.Fatalf("NodeAction error = %v", err)
	}
	f.clear("DELETE /nodes/n1")
	if err := s.NodeAction(ctx, "n1", "remove"); err != nil {
		t.Fatalf("NodeAction: %v", err)
	}
	version := uint64(3)
	for _, tt := range []struct {
		req  NodeLabelUpdate
		want string
	}{
		{NodeLabelUpdate{}, "节点版本和标签不能为空"},
		{NodeLabelUpdate{Version: &version}, "节点版本和标签不能为空"},
		{NodeLabelUpdate{Version: &version, Labels: map[string]string{" bad ": "v"}}, "标签键不能为空或包含首尾空白"},
		{NodeLabelUpdate{Version: &version, Labels: map[string]string{string([]byte{0xff}): "v"}}, "有效的 UTF-8"},
		{NodeLabelUpdate{Version: &version, Labels: map[string]string{"k": string([]byte{0xff})}}, "有效的 UTF-8"},
	} {
		if err := s.NodeLabelUpdate(ctx, "n1", tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("validation = %v, want %q", err, tt.want)
		}
	}
	if err := s.NodeLabelUpdate(ctx, "", NodeLabelUpdate{Version: &version, Labels: map[string]string{}}); err == nil {
		t.Fatal("empty node ID accepted")
	}
	if err := s.NodeLabelUpdate(ctx, "n1", NodeLabelUpdate{Version: &version, Labels: map[string]string{"role": "db"}}); err != nil {
		t.Fatalf("NodeLabelUpdate: %v", err)
	}
	f.failWith(http.MethodPost, "/nodes/n1/update", "update failed")
	if err := s.NodeLabelUpdate(ctx, "n1", NodeLabelUpdate{Version: &version, Labels: map[string]string{}}); err == nil || !strings.Contains(err.Error(), "更新节点标签失败") {
		t.Fatalf("label update error = %v", err)
	}
	f.clear("POST /nodes/n1/update")
	f.reply(http.MethodGet, "/tasks", `[{"ID":"t1","ServiceID":"s1","NodeID":"n1","Status":{"State":"running"}},{"ID":"t2","ServiceID":"","NodeID":"n1","Status":{"State":"running"}},{"ID":"t3","ServiceID":"s1","NodeID":"other","Status":{"State":"running"}}]`)
	services, err := s.NodeServiceList(ctx, "n1")
	if err != nil || len(services) != 1 || services[0].ID != "s1" || services[0].RunningTasks != 1 {
		t.Fatalf("NodeServiceList = %+v, %v", services, err)
	}
	if _, err := s.NodeServiceList(ctx, ""); err == nil {
		t.Fatal("empty node ID accepted")
	}
	f.failWith(http.MethodGet, "/nodes/n1", "node failed")
	if _, err := s.NodeServiceList(ctx, "n1"); err == nil || !strings.Contains(err.Error(), "获取节点详情失败") {
		t.Fatalf("NodeServiceList inspect error = %v", err)
	}
	f.clear("GET /nodes/n1")
	f.failWith(http.MethodGet, "/tasks", "tasks failed")
	if _, err := s.NodeServiceList(ctx, "n1"); err == nil || !strings.Contains(err.Error(), "获取节点任务失败") {
		t.Fatalf("NodeServiceList task error = %v", err)
	}
	f.clear("GET /tasks")
	f.failWith(http.MethodGet, "/services", "services failed")
	if _, err := s.NodeServiceList(ctx, "n1"); err == nil || !strings.Contains(err.Error(), "获取服务列表失败") {
		t.Fatalf("NodeServiceList service error = %v", err)
	}
	f.clear("GET /services")
	f.reply(http.MethodGet, "/tasks", `[]`)
	if empty, err := s.NodeServiceList(ctx, "n1"); err != nil || len(empty) != 0 {
		t.Fatalf("empty node services = %+v, %v", empty, err)
	}
	f.reply(http.MethodGet, "/tasks", `[{"ID":"t1","ServiceID":"s1","NodeID":"n1","Status":{"State":"running"},"Spec":{"ContainerSpec":{"Image":"nginx"}}}]`)
	if tasks, err := s.TaskList(ctx, "s1"); err != nil || len(tasks) != 1 || tasks[0].ServiceName != "web" || tasks[0].NodeName != "node-1" || tasks[0].Image != "nginx" {
		t.Fatalf("TaskList = %+v, %v", tasks, err)
	}
	f.failWith(http.MethodGet, "/tasks", "tasks failed")
	if _, err := s.TaskList(ctx, "s1"); err == nil || !strings.Contains(err.Error(), "获取任务列表失败") {
		t.Fatalf("TaskList error = %v", err)
	}
}

func TestResolveServiceNetworks(t *testing.T) {
	var service swarm.Service
	service.Endpoint.VirtualIPs = []swarm.EndpointVirtualIP{{NetworkID: "vip-network"}}
	service.Spec.TaskTemplate.Networks = []swarm.NetworkAttachmentConfig{
		{},
		{Target: "aaaaaaaaaaaa-full"},
		{Target: "bbbbbbbbbbbb-full"},
		{Target: "alias"},
		{Target: "unknown"},
	}
	names := map[string]string{
		"aaaaaaaaaaaa-full": "frontend",
		"aaaaaaaaaaaa":      "ignored-short-name",
		"bbbbbbbbbbbb":      "backend",
		"alias":             "frontend",
	}
	if got, want := resolveServiceNetworks(service, names), []string{"frontend", "backend", "unknown"}; !slices.Equal(got, want) {
		t.Fatalf("service networks = %v, want %v", got, want)
	}
	service.Spec.TaskTemplate.Networks = []swarm.NetworkAttachmentConfig{{}}
	if got, want := resolveServiceNetworks(service, names), []string{"vip-network"}; !slices.Equal(got, want) {
		t.Fatalf("fallback networks = %v, want %v", got, want)
	}
}

func TestServiceRawConversionHelpers(t *testing.T) {
	replicas := uint64(4)
	raw := swarm.Service{
		ID: "s1", CreatedAt: time.Unix(1000, 0), UpdatedAt: time.Unix(2000, 0),
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "web", Labels: map[string]string{"app": "demo"}},
			Mode:        swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
			TaskTemplate: swarm.TaskSpec{
				ContainerSpec: &swarm.ContainerSpec{
					Image: "nginx", Env: []string{"A=1"}, Args: []string{"-g"},
					Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: "data", Target: "/data", ReadOnly: true}},
				},
				Networks:  []swarm.NetworkAttachmentConfig{{Target: "frontend"}},
				Placement: &swarm.Placement{Constraints: []string{"node.role==manager"}},
			},
		},
		Endpoint: swarm.Endpoint{Ports: []swarm.PortConfig{
			{Protocol: swarm.PortConfigProtocolTCP, TargetPort: 80, PublishedPort: 8080, PublishMode: swarm.PortConfigPublishModeIngress},
			{},
		}},
		UpdateStatus: &swarm.UpdateStatus{State: swarm.UpdateStatePaused, Message: "waiting"},
	}
	info := serviceInfoFromRaw(raw, 3, nil)
	if info.ID != "s1" || info.Mode != "replicated" || info.Replicas == nil || *info.Replicas != 4 || info.RunningTasks != 3 || len(info.Ports) != 1 || info.Ports[0].PublishMode != "ingress" || len(info.Networks) != 1 || info.Networks[0] != "frontend" {
		t.Fatalf("serviceInfoFromRaw = %+v", info)
	}
	if info.CreatedAt == "" || info.UpdatedAt == "" {
		t.Fatal("timestamps were not formatted")
	}
	detail := serviceDetailFromRaw(raw, 2, nil)
	if detail.Name != "web" || detail.Env[0] != "A=1" || detail.Args[0] != "-g" || detail.Labels["app"] != "demo" || len(detail.Mounts) != 1 || !detail.Mounts[0].ReadOnly || detail.Networks[0] != "frontend" || detail.Constraints[0] != "node.role==manager" || detail.UpdateState != "paused" || detail.UpdateMessage != "waiting" {
		t.Fatalf("serviceDetailFromRaw = %+v", detail)
	}
	global := swarm.Service{ID: "s2", Spec: swarm.ServiceSpec{Mode: swarm.ServiceMode{Global: &swarm.GlobalService{}}}}
	if got := serviceInfoFromRaw(global, 0, nil); got.Mode != "global" || got.Replicas != nil || got.Ports != nil || got.Networks != nil {
		t.Fatalf("global service = %+v", got)
	}
	if got := serviceDetailFromRaw(global, 0, nil); got.Env != nil || got.Mounts != nil || got.Networks != nil || got.Constraints != nil {
		t.Fatalf("empty detail = %+v", got)
	}
	replicas = 0
	req := ServiceSpec{
		Name: "demo", Image: "alpine", Mode: "global", Replicas: &replicas,
		Env: []string{"A=1"}, Args: []string{"sh"}, Labels: map[string]string{"app": "demo"},
		Networks: []string{"frontend"}, Constraints: []string{"node.role==worker"},
		Ports: []ServicePort{
			{Protocol: "UDP", PublishMode: "HOST", TargetPort: 53, PublishedPort: 5353},
			{Protocol: "tcp", TargetPort: 80},
		},
		Mounts: []ServiceMount{{Type: "volume", Source: "data", Target: "/data"}, {Type: "bind", Source: "/etc", Target: "/etc", ReadOnly: true}},
	}
	spec := serviceSpecToRaw(req)
	if spec.TaskTemplate.ContainerSpec.Image != "alpine" || spec.Mode.Replicated != nil || spec.Mode.Global == nil {
		t.Fatalf("global spec = %+v", spec)
	}
	if spec.EndpointSpec.Ports[0].Protocol != swarm.PortConfigProtocolUDP || spec.EndpointSpec.Ports[0].PublishMode != swarm.PortConfigPublishModeHost || spec.EndpointSpec.Ports[1].PublishMode != swarm.PortConfigPublishModeIngress {
		t.Fatalf("port conversion = %+v", spec.EndpointSpec.Ports)
	}
	if spec.TaskTemplate.ContainerSpec.Mounts[0].Type != mount.TypeVolume || spec.TaskTemplate.ContainerSpec.Mounts[1].Type != mount.TypeBind || spec.TaskTemplate.Networks[0].Target != "frontend" || spec.TaskTemplate.Placement == nil {
		t.Fatalf("spec conversion = %+v", spec.TaskTemplate)
	}
	req.Mode, req.Replicas, req.Constraints = "replicated", nil, nil
	if got := serviceSpecToRaw(req); got.Mode.Replicated == nil || *got.Mode.Replicated.Replicas != 1 || got.TaskTemplate.Placement != nil {
		t.Fatalf("default replicas = %+v", got.Mode)
	}
	node := swarm.Node{
		ID: "n1", Version: swarm.Version{Index: 7},
		Description: swarm.NodeDescription{
			Hostname: "node-1", Engine: swarm.EngineDescription{EngineVersion: "28.0"},
			Platform:  swarm.Platform{OS: "linux", Architecture: "amd64"},
			Resources: swarm.Resources{NanoCPUs: 4e9, MemoryBytes: 8 << 30},
		},
		Spec:          swarm.NodeSpec{Role: swarm.NodeRoleManager, Availability: swarm.NodeAvailabilityActive, Labels: map[string]string{"role": "db"}},
		Status:        swarm.NodeStatus{State: swarm.NodeStateReady, Addr: "10.0.0.1"},
		ManagerStatus: &swarm.ManagerStatus{Leader: true},
	}
	ni := nodeInfoFromRaw(node)
	if ni.Hostname != "node-1" || ni.EngineVersion != "28.0" || ni.Addr != "10.0.0.1" || !ni.Leader || ni.State != "ready" {
		t.Fatalf("nodeInfoFromRaw = %+v", ni)
	}
	nd := nodeDetailFromRaw(node)
	if nd.Version != 7 || nd.CPUs != 4 || nd.MemoryBytes != 8<<30 || nd.Labels["role"] != "db" || nd.OS != "linux" || nd.Architecture != "amd64" {
		t.Fatalf("nodeDetailFromRaw = %+v", nd)
	}
	tasks := tasksFromRaw([]swarm.Task{
		{ID: "t1", ServiceID: "s1", NodeID: "n1", Slot: 1, Spec: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{Image: "nginx"}}, Status: swarm.TaskStatus{State: swarm.TaskStateRunning, Message: "ok", Err: "none"}},
		{ID: "t2"},
	}, []swarm.Service{{ID: "s1", Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "web"}}}}, []swarm.Node{{ID: "n1", Description: swarm.NodeDescription{Hostname: "node-1"}}})
	if len(tasks) != 2 || tasks[0].ServiceName != "web" || tasks[0].NodeName != "node-1" || tasks[0].Image != "nginx" || tasks[0].Message != "ok" || tasks[0].Err != "none" || tasks[1].Image != "" {
		t.Fatalf("tasksFromRaw = %+v", tasks)
	}
}

func TestLocalTaskSourceRead(t *testing.T) {
	_, f := newServiceFake(t)
	ctx := context.Background()
	if _, err := LocalTaskSourceRead(ctx, nil, false); err == nil || !strings.Contains(err.Error(), "Docker 不可用") {
		t.Fatalf("nil engine = %v", err)
	}
	engine, err := docker.NewDockerService(&docker.DockerConfig{Host: "tcp://" + strings.TrimPrefix(f.server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	f.reply(http.MethodGet, "/info", `{"ID":"daemon"}`)
	source, err := LocalTaskSourceRead(ctx, engine, false)
	if err != nil || source == nil || source.NodeID != "" || len(source.Containers) != 0 {
		t.Fatalf("non-swarm engine = %+v, %v", source, err)
	}
	f.reply(http.MethodGet, "/info", `{"ID":"daemon","Swarm":{"NodeID":"n1"}}`)
	f.reply(http.MethodGet, "/containers/json", `[{"Id":"c1"}]`)
	source, err = LocalTaskSourceRead(ctx, engine, true)
	if err != nil || source.NodeID != "n1" || len(source.Containers) != 1 {
		t.Fatalf("swarm engine = %+v, %v", source, err)
	}
	f.failWith(http.MethodGet, "/info", "info failed")
	if _, err := LocalTaskSourceRead(ctx, engine, true); err == nil {
		t.Fatal("info error ignored")
	}
	f.clear("GET /info")
	f.failWith(http.MethodGet, "/containers/json", "containers failed")
	if _, err := LocalTaskSourceRead(ctx, engine, true); err == nil {
		t.Fatal("container list error ignored")
	}
}
