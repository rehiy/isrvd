package swarm

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/errdefs"
)

func swarmLogFrame(text string) []byte {
	buf := make([]byte, 8+len(text))
	buf[0] = 1
	binary.BigEndian.PutUint32(buf[4:], uint32(len(text)))
	copy(buf[8:], text)
	return buf
}

func serviceSpec() swarm.ServiceSpec {
	replicas := uint64(2)
	return swarm.ServiceSpec{
		Annotations: swarm.Annotations{Name: "web"},
		Mode:        swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
		TaskTemplate: swarm.TaskSpec{
			ForceUpdate:   1,
			ContainerSpec: &swarm.ContainerSpec{Image: "nginx:latest"},
		},
	}
}

const serviceJSON = `{"ID":"s1","Version":{"Index":2},"Spec":{"Name":"web","Mode":{"Replicated":{"Replicas":2}},"TaskTemplate":{"ForceUpdate":1,"ContainerSpec":{"Image":"nginx@sha256:abc"}}}}`

func TestSwarmClientInfoAndJoinToken(t *testing.T) {
	s, f := newSwarmDaemonFake(t)
	ctx := context.Background()
	if s.Client() == nil {
		t.Fatal("Client() returned nil")
	}
	f.reply(http.MethodGet, "/swarm", swarmReply{Body: `{"ID":"cluster","CreatedAt":"2024-01-02T03:04:05Z","JoinTokens":{"Worker":"w","Manager":"m"}}`})
	tokens, err := s.JoinToken(ctx)
	if err != nil || tokens["worker"] != "w" || tokens["manager"] != "m" {
		t.Fatalf("JoinToken = %+v, %v", tokens, err)
	}
	f.reply(http.MethodGet, "/nodes", swarmReply{Body: `[{"ID":"n1","Spec":{"Role":"manager"},"Description":{"Engine":{"EngineVersion":"29.1.3"}}},{"ID":"n2","Spec":{"Role":"worker"},"Description":{"Engine":{"EngineVersion":"28.5.2"}}}]`})
	f.reply(http.MethodGet, "/services", swarmReply{Body: `[{"ID":"s1"}]`})
	f.reply(http.MethodGet, "/tasks", swarmReply{Body: `[{"ID":"t1"}]`})
	info, err := s.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if versions, ok := info["versions"].([]string); !ok || !slices.Equal(versions, []string{"28.5.2", "29.1.3"}) {
		t.Fatalf("Info versions = %v", info["versions"])
	}
	for key, want := range map[string]any{
		"clusterID": "cluster", "createdAt": "2024-01-02T03:04:05Z",
		"nodes": 2, "managers": 1, "workers": 1, "services": 1, "tasks": 1,
	} {
		if info[key] != want {
			t.Fatalf("Info[%q] = %v, want %v", key, info[key], want)
		}
	}
	f.errorReply(http.MethodGet, "/swarm", "swarm failed")
	if _, err := s.JoinToken(ctx); err == nil {
		t.Fatal("JoinToken ignored SwarmInspect error")
	}
	if _, err := s.Info(ctx); err == nil {
		t.Fatal("Info ignored SwarmInspect error")
	}
	f.reply(http.MethodGet, "/swarm", swarmReply{Body: `{"ID":"cluster"}`})
	f.errorReply(http.MethodGet, "/nodes", "nodes failed")
	f.errorReply(http.MethodGet, "/services", "services failed")
	f.errorReply(http.MethodGet, "/tasks", "tasks failed")
	info, err = s.Info(ctx)
	if err != nil || info["nodes"] != 0 || info["services"] != 0 || info["tasks"] != 0 {
		t.Fatalf("Info with failing lists = %+v, %v", info, err)
	}
}

