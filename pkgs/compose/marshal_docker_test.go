package compose

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
	"github.com/moby/docker-image-spec/specs-go/v1"
)

func newInspect(id, name, image string) container.InspectResponse {
	return container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{ID: id, Name: name, Image: image}}
}

func TestDockerImageConfigFromInspect(t *testing.T) {
	cfg := imageConfig()
	info := newInspect("", "", "sha256:abc")
	info.Config = &container.Config{Image: "alpine:3"}
	if got := DockerImageConfigFromInspect(t.Context(), info, nil); got != nil {
		t.Fatalf("nil resolver = %+v, want nil", got)
	}

	var calls []string
	resolve := func(_ context.Context, ref string) (*v1.DockerOCIImageConfig, error) {
		calls = append(calls, ref)
		if ref == "alpine:3" {
			return cfg, nil
		}
		return nil, errors.New("not found")
	}
	if got := DockerImageConfigFromInspect(t.Context(), info, resolve); got != cfg || !reflect.DeepEqual(calls, []string{"alpine:3"}) {
		t.Fatalf("primary reference = %+v, calls = %v", got, calls)
	}

	calls = nil
	fallback := func(_ context.Context, ref string) (*v1.DockerOCIImageConfig, error) {
		calls = append(calls, ref)
		if ref == "sha256:abc" {
			return cfg, nil
		}
		return nil, errors.New("not found")
	}
	if got := DockerImageConfigFromInspect(t.Context(), info, fallback); got != cfg || !reflect.DeepEqual(calls, []string{"alpine:3", "sha256:abc"}) {
		t.Fatalf("fallback = %+v, calls = %v", got, calls)
	}

	calls = nil
	never := func(_ context.Context, ref string) (*v1.DockerOCIImageConfig, error) {
		calls = append(calls, ref)
		return nil, errors.New("not found")
	}
	if got := DockerImageConfigFromInspect(t.Context(), info, never); got != nil || !reflect.DeepEqual(calls, []string{"alpine:3", "sha256:abc"}) {
		t.Fatalf("unresolvable config = %+v, calls = %v", got, calls)
	}
	bare := newInspect("", "", "sha256:abc")
	calls = nil
	if got := DockerImageConfigFromInspect(t.Context(), bare, fallback); got != cfg || !reflect.DeepEqual(calls, []string{"sha256:abc"}) {
		t.Fatalf("config-less inspect = %+v, calls = %v", got, calls)
	}
}

func TestDockerImageConfigMapFromInspects(t *testing.T) {
	cfg := imageConfig()
	var calls []string
	resolve := func(_ context.Context, ref string) (*v1.DockerOCIImageConfig, error) {
		calls = append(calls, ref)
		return cfg, nil
	}
	first, second := newInspect("", "", "sha256:a"), newInspect("", "", "sha256:b")
	first.Config = &container.Config{Image: "alpine:3"}
	second.Config = &container.Config{Image: "alpine:3"}
	infos := []container.InspectResponse{first, second, newInspect("", "", ""), newInspect("", "", "sha256:c")}
	got := DockerImageConfigMapFromInspects(t.Context(), infos, resolve)
	if len(got) != 2 || got["alpine:3"] != cfg || got["sha256:a"] != cfg {
		t.Fatalf("config map = %v", got)
	}
	if !reflect.DeepEqual(calls, []string{"alpine:3"}) {
		t.Fatalf("resolver calls = %v, want one per image", calls)
	}
	if empty := DockerImageConfigMapFromInspects(t.Context(), infos, nil); len(empty) != 0 {
		t.Fatalf("nil resolver map = %v, want empty", empty)
	}
}

