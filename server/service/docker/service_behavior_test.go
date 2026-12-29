package docker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"isrvd/server/config"
)

func initDockerConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	content := fmt.Sprintf(`schema:
  version: 2
server:
  listenAddr: ":8080"
  rootDirectory: %q
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`, dir)
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	t.Setenv("ISRVD_CONFIG", "file://"+file)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = config.Close()
		config.Publish(previous)
		select {
		case <-config.ReloadCh:
		default:
		}
	})
}

func TestDockerServiceConstructionAndInfo(t *testing.T) {
	_, f := newEngineFake(t)
	ctx := context.Background()
	var nilService *Service
	if nilService.Raw() != nil {
		t.Fatal("nil service Raw() is not safe")
	}
	svc, err := NewService(&config.DockerConfig{
		Host:          "tcp://" + strings.TrimPrefix(f.server.URL, "http://"),
		ContainerRoot: t.TempDir(),
		Registries: []*config.DockerRegistry{
			nil, {Name: "hub", URL: "https://hub.example.invalid", Username: "u", Password: "p", Description: "d"},
		},
		TLS: &config.DockerTLSConfig{SkipVerify: true},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Raw().Close() })
	if svc.Raw() == nil || len(svc.RegistryList()) != 1 || svc.RegistryList()[0].Name != "hub" {
		t.Fatalf("registry projection = %+v", svc.RegistryList())
	}
	if _, err := NewService(&config.DockerConfig{Host: "bad://host", TLS: &config.DockerTLSConfig{Enabled: true}}); err == nil {
		t.Fatal("invalid host accepted")
	}
	if err := selfContainerGuard(ctx, svc.Raw(), "abc", "start"); err != nil {
		t.Fatalf("start guard = %v", err)
	}
	f.reply(http.MethodGet, "/containers/json", `[]`)
	if err := selfContainerGuard(ctx, svc.Raw(), "abc", "stop"); err != nil {
		t.Fatalf("stop without self ID = %v", err)
	}
	f.reply(http.MethodGet, "/info", `{"ID":"daemon","IndexServerAddress":"https://index.example.invalid","RegistryConfig":{"Mirrors":["https://mirror.example.invalid"]}}`)
	f.reply(http.MethodGet, "/containers/json", `[{"Id":"c1","State":"running"},{"Id":"c2","State":"paused"},{"Id":"c3","State":"exited"}]`)
	f.reply(http.MethodGet, "/images/json", `[{"Id":"sha256:a"}]`)
	f.reply(http.MethodGet, "/volumes", `{"Volumes":[{"Name":"v1"}]}`)
	f.reply(http.MethodGet, "/networks", `[{"Id":"n1"}]`)
	info, err := svc.Info(ctx)
	if err != nil || info.ContainersRunning != 1 || info.ContainersPaused != 1 || info.ContainersStopped != 1 ||
		info.ImagesTotal != 1 || info.VolumesTotal != 1 || info.NetworksTotal != 1 ||
		len(info.RegistryMirrors) != 1 || info.IndexServerAddress != "https://index.example.invalid" {
		t.Fatalf("Info = %+v, %v", info, err)
	}
	// 非致命的列表失败只记录告警
	f.errorReply(http.MethodGet, "/images/json", "images failed")
	if partial, err := svc.Info(ctx); err != nil || partial.ImagesTotal != 0 || partial.VolumesTotal != 1 || partial.NetworksTotal != 1 {
		t.Fatalf("Info with image failure: %+v, %v", partial, err)
	}
	f.clearError(http.MethodGet, "/images/json")
	f.errorReply(http.MethodGet, "/containers/json", "containers failed")
	if _, err := svc.Info(ctx); err == nil || !strings.Contains(err.Error(), "获取容器列表失败") {
		t.Fatalf("Info with container failure = %v", err)
	}
	f.clearError(http.MethodGet, "/containers/json")
	f.errorReply(http.MethodGet, "/info", "info failed")
	if _, err := svc.Info(ctx); err == nil || !strings.Contains(err.Error(), "获取 Docker 信息失败") {
		t.Fatalf("Info with daemon failure = %v", err)
	}
	if svc.CheckAvailability(ctx) {
		t.Fatal("unavailable daemon reported as available")
	}
	f.clearError(http.MethodGet, "/info")
	if !svc.CheckAvailability(ctx) {
		t.Fatal("available daemon reported as unavailable")
	}
	empty := &Service{}
	if empty.CheckAvailability(ctx) {
		t.Fatal("service without engine reported as available")
	}
}

