package docker

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"

	pkgDocker "isrvd/pkgs/docker"
)

func testService(t *testing.T, root string) *Service {
	t.Helper()
	svc, err := pkgDocker.NewDockerService(&pkgDocker.DockerConfig{
		Host:          "unix:///var/run/docker.sock",
		ContainerRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return &Service{docker: svc}
}

func TestContainerCreateConfig(t *testing.T) {
	s := testService(t, filepath.Join(t.TempDir(), "root"))
	cfg, host, err := s.containerCreateConfig(ContainerSpec{
		Image: "alpine:3", Name: "demo", Cmd: []string{"sh"}, Env: []string{"A=1"},
		Workdir: "/srv", User: "app", Hostname: "demo-host", Labels: map[string]string{"tier": "backend"},
		Network: "host", Restart: "always", Memory: 64, CPUs: 1.5, Privileged: true,
		CapAdd: []string{"NET_ADMIN"}, CapDrop: []string{"MKNOD"}, AutoRemove: true,
		Ports: map[string]string{
			"127.0.0.1:8080": "80/tcp",
			"5353/udp":       "53",
		},
		Volumes: []VolumeMapping{{Source: "data", ContainerPath: "/data", ReadOnly: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Image != "alpine:3" || cfg.WorkingDir != "/srv" || cfg.User != "app" || cfg.Hostname != "demo-host" || !reflect.DeepEqual([]string(cfg.Cmd), []string{"sh"}) || cfg.Labels["tier"] != "backend" {
		t.Fatalf("config = %+v", cfg)
	}
	if host.RestartPolicy.Name != "always" || host.NetworkMode != "host" || host.Memory != 64<<20 || host.NanoCPUs != 1500000000 || !host.Privileged || !host.AutoRemove || len(host.CapAdd) != 1 {
		t.Fatalf("host config = %+v", host)
	}
	if got := host.PortBindings["80/tcp"]; len(got) != 1 || got[0].HostIP != "127.0.0.1" || got[0].HostPort != "8080" {
		t.Fatalf("80/tcp bindings = %+v", got)
	}
	if got := host.PortBindings["53/udp"]; len(got) != 1 || got[0].HostIP != "0.0.0.0" || got[0].HostPort != "5353" {
		t.Fatalf("53/udp bindings = %+v, all = %v", got, host.PortBindings)
	}
	if _, ok := cfg.ExposedPorts["80/tcp"]; !ok {
		t.Fatalf("exposed ports = %v", cfg.ExposedPorts)
	}
	if len(host.Mounts) != 1 || host.Mounts[0].Type != mount.TypeVolume || host.Mounts[0].Source != "data" || !host.Mounts[0].ReadOnly {
		t.Fatalf("mounts = %+v", host.Mounts)
	}

	minimal, minimalHost, err := s.containerCreateConfig(ContainerSpec{Image: "alpine", Restart: "unknown"})
	if err != nil || minimalHost.RestartPolicy.Name != "no" || minimalHost.NetworkMode != "" || minimal.ExposedPorts != nil || minimalHost.PortBindings != nil {
		t.Fatalf("minimal spec = %+v / %+v (%v)", minimal, minimalHost, err)
	}
	if _, _, err := s.containerCreateConfig(ContainerSpec{Image: "alpine", Volumes: []VolumeMapping{{ContainerPath: "/data"}}}); err == nil {
		t.Fatal("mount without source accepted")
	}
}

func TestBuildMountAndResolveBindSource(t *testing.T) {
	root := t.TempDir()
	s := testService(t, root)
	for _, tt := range []struct {
		name string
		vol  VolumeMapping
		want string
	}{
		{"empty source", VolumeMapping{ContainerPath: "/data"}, "挂载源不能为空"},
		{"empty target", VolumeMapping{Source: "vol"}, "挂载目标不能为空"},
		{"unsupported type", VolumeMapping{Source: "vol", ContainerPath: "/data", Type: "tmpfs"}, "不支持的挂载类型"},
		{"volume with slash", VolumeMapping{Source: "a/b", ContainerPath: "/data", Type: "volume"}, "volume 名称不能包含路径分隔符"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.buildMount("demo", tt.vol)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}

	volume, err := s.buildMount("demo", VolumeMapping{HostPath: "data", ContainerPath: "/data", ReadOnly: true})
	if err != nil || volume.Type != mount.TypeVolume || volume.Source != "data" || !volume.ReadOnly {
		t.Fatalf("volume mount = %+v (%v)", volume, err)
	}
	bind, err := s.buildMount("demo", VolumeMapping{Source: "config", ContainerPath: "/config", Type: " BIND "})
	if err != nil || bind.Type != mount.TypeBind || bind.Source != filepath.Join(root, "demo", "config") || bind.BindOptions == nil || !bind.BindOptions.CreateMountpoint {
		t.Fatalf("bind mount = %+v (%v)", bind, err)
	}
	absolute, err := s.buildMount("demo", VolumeMapping{Source: filepath.Join(root, "abs"), ContainerPath: "/abs", Type: "bind"})
	if err != nil || absolute.Source != filepath.Join(root, "abs") {
		t.Fatalf("absolute bind = %+v (%v)", absolute, err)
	}
	if got := inferMountType("/abs/path"); got != string(mount.TypeBind) {
		t.Fatalf("absolute infer = %q", got)
	}
	if got := inferMountType("./relative"); got != string(mount.TypeBind) {
		t.Fatalf("relative infer = %q", got)
	}
	if got := inferMountType("named"); got != string(mount.TypeVolume) {
		t.Fatalf("named infer = %q", got)
	}
}

func TestFormatPorts(t *testing.T) {
	got := formatPorts([]container.Port{
		{IP: "0.0.0.0", PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
		{IP: "::", PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
		{IP: "::1", PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
		{IP: "127.0.0.1", PublicPort: 8443, PrivatePort: 443, Type: "tcp"},
		{PrivatePort: 9090, Type: "tcp"},
		{PrivatePort: 9090, Type: "tcp"},
	})
	want := []string{"8080:80/tcp", "127.0.0.1:8443:443/tcp", "9090/tcp"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("formatPorts = %v, want %v", got, want)
	}
	if empty := formatPorts(nil); len(empty) != 0 {
		t.Fatalf("formatPorts(nil) = %v", empty)
	}
}

func statsFixture() container.StatsResponse {
	v := container.StatsResponse{Name: "/demo"}
	v.CPUStats.OnlineCPUs = 4
	v.CPUStats.CPUUsage.TotalUsage = 200
	v.CPUStats.SystemUsage = 400
	v.CPUStats.CPUUsage.PercpuUsage = []uint64{1, 2, 3, 4}
	v.CPUStats.ThrottlingData.Periods = 10
	v.CPUStats.ThrottlingData.ThrottledPeriods = 2
	v.CPUStats.ThrottlingData.ThrottledTime = 30
	v.PreCPUStats.CPUUsage.TotalUsage = 100
	v.PreCPUStats.SystemUsage = 200
	v.MemoryStats.Usage = 500
	v.MemoryStats.Stats = map[string]uint64{"inactive_file": 100}
	v.MemoryStats.Limit = 1000
	v.Networks = map[string]container.NetworkStats{
		"eth0": {RxBytes: 10, TxBytes: 20, RxPackets: 1, TxPackets: 2, RxErrors: 3, RxDropped: 4, TxErrors: 5, TxDropped: 6},
		"eth1": {RxBytes: 5, TxBytes: 6},
	}
	v.BlkioStats.IoServiceBytesRecursive = []container.BlkioStatEntry{
		{Major: 8, Minor: 1, Op: "Read", Value: 100},
		{Major: 8, Minor: 0, Op: "Write", Value: 50},
		{Major: 8, Minor: 1, Op: "read", Value: 20},
		{Major: 8, Minor: 1, Op: "other", Value: 999},
	}
	v.PidsStats.Current = 7
	v.PidsStats.Limit = 100
	return v
}

func TestContainerStatsResponse(t *testing.T) {
	v := statsFixture()
	top := &container.TopResponse{Titles: []string{"PID"}, Processes: [][]string{{"1"}}}
	got := containerStatsResponse("container-id", v, top)
	if got.ID != "container-id" || got.Name != "demo" || got.CPUCores != 4 || got.CPUPercent != 200 {
		t.Fatalf("cpu/identity = %+v", got)
	}
	if got.MemoryUsage != 400 || got.MemoryLimit != 1000 || got.MemoryPercent != 40 {
		t.Fatalf("memory = %+v", got)
	}
	if got.NetworkRx != 15 || got.NetworkTx != 26 || got.NetworkDetail["eth0"].RxErrors != 3 {
		t.Fatalf("network = %+v / %+v", got, got.NetworkDetail["eth0"])
	}
	if got.BlockRead != 120 || got.BlockWrite != 50 || len(got.BlockDetail) != 2 || got.BlockDetail[0].Minor != 0 || got.BlockDetail[1].Read != 120 {
		t.Fatalf("block = %d / %d / %+v", got.BlockRead, got.BlockWrite, got.BlockDetail)
	}
	if got.Pids != 7 || got.PidsLimit != 100 || got.CPUThrottled.Periods != 10 || got.CPUThrottled.ThrottledTime != 30 {
		t.Fatalf("pids/throttling = %+v / %+v", got, got.CPUThrottled)
	}
	if got.ProcessList == nil || got.ProcessList.Titles[0] != "PID" || got.Ts == 0 {
		t.Fatalf("process/ts = %+v / %d", got.ProcessList, got.Ts)
	}

	zero := containerStatsResponse("id", container.StatsResponse{}, nil)
	if zero.CPUCores != 1 || zero.CPUPercent != 0 || zero.MemoryPercent != 0 || zero.ProcessList != nil || zero.CPUThrottled == nil {
		t.Fatalf("zero stats = %+v", zero)
	}
	perCPU := container.StatsResponse{}
	perCPU.CPUStats.CPUUsage.PercpuUsage = []uint64{1, 2}
	if got := containerStatsResponse("id", perCPU, nil); got.CPUCores != 2 {
		t.Fatalf("percpu fallback cores = %d", got.CPUCores)
	}
}

func TestGetCPUFreqUsesCache(t *testing.T) {
	cpuFreqMu.Lock()
	origCache, origUpdate := cpuFreqCache, cpuFreqLastUpdate
	cpuFreqMu.Unlock()
	t.Cleanup(func() {
		cpuFreqMu.Lock()
		cpuFreqCache, cpuFreqLastUpdate = origCache, origUpdate
		cpuFreqMu.Unlock()
	})
	cpuFreqMu.Lock()
	cpuFreqCache, cpuFreqLastUpdate = 1234.5, time.Now()
	cpuFreqMu.Unlock()
	if got := getCPUFreq(); got != 1234.5 {
		t.Fatalf("cached freq = %v", got)
	}
	cpuFreqMu.Lock()
	cpuFreqLastUpdate = time.Now().Add(-6 * time.Minute)
	cpuFreqMu.Unlock()
	if got := getCPUFreq(); got < 0 || got == 1234.5 {
		t.Fatalf("stale cache was not refreshed: %v", got)
	}
}

func TestContainerMetricsText(t *testing.T) {
	records := []ContainerSample{
		{Ts: 100, ContainerID: "abcdef1234567890", Data: ptrStats(statsFixture())},
	}
	text, err := ContainerMetricsText(t.Context(), records)
	if err != nil {
		t.Fatal(err)
	}
	out := string(text)
	for _, want := range []string{
		"isrvd_container_info", `name="demo"`, `id="abcdef1234567890"`,
		"isrvd_container_cpu_usage_seconds_total", "isrvd_container_memory_usage_bytes",
		"isrvd_container_network_receive_bytes_total", "isrvd_container_disk_written_bytes_total",
		"isrvd_container_pids",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("metrics missing %q:\n%s", want, out)
		}
	}
	nameless := &container.StatsResponse{}
	if _, err := ContainerMetricsText(t.Context(), []ContainerSample{{ContainerID: "short", Data: nameless}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ContainerMetricsText(ctx, records); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled metrics = %v", err)
	}
}

func ptrStats(v container.StatsResponse) *container.StatsResponse { return &v }