func inspectFixture(dir string) container.InspectResponse {
	info := newInspect("abcdef123456", "/web", "sha256:image")
	info.Config = &container.Config{
		Image:      "alpine:3",
		Cmd:        []string{"sh", "-c", "echo hi"},
		Entrypoint: []string{"/entrypoint.sh"},
		Env:        []string{"PATH=/usr/bin", "MODE=prod"},
		WorkingDir: "/app",
		User:       "app",
		Hostname:   "abcdef123456",
		Labels: map[string]string{
			"maintainer":        "ops",
			ComposeProjectLabel: "demo",
		},
		ExposedPorts: nat.PortSet{"80/tcp": {}, "9090/tcp": {}},
	}
	info.HostConfig = &container.HostConfig{
		NetworkMode:   "custom-net",
		DNS:           []string{"1.1.1.1"},
		DNSSearch:     []string{"example.invalid"},
		RestartPolicy: container.RestartPolicy{Name: "always"},
		ExtraHosts:    []string{"local:127.0.0.1", "broken"},
		PortBindings: nat.PortMap{
			"80/tcp": {{HostIP: "127.0.0.1", HostPort: "8080"}},
		},
		ShmSize:   1024,
		Tmpfs:     map[string]string{"/run": "size=64m", "/cache": ""},
		Ulimits:   []*container.Ulimit{{Name: "nofile", Soft: 1024, Hard: 1024}, {Name: "nproc", Soft: 10, Hard: 20}, nil},
		Devices:   []container.DeviceMapping{{PathOnHost: "/dev/null", PathInContainer: "/dev/zero", CgroupPermissions: "rw"}},
		Memory:    64 << 20,
		NanoCPUs:  1500000000,
		PidsLimit: func() *int64 { v := int64(100); return &v }(),
		Binds:     []string{filepath.Join(dir, "data") + ":/data:ro"},
		DeviceRequests: []container.DeviceRequest{{
			Driver: "nvidia", Count: 1,
			Capabilities: [][]string{{"gpu", "compute"}}, Options: map[string]string{"capability": "compute"},
		}},
	}
	info.Mounts = []container.MountPoint{
		{Type: mount.TypeBind, Source: filepath.Join(dir, "config"), Destination: "/config", RW: true},
		{Type: mount.TypeVolume, Name: "app-data", Source: "/var/lib/docker/volumes/app-data/_data", Destination: "/var/data"},
		{Destination: ""},
	}
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"custom-net": {
			Aliases:    []string{"web", "abcdef123456", "alias"},
			IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: "192.0.2.2", IPv6Address: "2001:db8::2"},
		},
	}}
	return info
}