func TestContainerServiceMethods(t *testing.T) {
	s, f := newEngineFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/containers/json", `[{"Id":"c1","Names":["/demo"],"Image":"alpine","State":"running","Status":"Up","Created":100,"Labels":{"com.docker.swarm.service.id":"s1"},"NetworkSettings":{"Networks":{"bridge":{}}},"Ports":[{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}]}]`)
	list, err := s.ContainerList(ctx, true, `{"health":["healthy"]}`)
	if err != nil || len(list) != 1 || list[0].Name != "demo" || !list[0].IsSwarm || len(list[0].Networks) != 1 || len(list[0].Ports) != 1 {
		t.Fatalf("ContainerList = %+v, %v", list, err)
	}
	f.errorReply(http.MethodGet, "/containers/json", "list failed")
	if _, err := s.ContainerList(ctx, true); err == nil || !strings.Contains(err.Error(), "获取容器列表失败") {
		t.Fatalf("ContainerList error = %v", err)
	}
	f.clearError(http.MethodGet, "/containers/json")
	if _, err := s.ContainerInspect(ctx, ""); err == nil {
		t.Fatal("empty container ID accepted")
	}
	f.reply(http.MethodGet, "/containers/c1/json", `{"Id":"c1","Name":"/demo","Created":"2026-01-01","Config":{"Image":"alpine","Cmd":["sh"],"Labels":{"a":"b"},"Env":["KEEP=value=rest"]},"HostConfig":{"PortBindings":{"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}]},"NetworkMode":"bridge","RestartPolicy":{"Name":"always"},"Memory":104857600,"NanoCPUs":1500000000},"State":{"Status":"running"},"Mounts":[{"Type":"volume","Source":"data","Destination":"/data","RW":false}]}`)
	detail, err := s.ContainerInspect(ctx, "c1")
	if err != nil || detail == nil || detail.Name != "demo" || detail.Restart != "always" || detail.Memory != 100 || detail.CPUs != 1.5 || len(detail.Volumes) != 1 || detail.Ports["127.0.0.1:8080/tcp"] != "80" {
		t.Fatalf("ContainerInspect = %+v, %v", detail, err)
	}
	if len(detail.Env) != 1 || detail.Env[0] != "KEEP=value=rest" {
		t.Fatal("container details did not preserve the environment entry")
	}
	f.reply(http.MethodGet, "/containers/c1/json", `{"Id":"c1"}`)
	if _, err := s.ContainerInspect(ctx, "c1"); err == nil || !strings.Contains(err.Error(), "容器数据不完整") {
		t.Fatalf("incomplete inspect = %v", err)
	}
	f.errorReply(http.MethodGet, "/containers/c1/json", "inspect failed")
	if _, err := s.ContainerInspect(ctx, "c1"); err == nil || !strings.Contains(err.Error(), "获取容器详情失败") {
		t.Fatalf("inspect error = %v", err)
	}
	f.clearError(http.MethodGet, "/containers/c1/json")
	f.reply(http.MethodGet, "/containers/c1/logs", string(append(engineFrame(1, "line one"), engineFrame(1, "line two")...)))
	logs, err := s.ContainerLogs(ctx, ContainerLogsRequest{ID: "c1", Tail: "10"})
	if err != nil || len(logs.Logs) != 2 {
		t.Fatalf("ContainerLogs = %+v, %v", logs, err)
	}
	if _, err := s.ContainerLogs(ctx, ContainerLogsRequest{}); err == nil {
		t.Fatal("empty log ID accepted")
	}
	f.errorReply(http.MethodGet, "/containers/c1/logs", "logs failed")
	if _, err := s.ContainerLogs(ctx, ContainerLogsRequest{ID: "c1"}); err == nil || !strings.Contains(err.Error(), "获取容器日志失败") {
		t.Fatalf("logs error = %v", err)
	}
	for _, tt := range []struct {
		req  ActionRequest
		want string
	}{
		{ActionRequest{}, "容器ID不能为空"},
		{ActionRequest{ID: "c1"}, "操作类型不能为空"},
	} {
		if err := s.ContainerAction(ctx, tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("ContainerAction(%+v) = %v", tt.req, err)
		}
	}
	f.errorReply(http.MethodPost, "/containers/c1/stop", "stop failed")
	if err := s.ContainerAction(ctx, ActionRequest{ID: "c1", Action: "stop"}); err == nil || !strings.Contains(err.Error(), "容器操作 stop 失败") {
		t.Fatalf("action error = %v", err)
	}
	f.clearError(http.MethodPost, "/containers/c1/stop")
	if err := s.ContainerAction(ctx, ActionRequest{ID: "c1", Action: "stop"}); err != nil {
		t.Fatalf("ContainerAction: %v", err)
	}
	for _, req := range []ContainerSpec{{}, {Name: "demo"}} {
		if _, err := s.ContainerCreate(ctx, req); err == nil {
			t.Fatal("incomplete create accepted")
		}
	}
	f.reply(http.MethodPost, "/images/create", `{"status":"Done"}`+"\n")
	f.reply(http.MethodPost, "/containers/create", `{"Id":"new-cid"}`)
	created, err := s.ContainerCreate(ctx, ContainerSpec{
		Name: "demo", Image: "alpine:3", Restart: "always", Network: "bridge", Memory: 64, CPUs: 2,
		Ports:   map[string]string{"8080": "80", "127.0.0.1:5353/udp": "53"},
		Volumes: []VolumeMapping{{Type: "volume", Source: "data", ContainerPath: "/data"}},
	})
	if err != nil || created == nil || created.Name != "demo" || created.ID != "new-cid" {
		t.Fatalf("ContainerCreate = %+v, %v", created, err)
	}
	f.errorReply(http.MethodPost, "/containers/create", "create failed")
	if _, err := s.ContainerCreate(ctx, ContainerSpec{Name: "demo", Image: "alpine:3"}); err == nil || !strings.Contains(err.Error(), "创建容器失败") {
		t.Fatalf("create error = %v", err)
	}
	f.clearError(http.MethodPost, "/containers/create")
	f.replyWith(http.MethodGet, "/images/missing:1/json", fakeReply{Status: http.StatusNotFound, Body: `{"message":"missing"}`})
	f.errorReply(http.MethodPost, "/images/create", "pull failed")
	if _, err := s.ContainerCreate(ctx, ContainerSpec{Name: "demo", Image: "missing:1"}); err == nil || !strings.Contains(err.Error(), "拉取失败") {
		t.Fatalf("image ensure error = %v", err)
	}
	f.clearError(http.MethodPost, "/images/create")
}