func TestNodeActionsAndLabels(t *testing.T) {
	s, f := newSwarmDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/nodes", swarmReply{Body: `[{"ID":"n1","Version":{"Index":3},"Spec":{"Role":"manager"}}]`})
	nodes, err := s.NodeList(ctx)
	if err != nil || len(nodes) != 1 || nodes[0].ID != "n1" {
		t.Fatalf("NodeList = %+v, %v", nodes, err)
	}
	f.errorReply(http.MethodGet, "/nodes", "nodes failed")
	if _, err := s.NodeList(ctx); err == nil {
		t.Fatal("NodeList error ignored")
	}
	f.reply(http.MethodGet, "/nodes/n1", swarmReply{Body: `{"ID":"n1","Version":{"Index":3},"Spec":{"Role":"manager","Availability":"active"}}`})
	for action, want := range map[string]string{
		"drain": "drain", "active": "active", "pause": "pause",
	} {
		if err := s.NodeAction(ctx, "n1", action); err != nil {
			t.Fatalf("NodeAction(%q): %v", action, err)
		}
		req := f.last(http.MethodPost, "/nodes/n1/update")
		if !strings.Contains(req.Query, "version=3") || !strings.Contains(req.Body, want) {
			t.Fatalf("NodeAction(%q) request = %q %q", action, req.Query, req.Body)
		}
	}
	if err := s.NodeAction(ctx, "n1", "remove"); err != nil {
		t.Fatalf("NodeAction(remove): %v", err)
	}
	if len(f.requests(http.MethodDelete, "/nodes/n1")) != 1 {
		t.Fatal("node removal was not requested")
	}
	if err := s.NodeAction(ctx, "n1", "unknown"); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("unknown action = %v", err)
	}
	node, err := s.NodeInspect(ctx, "n1")
	if err != nil || node.ID != "n1" || node.Spec.Availability != swarm.NodeAvailabilityActive {
		t.Fatalf("NodeInspect = %+v, %v", node, err)
	}
	if err := s.NodeLabelUpdate(ctx, "n1", 3, map[string]string{"role": "db"}); err != nil {
		t.Fatalf("NodeLabelUpdate: %v", err)
	}
	if body := f.last(http.MethodPost, "/nodes/n1/update").Body; !strings.Contains(body, `"role":"db"`) {
		t.Fatalf("labels = %q", body)
	}
	if err := s.NodeLabelUpdate(ctx, "n1", 99, nil); !errdefs.IsConflict(err) {
		t.Fatalf("stale version = %v", err)
	}
	f.errorReply(http.MethodGet, "/nodes/n1", "node inspect failed")
	if _, err := s.NodeInspect(ctx, "n1"); err == nil {
		t.Fatal("NodeInspect error ignored")
	}
	if err := s.NodeAction(ctx, "n1", "drain"); err == nil {
		t.Fatal("NodeAction ignored inspect error")
	}
	if err := s.NodeLabelUpdate(ctx, "n1", 3, nil); err == nil {
		t.Fatal("NodeLabelUpdate ignored inspect error")
	}
	f.reply(http.MethodGet, "/nodes/n1", swarmReply{Body: `{"ID":"n1","Version":{"Index":3}}`})
	f.errorReply(http.MethodPost, "/nodes/n1/update", "node update failed")
	if err := s.NodeAction(ctx, "n1", "drain"); err == nil {
		t.Fatal("NodeAction ignored update error")
	}
	if err := s.NodeLabelUpdate(ctx, "n1", 3, nil); err == nil {
		t.Fatal("NodeLabelUpdate ignored update error")
	}
	f.errorReply(http.MethodDelete, "/nodes/n1", "node remove failed")
	if err := s.NodeAction(ctx, "n1", "remove"); err == nil {
		t.Fatal("NodeAction ignored remove error")
	}
}