func TestProjectFromDockerInspect(t *testing.T) {
	dir := t.TempDir()
	info := inspectFixture(dir)
	project, err := ProjectFromDockerInspect(info, imageConfig(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "web" || len(project.Services) != 1 {
		t.Fatalf("project = %+v", project)
	}
	svc := project.Services["web"]
	if svc.Image != "alpine:3" || svc.Restart != "always" || svc.Hostname != "" {
		t.Fatalf("basic fields = %+v", svc)
	}
	if !reflect.DeepEqual([]string(svc.Command), []string(info.Config.Cmd)) || len(svc.Entrypoint) != 0 {
		t.Fatalf("command/entrypoint = %v / %v", svc.Command, svc.Entrypoint)
	}
	if svc.WorkingDir != "" || svc.User != "" {
		t.Fatalf("image defaults leaked: %q %q", svc.WorkingDir, svc.User)
	}
	if got := envToSlice(svc.Environment); !reflect.DeepEqual(got, []string{"MODE=prod"}) {
		t.Fatalf("environment = %v", got)
	}
	if !reflect.DeepEqual(map[string]string(svc.Labels), map[string]string{"maintainer": "ops"}) {
		t.Fatalf("labels = %v", svc.Labels)
	}
	if !reflect.DeepEqual([]string(svc.DNS), []string{"1.1.1.1"}) || len(svc.DNSSearch) != 1 || !reflect.DeepEqual([]string(svc.ExtraHosts.AsList(":")), []string{"local:127.0.0.1"}) {
		t.Fatalf("dns/hosts = %v %v %v", svc.DNS, svc.DNSSearch, svc.ExtraHosts)
	}
	if len(svc.Ports) != 1 || svc.Ports[0].Target != 80 || svc.Ports[0].Published != "8080" || svc.Ports[0].HostIP != "127.0.0.1" {
		t.Fatalf("ports = %+v", svc.Ports)
	}
	if len(svc.Expose) != 1 || svc.Expose[0] != "9090" {
		t.Fatalf("expose = %v", svc.Expose)
	}
	if netCfg, ok := project.Networks["custom-net"]; !ok || !bool(netCfg.External) {
		t.Fatalf("project networks = %+v", project.Networks)
	}
	if netCfg := svc.Networks["custom-net"]; netCfg == nil || !reflect.DeepEqual(netCfg.Aliases, []string{"alias"}) || netCfg.Ipv4Address != "192.0.2.2" || netCfg.Ipv6Address != "2001:db8::2" {
		t.Fatalf("network attachment = %+v", netCfg)
	}
	if len(svc.Volumes) != 2 || svc.Volumes[0].Source != "./config" || svc.Volumes[1].Source != "app-data" || !svc.Volumes[1].ReadOnly {
		t.Fatalf("volumes = %+v", svc.Volumes)
	}
	if svc.Deploy == nil || svc.Deploy.Resources.Limits == nil || svc.Deploy.Resources.Limits.MemoryBytes != 64<<20 || svc.Deploy.Resources.Limits.NanoCPUs != 1.5 {
		t.Fatalf("resource limits = %+v", svc.Deploy)
	}
	devices := svc.Deploy.Resources.Reservations.Devices
	if len(devices) != 1 || devices[0].Driver != "nvidia" || devices[0].Count != 1 || len(devices[0].IDs) != 0 || !reflect.DeepEqual(devices[0].Capabilities, []string{"gpu", "compute"}) {
		t.Fatalf("device requests = %+v", devices)
	}
	if len(svc.Tmpfs) != 2 || len(svc.Ulimits) != 2 || svc.Ulimits["nofile"].Single != 1024 || svc.Ulimits["nproc"].Hard != 20 {
		t.Fatalf("tmpfs/ulimits = %v / %+v", svc.Tmpfs, svc.Ulimits)
	}
	if len(svc.Devices) != 1 || svc.Devices[0].Source != "/dev/null" || svc.Devices[0].Target != "/dev/zero" {
		t.Fatalf("devices = %+v", svc.Devices)
	}
	if svc.ShmSize != 1024 || svc.PidsLimit != 100 || svc.StopSignal != "" {
		t.Fatalf("host config fields = %+v", svc)
	}

	if _, err := ProjectFromDockerInspect(container.InspectResponse{}, nil, dir); err == nil {
		t.Fatal("incomplete inspect accepted")
	}
}

func TestProjectFromDockerInspects(t *testing.T) {
	dir := t.TempDir()
	info := inspectFixture(dir)
	if _, err := ProjectFromDockerInspects([]container.InspectResponse{info}, nil, "", dir); err == nil {
		t.Fatal("empty project name accepted")
	}
	if _, err := ProjectFromDockerInspects(nil, nil, "demo", dir); err == nil {
		t.Fatal("empty inspect list accepted")
	}
	oneoff := inspectFixture(dir)
	oneoff.Name = "/oneoff"
	oneoff.Config.Labels[ComposeOneoffLabel] = "True"
	if _, err := ProjectFromDockerInspects([]container.InspectResponse{oneoff}, nil, "demo", dir); err == nil || !strings.Contains(err.Error(), "未找到可接管服务容器") {
		t.Fatalf("oneoff-only project error = %v", err)
	}
	if _, err := ProjectFromDockerInspects([]container.InspectResponse{info, info}, nil, "demo", dir); err == nil || !strings.Contains(err.Error(), "多个容器") {
		t.Fatalf("duplicate service error = %v", err)
	}

	service := inspectFixture(dir)
	service.Config.Labels[ComposeServiceLabel] = "api"
	configs := map[string]*v1.DockerOCIImageConfig{"alpine:3": imageConfig()}
	project, err := ProjectFromDockerInspects([]container.InspectResponse{service, oneoff}, configs, "demo", dir)
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "demo" || len(project.Services) != 1 || project.Services["api"].ContainerName != "web" {
		t.Fatalf("project = %+v", project)
	}
	if project.Services["api"].WorkingDir != "" || !bool(project.Networks["custom-net"].External) {
		t.Fatal("image config cache or network merge was not applied")
	}
}

func TestDockerInspectNetworkAddresses(t *testing.T) {
	dir := t.TempDir()
	info := newInspect("abcdef123456", "/demo-web-1", "sha256:image")
	info.Config = &container.Config{Image: "alpine:3", Labels: map[string]string{
		ComposeProjectLabel: "demo", ComposeServiceLabel: "web",
	}}
	info.HostConfig = &container.HostConfig{NetworkMode: "demo_default"}
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"demo_default": {
			Aliases:           []string{"demo-web-1", "web"},
			IPAMConfig:        &network.EndpointIPAMConfig{IPv4Address: "192.0.2.2"},
			IPAddress:         "192.0.2.2",
			GlobalIPv6Address: "2001:db8::2",
		},
	}}
	yaml, err := DockerProjectYAMLFromInspects(t.Context(), []container.InspectResponse{info}, nil, "demo", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(yaml, "ipv4_address: 192.0.2.2") || strings.Contains(yaml, "ipv6_address:") {
		t.Fatalf("generated yaml should retain only the declared address:\n%s", yaml)
	}
}

func TestDockerInspectDropsSwarmAssignedAddresses(t *testing.T) {
	for name, labels := range map[string]map[string]string{
		"service": {"com.docker.swarm.service.id": "svc"},
		"task":    {"com.docker.swarm.task.id": "task"},
		"node":    {"com.docker.swarm.node.id": "node"},
	} {
		t.Run(name, func(t *testing.T) {
			labels[ComposeProjectLabel] = "demo"
			labels[ComposeServiceLabel] = "web"
			info := newInspect("abcdef123456", "/demo-web-1", "sha256:image")
			info.Config = &container.Config{Image: "alpine:3", Labels: labels}
			info.HostConfig = &container.HostConfig{NetworkMode: "overlay-net"}
			info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
				"overlay-net": {
					Aliases:           []string{"demo-web-1", "web"},
					IPAMConfig:        &network.EndpointIPAMConfig{IPv4Address: "198.51.100.2", IPv6Address: "2001:db8::3", LinkLocalIPs: []string{"169.254.1.2"}},
					IPAddress:         "198.51.100.2",
					GlobalIPv6Address: "2001:db8::3",
				},
			}}
			yaml, err := DockerProjectYAMLFromInspects(t.Context(), []container.InspectResponse{info}, nil, "demo", t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			// 调度分配的地址与 link-local 地址都不是用户声明的，反向输出会让重建失败。
			for _, unwanted := range []string{"ipv4_address", "ipv6_address", "link_local_ips", "198.51.100.2", "2001:db8::3"} {
				if strings.Contains(yaml, unwanted) {
					t.Fatalf("generated yaml should not contain %s:\n%s", unwanted, yaml)
				}
			}
			if !strings.Contains(yaml, "overlay-net") {
				t.Fatalf("network attachment dropped:\n%s", yaml)
			}
		})
	}
}