func TestContainerStatsAndFileWrappers(t *testing.T) {
	s, f := newEngineFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/containers/c1/stats", `{"cpu_stats":{"cpu_usage":{"total_usage":200},"system_cpu_usage":1000,"online_cpus":2},"precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":500},"memory_stats":{"usage":1024,"limit":4096},"networks":{"eth0":{"rx_bytes":5,"tx_bytes":6}}}`)
	stats, err := s.ContainerStats(ctx, "c1")
	if err != nil || stats == nil {
		t.Fatalf("ContainerStats = %+v, %v", stats, err)
	}
	f.errorReply(http.MethodGet, "/containers/c1/stats", "stats failed")
	if _, err := s.ContainerStats(ctx, "c1"); err == nil {
		t.Fatal("stats error ignored")
	}
	f.clearError(http.MethodGet, "/containers/c1/stats")
	f.replyWith(http.MethodHead, "/containers/c1/archive", fakeReply{Status: http.StatusOK, Header: map[string]string{"X-Docker-Container-Path-Stat": "eyJuYW1lIjoiZmlsZSJ9"}})
	f.reply(http.MethodGet, "/containers/c1/archive", "archive")
	type call struct {
		name string
		fn   func() error
	}
	calls := []call{
		{"list", func() error { _, err := s.ContainerFileList(ctx, "c1", "/"); return err }},
		{"open", func() error {
			r, _, err := s.ContainerFileOpen(ctx, "c1", "/f")
			if r != nil {
				_ = r.Close()
			}
			return err
		}},
		{"upload", func() error {
			return s.ContainerFileUpload(ctx, "c1", "/", "f", io.NopCloser(strings.NewReader("x")), 1)
		}},
		{"delete", func() error { return s.ContainerFileDelete(ctx, "c1", "/f", false) }},
		{"mkdir", func() error { return s.ContainerFileMkdir(ctx, "c1", "/d") }},
		{"rename", func() error { return s.ContainerFileRename(ctx, "c1", "/a", "/b") }},
		{"read", func() error { _, err := s.ContainerFileRead(ctx, "c1", "/f"); return err }},
		{"write", func() error { return s.ContainerFileWrite(ctx, "c1", "/f", "x") }},
		{"createOnly", func() error { return s.ContainerFileCreateOnly(ctx, "c1", "/f", "x") }},
		{"chmod", func() error { return s.ContainerFileChmod(ctx, "c1", "/f", "0644") }},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			_ = c.fn()
		})
	}
}