func TestServiceListInspectAndTasks(t *testing.T) {
	s, f := newSwarmDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/services", swarmReply{Body: `[{"ID":"s1","Spec":{"Name":"web"}}]`})
	services, err := s.ServiceList(ctx)
	if err != nil || len(services) != 1 || services[0].ID != "s1" {
		t.Fatalf("ServiceList = %+v, %v", services, err)
	}
	if got, err := s.ServiceListByLabel(ctx, "app", "web"); err != nil || len(got) != 1 {
		t.Fatalf("ServiceListByLabel = %+v, %v", got, err)
	}
	if q := f.last(http.MethodGet, "/services").Query; !strings.Contains(q, "app") || !strings.Contains(q, "web") {
		t.Fatalf("label filter = %q", q)
	}
	f.errorReply(http.MethodGet, "/services", "services failed")
	if _, err := s.ServiceList(ctx); err == nil {
		t.Fatal("ServiceList error ignored")
	}
	if _, err := s.ServiceListByLabel(ctx, "app", "web"); err == nil {
		t.Fatal("ServiceListByLabel error ignored")
	}
	f.reply(http.MethodGet, "/services/s1", swarmReply{Body: serviceJSON})
	svc, err := s.ServiceInspect(ctx, "s1")
	if err != nil || svc.ID != "s1" || svc.Spec.Mode.Replicated.Replicas == nil {
		t.Fatalf("ServiceInspect = %+v, %v", svc, err)
	}
	if q := f.last(http.MethodGet, "/services/s1").Query; !strings.Contains(q, "insertDefaults=true") {
		t.Fatalf("inspect query = %q", q)
	}
	raw, err := s.ServiceInspectRaw(ctx, "s1")
	if err != nil || raw.ID != "s1" {
		t.Fatalf("ServiceInspectRaw = %+v, %v", raw, err)
	}
	if q := f.last(http.MethodGet, "/services/s1").Query; !strings.Contains(q, "insertDefaults=false") {
		t.Fatalf("raw inspect query = %q", q)
	}
	f.errorReply(http.MethodGet, "/services/s1", "inspect failed")
	if _, err := s.ServiceInspect(ctx, "s1"); err == nil {
		t.Fatal("ServiceInspect error ignored")
	}
	if _, err := s.ServiceInspectRaw(ctx, "s1"); err == nil {
		t.Fatal("ServiceInspectRaw error ignored")
	}
	f.reply(http.MethodGet, "/tasks", swarmReply{Body: `[{"ID":"t1","ServiceID":"s1","Status":{"State":"running"}},{"ID":"t2","ServiceID":"s1","Status":{"State":"failed"}},{"ID":"t3","ServiceID":"s2","Status":{"State":"running"}}]`})
	running := s.ServiceRunningTasksMap(ctx)
	if running["s1"] != 1 || running["s2"] != 1 {
		t.Fatalf("ServiceRunningTasksMap = %+v", running)
	}
	if got := s.ServiceRunningTasks(ctx, "s1"); got != 2 {
		t.Fatalf("ServiceRunningTasks = %d, want 2 running tasks from the fake daemon", got)
	}
	if q := f.last(http.MethodGet, "/tasks").Query; !strings.Contains(q, "s1") {
		t.Fatalf("task filter = %q", q)
	}
	tasks, err := s.TaskList(ctx, "s2")
	if err != nil || len(tasks) != 3 {
		t.Fatalf("TaskList = %+v, %v", tasks, err)
	}
	if _, err := s.TaskList(ctx, ""); err != nil {
		t.Fatalf("TaskList without filter: %v", err)
	}
	if _, err := s.NodeTaskList(ctx, "n1"); err != nil {
		t.Fatalf("NodeTaskList: %v", err)
	}
	if q := f.last(http.MethodGet, "/tasks").Query; !strings.Contains(q, "n1") {
		t.Fatalf("node task filter = %q", q)
	}
	f.errorReply(http.MethodGet, "/tasks", "tasks failed")
	if _, err := s.TaskList(ctx, ""); err == nil {
		t.Fatal("TaskList error ignored")
	}
	if got := s.ServiceRunningTasksMap(ctx); len(got) != 0 {
		t.Fatalf("failed TaskList produced a nonempty map: %+v", got)
	}
	if got := s.ServiceRunningTasks(ctx, "s1"); got != 0 {
		t.Fatalf("failed TaskList counted tasks: %d", got)
	}
	if _, err := s.NodeTaskList(ctx, "n1"); err == nil {
		t.Fatal("NodeTaskList error ignored")
	}
}