func TestDockerInspectIgnoresRuntimeInjectedValues(t *testing.T) {
	anonymous := strings.Repeat("d", 64)
	info := newInspect("abcdef123456", "/demo-web-1", "sha256:image")
	info.Config = &container.Config{
		Image:  "alpine:3",
		Labels: map[string]string{ComposeProjectLabel: "demo", ComposeServiceLabel: "web"},
	}
	info.HostConfig = &container.HostConfig{
		NetworkMode:   "demo_default",
		RestartPolicy: container.RestartPolicy{Name: "no"}, // Docker 未指定时同样返回 no
		PortBindings:  nat.PortMap{"80/tcp": {{HostPort: "8080"}}},
	}
	info.Mounts = []container.MountPoint{
		{Type: mount.TypeVolume, Name: anonymous, Source: "/var/lib/docker/volumes/" + anonymous + "/_data", Destination: "/data", RW: true},
		{Type: mount.TypeVolume, Name: "app-data", Source: "/var/lib/docker/volumes/app-data/_data", Destination: "/var/data", RW: true},
	}
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"demo_default": {Aliases: []string{"demo-web-1", "web", "abcdef123456", "extra"}},
	}}
	yaml, err := DockerProjectYAMLFromInspects(t.Context(), []container.InspectResponse{info}, nil, "demo", t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 匿名卷名、默认重启策略、端口上的默认值都来自运行时，不应写进 compose。
	for _, unwanted := range []string{anonymous, "restart:", "mode: ingress", "protocol: tcp"} {
		if strings.Contains(yaml, unwanted) {
			t.Fatalf("generated yaml should not contain %q:\n%s", unwanted, yaml)
		}
	}
	project, err := ProjectLoadContent(t.Context(), yaml, t.TempDir(), "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	svc := project.Services["web"]
	// 匿名卷只保留挂载点，命名卷保留卷名，避免重建时绑定到新卷。
	if len(svc.Volumes) != 2 || svc.Volumes[0].Source != "" || svc.Volumes[0].Target != "/data" || svc.Volumes[1].Source != "app-data" {
		t.Fatalf("volumes = %+v", svc.Volumes)
	}
	// 用户别名保留，容器名与服务名别名按原样保留供 isrvd 重建 DNS，容器 ID 丢弃。
	if !reflect.DeepEqual(svc.Networks["demo_default"].Aliases, []string{"web", "extra"}) {
		t.Fatalf("aliases = %v", svc.Networks["demo_default"].Aliases)
	}
	if strings.Contains(yaml, "abcdef123456") {
		t.Fatalf("container id alias kept:\n%s", yaml)
	}
}

func TestDockerComposeServiceAliasRoundTrip(t *testing.T) {
	dir := t.TempDir()
	info := newInspect("abcdef123456", "/demo-web-1", "sha256:image")
	info.Config = &container.Config{Image: "alpine:3", Labels: map[string]string{
		ComposeProjectLabel: "demo", ComposeServiceLabel: "web",
	}}
	info.HostConfig = &container.HostConfig{NetworkMode: "demo_default"}
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"demo_default": {Aliases: []string{"demo-web-1", "web"}},
	}}
	yaml, err := DockerProjectYAMLFromInspects(t.Context(), []container.InspectResponse{info}, nil, "demo", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	project, err := ProjectLoadContent(t.Context(), yaml, dir, "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := ServiceToDockerCreateSpec(project, project.Services["web"])
	if err != nil {
		t.Fatal(err)
	}
	if spec.HostConfig.NetworkMode != "demo_default" || spec.NetworkingConfig == nil {
		t.Fatalf("network settings not preserved: %+v", spec)
	}
	endpoint := spec.NetworkingConfig.EndpointsConfig["demo_default"]
	if endpoint == nil || !reflect.DeepEqual(endpoint.Aliases, []string{"web"}) {
		t.Fatalf("service alias not preserved: %+v", endpoint)
	}
	// 单机部署创建的容器不带声明地址，重建时也不应凭空生成 IPAMConfig。
	if endpoint.IPAMConfig != nil {
		t.Fatalf("undeclared address turned into a fixed IP: %+v", endpoint.IPAMConfig)
	}
}

func TestDockerInspectIgnoresEmptyIPAMConfig(t *testing.T) {
	// 旧版 CLI / docker network connect 未指定 --ip 时可能提交空 IPAMConfig。
	info := newInspect("abcdef123456", "/demo-web-1", "sha256:image")
	info.Config = &container.Config{Image: "alpine:3", Labels: map[string]string{
		ComposeProjectLabel: "demo", ComposeServiceLabel: "web",
	}}
	info.HostConfig = &container.HostConfig{NetworkMode: "demo_default"}
	info.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"demo_default": {
			Aliases:    []string{"demo-web-1", "web"},
			IPAMConfig: &network.EndpointIPAMConfig{},
			IPAddress:  "172.18.0.2",
		},
	}}
	yaml, err := DockerProjectYAMLFromInspects(t.Context(), []container.InspectResponse{info}, nil, "demo", t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"ipv4_address", "ipv6_address", "link_local_ips", "172.18.0.2"} {
		if strings.Contains(yaml, unwanted) {
			t.Fatalf("generated yaml should not contain %s:\n%s", unwanted, yaml)
		}
	}
}

func TestDockerProjectYAMLFromInspects(t *testing.T) {
	dir := t.TempDir()
	info := inspectFixture(dir)
	yaml, err := DockerProjectYAMLFromInspect(t.Context(), info, func(context.Context, string) (*v1.DockerOCIImageConfig, error) {
		return imageConfig(), nil
	}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"services:", "web:", "image: alpine:3", "./config"} {
		if !strings.Contains(yaml, want) {
			t.Fatalf("yaml missing %q:\n%s", want, yaml)
		}
	}
	// 具名卷由反推结果自行声明为 external，加载时不再需要补齐。
	if !strings.Contains(yaml, "volumes:\n  app-data:\n    external: true") {
		t.Fatalf("named volume declaration missing:\n%s", yaml)
	}
	if _, err := ProjectLoadContent(t.Context(), yaml, dir, "web", nil); err != nil {
		t.Fatalf("generated yaml is not loadable: %v", err)
	}

	joined, err := DockerProjectYAMLFromInspects(t.Context(), []container.InspectResponse{info}, nil, "demo", dir, nil)
	if err != nil || !strings.Contains(joined, "name: demo") {
		t.Fatalf("multi-inspect yaml = %s (%v)", joined, err)
	}
}

func TestMarshalDockerValueConverters(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want uint32
	}{{"8080", 8080}, {"8080/tcp", 8080}, {"bad", 0}, {"-1", 0}} {
		if got := parsePort(tt.in); got != tt.want {
			t.Fatalf("parsePort(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
	for _, tt := range []struct {
		in   string
		want bool
	}{{"abcdef123456", true}, {strings.Repeat("a", 64), true}, {"abcdef12345", false}, {"ABCDEF123456", false}, {strings.Repeat("z", 12), false}} {
		if got := isGeneratedID(tt.in); got != tt.want {
			t.Fatalf("isGeneratedID(%q) = %v", tt.in, got)
		}
	}
	if restartPolicy("") != "" || restartPolicy("no") != "" || restartPolicy("always") != "always" {
		t.Fatal("restartPolicy mapping changed")
	}
	if got := extraHostsToMap([]string{"a:1.1.1.1", "a:2.2.2.2", ":bad", "broken"}); len(got) != 1 || len(got["a"]) != 2 {
		t.Fatalf("extraHostsToMap = %v", got)
	}
	if got := extraHostsToMap([]string{"broken"}); got != nil {
		t.Fatalf("invalid hosts = %v, want nil", got)
	}
	if got := tmpfsToList(map[string]string{"/run": "size=64m", "/cache": ""}); len(got) != 2 || !strings.Contains(strings.Join(got, ","), "/run:size=64m") {
		t.Fatalf("tmpfsToList = %v", got)
	}
	if got := inspectUlimits([]*container.Ulimit{nil, {Name: ""}}); got != nil {
		t.Fatalf("invalid ulimits = %v, want nil", got)
	}
	if got := inspectDeviceMappings(nil); got != nil {
		t.Fatalf("empty device mappings = %v, want nil", got)
	}
	if got := int64Value(nil); got != 0 {
		t.Fatalf("int64Value(nil) = %d", got)
	}
	v := int64(7)
	if got := int64Value(&v); got != 7 {
		t.Fatalf("int64Value = %d", got)
	}
	if imageHasExposedPort(imageConfig(), "80/tcp") != true || imageHasExposedPort(imageConfig(), "81/tcp") != false || imageHasExposedPort(nil, "80/tcp") {
		t.Fatal("imageHasExposedPort mismatch")
	}
}

func TestInspectPathAndNameHelpers(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "data")
	if got := relativeBindSource(nested, dir); got != "./data" {
		t.Fatalf("relativeBindSource = %q", got)
	}
	for _, source := range []string{"", dir, "/outside/data", "relative/path"} {
		if got := relativeBindSource(source, dir); got != source {
			t.Fatalf("relativeBindSource(%q) = %q, want unchanged", source, got)
		}
	}
	if got := relativeBindSource(nested, ""); got != nested {
		t.Fatalf("empty base = %q", got)
	}
	if got := inspectMountSource(container.MountPoint{Type: mount.TypeBind, Source: nested}, dir); got != "./data" {
		t.Fatalf("bind mount source = %q", got)
	}
	if got := inspectMountSource(container.MountPoint{Type: mount.TypeVolume, Name: "vol", Source: "/mnt/vol"}, dir); got != "vol" {
		t.Fatalf("named volume source = %q", got)
	}
	if got := inspectMountSource(container.MountPoint{Type: mount.TypeTmpfs, Source: "tmpfs"}, dir); got != "tmpfs" {
		t.Fatalf("tmpfs source = %q", got)
	}
	if got := dockerInspectName(newInspect("id", "/web", "")); got != "web" {
		t.Fatalf("dockerInspectName = %q", got)
	}
	if got := dockerInspectName(newInspect("id", "", "")); got != "id" {
		t.Fatalf("nameless inspect = %q", got)
	}
	if got := dockerComposeServiceName(container.InspectResponse{}); got != "" {
		t.Fatalf("config-less service name = %q", got)
	}
	info := inspectFixture(dir)
	info.Config.Labels[ComposeServiceLabel] = "api"
	info.Config.Labels[ComposeOneoffLabel] = "TRUE"
	if dockerComposeServiceName(info) != "api" || !dockerComposeOneoff(info) {
		t.Fatal("compose labels were not read")
	}
	info.Config.Labels[ComposeOneoffLabel] = "False"
	if dockerComposeOneoff(info) {
		t.Fatal("oneoff=False treated as oneoff")
	}
}

func TestDockerInspectKeepsExtraNetworksForPreflight(t *testing.T) {
	info := inspectFixture(t.TempDir())
	info.HostConfig.NetworkMode = "bridge"
	info.NetworkSettings.Networks["bridge"] = nil
	project, err := ProjectFromDockerInspect(info, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := project.Services["web"]
	if len(svc.Networks) != 2 || svc.NetworkMode != "" {
		t.Fatalf("runtime networks were hidden by the bridge mode: %+v", svc)
	}
	if _, err := ServiceToDockerCreateSpec(project, svc); err == nil {
		t.Fatal("redeploy would silently replace a multi-network container")
	}
}

func TestApplyInspectNetworkBuiltinMode(t *testing.T) {
	svc := &types.ServiceConfig{}
	info := inspectFixture(t.TempDir())
	info.HostConfig.NetworkMode = "host"
	if networks := applyInspectNetworks(svc, info, "web"); networks != nil || svc.NetworkMode != "host" {
		t.Fatalf("builtin mode = %q, networks = %v", svc.NetworkMode, networks)
	}
	info.HostConfig.NetworkMode = "custom"
	info.NetworkSettings = nil
	if networks := applyInspectNetworks(svc, info, "web"); networks != nil || svc.NetworkMode != "custom" {
		t.Fatalf("settings-less mode = %q, networks = %v", svc.NetworkMode, networks)
	}
}