func TestServiceActionsCreateAndUpdate(t *testing.T) {
	s, f := newSwarmDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/services/s1", swarmReply{Body: serviceJSON})
	f.reply(http.MethodPost, "/services/s1/update", swarmReply{Body: `{"Warnings":["scaled"]}`})
	replicas := uint64(5)
	if err := s.ServiceAction(ctx, "s1", "scale", &replicas); err != nil {
		t.Fatalf("ServiceAction(scale): %v", err)
	}
	if body := f.last(http.MethodPost, "/services/s1/update").Body; !strings.Contains(body, `"Replicas":5`) {
		t.Fatalf("scale body = %q", body)
	}
	if err := s.ServiceAction(ctx, "s1", "scale", nil); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("scale without replicas = %v", err)
	}
	f.reply(http.MethodGet, "/services/s1", swarmReply{Body: `{"ID":"s1","Version":{"Index":2},"Spec":{"Mode":{"Global":{}}}}`})
	if err := s.ServiceAction(ctx, "s1", "scale", &replicas); err == nil || !strings.Contains(err.Error(), "replicated") {
		t.Fatalf("global scale = %v", err)
	}
	f.errorReply(http.MethodGet, "/services/s1", "inspect failed")
	if err := s.ServiceAction(ctx, "s1", "scale", &replicas); err == nil {
		t.Fatal("scale ignored inspect error")
	}
	f.reply(http.MethodGet, "/services/s1", swarmReply{Body: serviceJSON})
	f.errorReply(http.MethodPost, "/services/s1/update", "update failed")
	if err := s.ServiceAction(ctx, "s1", "scale", &replicas); err == nil {
		t.Fatal("scale ignored update error")
	}
	if err := s.ServiceAction(ctx, "s1", "force-update", nil); err == nil {
		t.Fatal("force-update ignored update error")
	}
	f.reply(http.MethodPost, "/services/s1/update", swarmReply{Body: `{"Warnings":["forced"]}`})
	if err := s.ServiceAction(ctx, "s1", "force-update", nil); err != nil {
		t.Fatalf("force-update: %v", err)
	}
	if body := f.last(http.MethodPost, "/services/s1/update").Body; !strings.Contains(body, `"ForceUpdate":2`) {
		t.Fatalf("force update body = %q", body)
	}
	if err := s.ServiceAction(ctx, "s1", "remove", nil); err != nil {
		t.Fatalf("ServiceAction(remove): %v", err)
	}
	if err := s.ServiceAction(ctx, "s1", "unknown", nil); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("unknown action = %v", err)
	}
	f.errorReply(http.MethodDelete, "/services/s1", "remove failed")
	if err := s.ServiceAction(ctx, "s1", "remove", nil); err == nil {
		t.Fatal("remove error ignored")
	}
	f.reply(http.MethodPost, "/services/create", swarmReply{Body: `{"ID":"s2","Warnings":["created"]}`})
	id, err := s.ServiceCreate(ctx, serviceSpec())
	if err != nil || id != "s2" {
		t.Fatalf("ServiceCreate = %q, %v", id, err)
	}
	if body := f.last(http.MethodPost, "/services/create").Body; !strings.Contains(body, "nginx") {
		t.Fatalf("create body = %q", body)
	}
	if header := f.last(http.MethodPost, "/services/create").Body; header == "" {
		t.Fatal("create body empty")
	}
	f.errorReply(http.MethodPost, "/services/create", "create failed")
	if _, err := s.ServiceCreate(ctx, serviceSpec()); err == nil {
		t.Fatal("create error ignored")
	}
	current := swarm.Service{ID: "s1", Version: swarm.Version{Index: 2}, Spec: serviceSpec()}
	current.Spec.TaskTemplate.ContainerSpec.Image = "nginx@sha256:abc"
	current.Spec.TaskTemplate.ContainerSpec.Env = []string{"B=2", "A=1"}
	f.reply(http.MethodPost, "/services/s1/update", swarmReply{Body: `{"Warnings":["updated"]}`})
	next := serviceSpec()
	next.TaskTemplate.ContainerSpec.Image = "nginx"
	next.TaskTemplate.ContainerSpec.Env = []string{"A=1", "B=2"}
	if err := s.ServiceUpdate(ctx, current, next, false, swarm.RegistryAuthFromSpec); err != nil {
		t.Fatalf("ServiceUpdate: %v", err)
	}
	if body := f.last(http.MethodPost, "/services/s1/update").Body; !strings.Contains(body, "nginx@sha256:abc") || !strings.Contains(body, `"B=2"`) {
		t.Fatalf("update normalization = %q", body)
	}
	if err := s.ServiceUpdate(ctx, current, next, true, swarm.RegistryAuthFromPreviousSpec); err != nil {
		t.Fatalf("ServiceUpdate(previous spec): %v", err)
	}
	f.errorReply(http.MethodPost, "/services/s1/update", "update failed")
	if err := s.ServiceUpdate(ctx, current, next, false, ""); err == nil {
		t.Fatal("ServiceUpdate error ignored")
	}
}

func TestServiceRemoveAndWait(t *testing.T) {
	s, f := newSwarmDaemonFake(t)
	ctx := context.Background()
	f.queueReplies(http.MethodGet, "/services/s1",
		swarmReply{Body: serviceJSON},
		swarmReply{Status: http.StatusNotFound, Body: `{"message":"service s1 not found"}`},
	)
	if err := s.ServiceRemoveAndWait(ctx, "s1", 2*time.Second); err != nil {
		t.Fatalf("ServiceRemoveAndWait: %v", err)
	}
	f.reply(http.MethodGet, "/services/s1", swarmReply{Body: serviceJSON})
	if err := s.ServiceRemoveAndWait(ctx, "s1", 0); err == nil || !strings.Contains(err.Error(), "移除超时") {
		t.Fatalf("timeout = %v", err)
	}
	f.reply(http.MethodDelete, "/services/s1", swarmReply{Status: http.StatusNotFound, Body: `{"message":"service s1 not found"}`})
	f.reply(http.MethodGet, "/services/s1", swarmReply{Status: http.StatusNotFound, Body: `{"message":"service s1 not found"}`})
	if err := s.ServiceRemoveAndWait(ctx, "s1", time.Second); err != nil {
		t.Fatalf("already removed: %v", err)
	}
	f.errorReply(http.MethodDelete, "/services/s1", "remove failed")
	if err := s.ServiceRemoveAndWait(ctx, "s1", time.Second); err == nil {
		t.Fatal("remove error ignored")
	}
	f.reply(http.MethodDelete, "/services/s1", swarmReply{Body: "{}"})
	f.errorReply(http.MethodGet, "/services/s1", "inspect failed")
	if err := s.ServiceRemoveAndWait(ctx, "s1", time.Second); err == nil {
		t.Fatal("inspect error ignored")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	f.reply(http.MethodGet, "/services/s1", swarmReply{Body: serviceJSON})
	if err := s.ServiceRemoveAndWait(cancelled, "s1", time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled wait = %v", err)
	}
}

func TestServiceLogsAndStream(t *testing.T) {
	s, f := newSwarmDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/services/s1/logs", swarmReply{Body: string(swarmLogFrame("hello"))})
	logs, err := s.ServiceLogs(ctx, "s1", "50")
	if err != nil || len(logs) != 1 || logs[0] != "hello" {
		t.Fatalf("ServiceLogs = %q, %v", logs, err)
	}
	if q := f.last(http.MethodGet, "/services/s1/logs").Query; !strings.Contains(q, "tail=50") {
		t.Fatalf("logs query = %q", q)
	}
	f.errorReply(http.MethodGet, "/services/s1/logs", "logs failed")
	if _, err := s.ServiceLogs(ctx, "s1", ""); err == nil {
		t.Fatal("ServiceLogs error ignored")
	}
	var buf bytes.Buffer
	s.ServiceLogsStream(ctx, &buf, "s1", "")
	if !strings.Contains(buf.String(), "获取服务日志失败") {
		t.Fatalf("stream error = %q", buf.String())
	}
	f.reply(http.MethodGet, "/services/s1/logs", swarmReply{Body: string(swarmLogFrame("streamed"))})
	buf.Reset()
	s.ServiceLogsStream(ctx, &buf, "s1", "")
	if !strings.Contains(buf.String(), "streamed") {
		t.Fatalf("stream output = %q", buf.String())
	}
}

func TestServiceSpecHelpersAndRegistryAuth(t *testing.T) {
	spec := serviceSpec()
	if got := serviceRegistryAuthSpec(spec); got != "auth" {
		t.Fatalf("registry auth = %q", got)
	}
	if got := serviceRegistryAuthSpec(swarm.ServiceSpec{}); got != "" {
		t.Fatalf("empty spec auth = %q", got)
	}
	plugin := swarm.ServiceSpec{TaskTemplate: swarm.TaskSpec{PluginSpec: &swarm.RuntimeSpec{Remote: "plugin.example.invalid"}}}
	if got := serviceImageRef(plugin); got != "plugin.example.invalid" {
		t.Fatalf("plugin ref = %q", got)
	}
	if got := serviceImageRef(swarm.ServiceSpec{}); got != "" {
		t.Fatalf("empty ref = %q", got)
	}
	if !sameUnorderedStrings([]string{"b", "a"}, []string{"a", "b"}) || sameUnorderedStrings([]string{"a"}, []string{"a", "b"}) {
		t.Fatal("sameUnorderedStrings mismatch")
	}
	a := &container.Ulimit{Name: "nofile", Soft: 10, Hard: 20}
	b := &container.Ulimit{Name: "nofile", Soft: 10, Hard: 20}
	if !sameUnorderedUlimits([]*container.Ulimit{a, nil}, []*container.Ulimit{nil, b}) {
		t.Fatal("sameUnorderedUlimits mismatch")
	}
	if sameUnorderedUlimits([]*container.Ulimit{a}, nil) || sameUnorderedUlimits([]*container.Ulimit{a}, []*container.Ulimit{{Name: "other"}}) {
		t.Fatal("sameUnorderedUlimits accepted a mismatch")
	}
}

func serviceRegistryAuthSpec(spec swarm.ServiceSpec) string {
	s := &SwarmService{registryAuth: func(string) string { return "auth" }}
	return s.serviceRegistryAuth(spec)
}
