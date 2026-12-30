package compose

import (
	"reflect"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
	"github.com/docker/go-connections/nat"
)

const specYAML = `name: demo
services:
  app:
    image: alpine:3
    command: ["sh", "-c", "echo hi"]
    entrypoint: ["/entrypoint.sh"]
    environment:
      B: "2"
      A: "1"
    labels:
      tier: backend
    restart: always
    working_dir: /srv
    user: app
    hostname: app-host
    tty: true
    stdin_open: true
    stop_signal: SIGUSR1
    privileged: true
    cap_add: [NET_ADMIN]
    dns: ["1.1.1.1"]
    dns_opt: ["ndots:1"]
    extra_hosts:
      - "local:127.0.0.1"
    expose: ["9090"]
    ports:
      - "127.0.0.1:8080:80/tcp"
      - "53:53/udp"
    volumes:
      - "./data:/data:ro"
      - "app-data:/var/data"
    tmpfs:
      - "/run:size=64m"
    ulimits:
      nofile: 1024
      nproc:
        soft: 10
        hard: 20
    devices:
      - "/dev/null:/dev/zero:rw"
    sysctls:
      net.core.somaxconn: "1024"
    deploy:
      replicas: 3
      resources:
        limits:
          cpus: "1.5"
          memory: 64M
        reservations:
          cpus: "0.5"
          memory: 32M
          devices:
            - driver: nvidia
              count: 1
              capabilities: [gpu]
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost"]
      interval: 5s
      retries: 3
    logging:
      driver: json-file
      options:
        max-size: 10m
networks:
  frontend:
    name: prod-net
volumes:
  app-data:
    external: true
`

func loadSpecProject(t *testing.T) (*types.Project, types.ServiceConfig) {
	t.Helper()
	project, err := ProjectLoadContent(t.Context(), specYAML, t.TempDir(), "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	svc, ok := project.Services["app"]
	if !ok {
		t.Fatalf("services = %v", project.Services)
	}
	return project, svc
}

func TestDockerCommandArrayPreservesInterpolatedArgument(t *testing.T) {
	const url = "https://example.test/?a=1&b=2"
	const header = "X-Label: hello world"
	t.Setenv("ISRVD_TEST_TARGET_URL", url)
	t.Setenv("ISRVD_TEST_HEADER", header)
	const content = `services:
  app:
    image: alpine:3
    command: ["curl", "${ISRVD_TEST_TARGET_URL}", "--header", "${ISRVD_TEST_HEADER}"]
`
	project, err := ProjectLoadContent(t.Context(), content, t.TempDir(), "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := ServiceToDockerCreateSpec(project, project.Services["app"])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"curl", url, "--header", header}
	if got := []string(spec.Config.Cmd); !reflect.DeepEqual(got, want) {
		t.Fatalf("command = %q, want %q", got, want)
	}
}

func TestDockerSingleNetwork(t *testing.T) {
	for _, name := range []string{"demo_frontend", "bridge"} {
		t.Run(name, func(t *testing.T) {
			project := &types.Project{Networks: types.Networks{"frontend": {Name: name}}}
			svc := types.ServiceConfig{Name: "app", Image: "alpine", Networks: map[string]*types.ServiceNetworkConfig{"frontend": nil}}
			spec, err := ServiceToDockerCreateSpec(project, svc)
			if err != nil {
				t.Fatal(err)
			}
			if string(spec.HostConfig.NetworkMode) != name || spec.NetworkingConfig != nil {
				t.Fatalf("mode = %q, endpoint settings = %v", spec.HostConfig.NetworkMode, spec.NetworkingConfig)
			}
		})
	}
}

func TestDockerRejectsUnsupportedNetworkOptions(t *testing.T) {
	for field, cfg := range map[string]*types.ServiceNetworkConfig{
		"driver_opts":            {DriverOpts: types.Options{"option": "value"}},
		"gw_priority":            {GatewayPriority: 1},
		"interface_name":         {InterfaceName: "eth1"},
		"ipv4_address":           {Ipv4Address: "192.0.2.3"},
		"ipv6_address":           {Ipv6Address: "2001:db8::3"},
		"link_local_ips":         {LinkLocalIPs: []string{"169.254.1.2"}},
		"mac_address":            {MacAddress: "02:42:c0:00:02:03"},
		"priority":               {Priority: 1},
		"use_service_name_alias": {UseServiceNameAlias: new(false)},
	} {
		t.Run(field, func(t *testing.T) {
			svc := types.ServiceConfig{Name: "app", Image: "alpine", Networks: map[string]*types.ServiceNetworkConfig{"frontend": cfg}}
			if _, err := ServiceToDockerCreateSpec(nil, svc); err == nil || !strings.Contains(err.Error(), field) {
				t.Fatalf("network option %s not rejected: %v", field, err)
			}
		})
	}
	svc := types.ServiceConfig{Name: "app", Image: "alpine", NetworkMode: "service:other"}
	if _, err := ServiceToDockerCreateSpec(nil, svc); err == nil || !strings.Contains(err.Error(), svc.NetworkMode) {
		t.Fatalf("service network mode not rejected: %v", err)
	}
}

func TestDockerHealthcheck(t *testing.T) {
	project, svc := loadSpecProject(t)
	spec, err := ServiceToDockerCreateSpec(project, svc)
	if err != nil {
		t.Fatal(err)
	}
	if h := spec.Config.Healthcheck; h == nil || h.Retries != 3 || h.Test[0] != "CMD" {
		t.Fatalf("healthcheck did not survive conversion: %+v", h)
	}
	svc.HealthCheck = &types.HealthCheckConfig{Disable: true}
	if disabled, err := ServiceToDockerCreateSpec(project, svc); err != nil || !reflect.DeepEqual(disabled.Config.Healthcheck.Test, []string{"NONE"}) {
		t.Fatalf("disabled healthcheck not preserved: %+v, %v", disabled.Config, err)
	}
}

func TestServiceToDockerCreateSpec(t *testing.T) {
	project, svc := loadSpecProject(t)
	if _, err := ServiceToDockerCreateSpec(project, types.ServiceConfig{Name: "empty"}); err == nil {
		t.Fatal("service without image accepted")
	}
	spec, err := ServiceToDockerCreateSpec(project, svc)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Name != "app" || spec.Config.Image != "alpine:3" || spec.Config.WorkingDir != "/srv" || spec.Config.User != "app" {
		t.Fatalf("config = %+v", spec.Config)
	}
	if !reflect.DeepEqual(spec.Config.Env, []string{"A=1", "B=2"}) || !reflect.DeepEqual([]string(spec.Config.Cmd), []string{"sh", "-c", "echo hi"}) {
		t.Fatalf("env/cmd = %v / %v", spec.Config.Env, spec.Config.Cmd)
	}
	if spec.Config.Labels[ComposeProjectLabel] != "demo" || spec.Config.Labels[ComposeServiceLabel] != "app" || spec.Config.Labels["tier"] != "backend" || spec.Config.Labels[ComposeOneoffLabel] != "False" {
		t.Fatalf("labels = %v", spec.Config.Labels)
	}
	if spec.Config.Tty != true || spec.Config.OpenStdin != true || spec.Config.StopSignal != "SIGUSR1" {
		t.Fatalf("workload flags = %+v", spec.Config)
	}
	if spec.HostConfig.RestartPolicy.Name != "always" || !spec.HostConfig.Privileged || len(spec.HostConfig.CapAdd) != 1 {
		t.Fatalf("host config = %+v", spec.HostConfig)
	}
	if !reflect.DeepEqual([]string(spec.HostConfig.ExtraHosts), []string{"local:127.0.0.1"}) || spec.HostConfig.Sysctls["net.core.somaxconn"] != "1024" {
		t.Fatalf("hosts/sysctls = %v / %v", spec.HostConfig.ExtraHosts, spec.HostConfig.Sysctls)
	}
	if _, ok := spec.Config.ExposedPorts["9090/tcp"]; !ok {
		t.Fatalf("exposed ports = %v", spec.Config.ExposedPorts)
	}
	bindings := spec.HostConfig.PortBindings["80/tcp"]
	if len(bindings) != 1 || bindings[0].HostIP != "127.0.0.1" || bindings[0].HostPort != "8080" {
		t.Fatalf("port bindings = %v", spec.HostConfig.PortBindings)
	}
	if _, ok := spec.Config.ExposedPorts["53/udp"]; !ok || spec.HostConfig.PortBindings["53/udp"][0].HostPort != "53" {
		t.Fatalf("udp ports = %v / %v", spec.Config.ExposedPorts, spec.HostConfig.PortBindings)
	}
	if len(spec.HostConfig.Mounts) != 2 || spec.HostConfig.Mounts[0].Type != mount.TypeBind || !spec.HostConfig.Mounts[0].ReadOnly || spec.HostConfig.Mounts[1].Type != mount.TypeVolume {
		t.Fatalf("mounts = %+v", spec.HostConfig.Mounts)
	}
	if spec.HostConfig.Memory != 64<<20 || spec.HostConfig.NanoCPUs != 1500000000 {
		t.Fatalf("limits = %d / %d", spec.HostConfig.Memory, spec.HostConfig.NanoCPUs)
	}
	if len(spec.HostConfig.DeviceRequests) != 1 || spec.HostConfig.DeviceRequests[0].Driver != "nvidia" || spec.HostConfig.DeviceRequests[0].Count != 1 {
		t.Fatalf("device requests = %+v", spec.HostConfig.DeviceRequests)
	}
	if got := spec.HostConfig.Tmpfs["/run"]; got != "size=64m" {
		t.Fatalf("tmpfs = %v", spec.HostConfig.Tmpfs)
	}
	if len(spec.HostConfig.Ulimits) != 2 || spec.HostConfig.Ulimits[0].Name != "nofile" || spec.HostConfig.Ulimits[0].Soft != 1024 {
		t.Fatalf("ulimits = %+v", spec.HostConfig.Ulimits)
	}
	if len(spec.HostConfig.Devices) != 1 || spec.HostConfig.Devices[0].PathOnHost != "/dev/null" || spec.HostConfig.Devices[0].CgroupPermissions != "rw" {
		t.Fatalf("devices = %+v", spec.HostConfig.Devices)
	}

	named := svc
	named.ContainerName = "demo-app"
	namedSpec, err := ServiceToDockerCreateSpec(project, named)
	if err != nil || namedSpec.Name != "demo-app" {
		t.Fatalf("container_name spec = %+v (%v)", namedSpec, err)
	}
}

func TestServiceToSwarmSpec(t *testing.T) {
	project, svc := loadSpecProject(t)
	for _, tt := range []struct {
		name string
		svc  types.ServiceConfig
		want string
	}{
		{"missing image", types.ServiceConfig{Name: "empty"}, "缺少 image"},
		{"invalid mode", func() types.ServiceConfig {
			s := svc
			deploy := *svc.Deploy
			deploy.Mode = "unknown"
			s.Deploy = &deploy
			return s
		}(), "不支持 Swarm 模式"},
		{"invalid restart", func() types.ServiceConfig {
			s := svc
			s.Deploy = nil
			s.Restart = "always:3"
			return s
		}(), "不支持重启策略"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ServiceToSwarmSpec(project, tt.svc)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}

	spec, err := ServiceToSwarmSpec(project, svc)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Name != "app" || spec.Mode.Replicated == nil || *spec.Mode.Replicated.Replicas != 3 {
		t.Fatalf("mode = %+v", spec.Mode)
	}
	cs := spec.TaskTemplate.ContainerSpec
	if cs.Image != "alpine:3" || !reflect.DeepEqual(cs.Env, []string{"A=1", "B=2"}) || !reflect.DeepEqual(cs.Hosts, []string{"127.0.0.1 local"}) {
		t.Fatalf("container spec = %+v", cs)
	}
	if spec.Labels[ComposeProjectLabel] != "demo" || spec.Labels[ComposeServiceLabel] != "app" || cs.Labels["tier"] != "backend" {
		t.Fatalf("labels = %v / %v", spec.Labels, cs.Labels)
	}
	if cs.Healthcheck == nil || cs.Healthcheck.Retries != 3 || cs.Healthcheck.Test[0] != "CMD" {
		t.Fatalf("healthcheck = %+v", cs.Healthcheck)
	}
	if spec.TaskTemplate.LogDriver == nil || spec.TaskTemplate.LogDriver.Name != "json-file" {
		t.Fatalf("log driver = %+v", spec.TaskTemplate.LogDriver)
	}
	if ports := spec.EndpointSpec.Ports; len(ports) != 2 || ports[0].PublishedPort != 8080 || ports[0].TargetPort != 80 || ports[1].Protocol != swarm.PortConfigProtocolUDP {
		t.Fatalf("ports = %+v", spec.EndpointSpec.Ports)
	}
	if len(cs.Mounts) != 2 || cs.Mounts[0].Target != "/data" || !cs.Mounts[0].ReadOnly {
		t.Fatalf("mounts = %+v", cs.Mounts)
	}
	if res := spec.TaskTemplate.Resources; res == nil || res.Limits == nil || res.Limits.MemoryBytes != 64<<20 || res.Limits.NanoCPUs != 1500000000 || res.Reservations.NanoCPUs != 500000000 {
		t.Fatalf("resources = %+v", spec.TaskTemplate.Resources)
	}
	if got := spec.TaskTemplate.RestartPolicy; got == nil || got.Condition != swarm.RestartPolicyConditionAny {
		t.Fatalf("deploy restart policy = %+v, want condition any", got)
	}
	if spec.UpdateConfig != nil || spec.RollbackConfig != nil {
		t.Fatalf("update configs = %+v / %+v", spec.UpdateConfig, spec.RollbackConfig)
	}

	global := svc
	globalDeploy := *svc.Deploy
	globalDeploy.Mode = "global"
	global.Deploy = &globalDeploy
	globalSpec, err := ServiceToSwarmSpec(project, global)
	if err != nil || globalSpec.Mode.Global == nil || globalSpec.Mode.Replicated != nil {
		t.Fatalf("global mode = %+v (%v)", globalSpec.Mode, err)
	}
}

func TestSwarmPoliciesAndConverters(t *testing.T) {
	for _, tt := range []struct {
		restart string
		want    swarm.RestartPolicyCondition
	}{
		{"always", swarm.RestartPolicyConditionAny},
		{"unless-stopped", swarm.RestartPolicyConditionAny},
		{"on-failure", swarm.RestartPolicyConditionOnFailure},
		{"no", swarm.RestartPolicyConditionNone},
		{"", ""},
	} {
		spec := &swarm.ServiceSpec{}
		if err := applySwarmPolicies(types.ServiceConfig{Name: "app", Restart: tt.restart}, spec); err != nil {
			t.Fatalf("applySwarmPolicies(%q): %v", tt.restart, err)
		}
		if tt.want == "" {
			if spec.TaskTemplate.RestartPolicy != nil {
				t.Fatalf("empty restart produced %+v", spec.TaskTemplate.RestartPolicy)
			}
			continue
		}
		if spec.TaskTemplate.RestartPolicy == nil || spec.TaskTemplate.RestartPolicy.Condition != tt.want {
			t.Fatalf("restart %q = %+v", tt.restart, spec.TaskTemplate.RestartPolicy)
		}
	}
	spec := &swarm.ServiceSpec{}
	if err := applySwarmPolicies(types.ServiceConfig{Name: "app", Restart: "on-failure:3"}, spec); err != nil {
		t.Fatal(err)
	}
	if got := spec.TaskTemplate.RestartPolicy; got == nil || got.MaxAttempts == nil || *got.MaxAttempts != 3 {
		t.Fatalf("max attempts = %+v", got)
	}
	for _, restart := range []string{"on-failure:bad", "weird", "always:3"} {
		if err := applySwarmPolicies(types.ServiceConfig{Name: "app", Restart: restart}, &swarm.ServiceSpec{}); err == nil {
			t.Fatalf("restart %q accepted", restart)
		}
	}
	if got := swarmUpdateConfig(nil); got != nil {
		t.Fatalf("swarmUpdateConfig(nil) = %+v", got)
	}
	parallelism := uint64(4)
	update := swarmUpdateConfig(&types.UpdateConfig{Parallelism: &parallelism, FailureAction: "rollback", Order: "start-first"})
	if update.Parallelism != 4 || update.FailureAction != "rollback" || update.Order != "start-first" {
		t.Fatalf("update config = %+v", update)
	}
	if got := swarmUpdateConfig(&types.UpdateConfig{}); got.Parallelism != 1 {
		t.Fatalf("default parallelism = %d", got.Parallelism)
	}
	if got := swarmHosts(types.HostsList{"a": {"1.1.1.1"}, "": {"2.2.2.2"}}); !reflect.DeepEqual(got, []string{"1.1.1.1 a"}) {
		t.Fatalf("swarmHosts = %v", got)
	}
	if got := swarmHosts(nil); got != nil {
		t.Fatalf("swarmHosts(nil) = %v", got)
	}
}

func TestDockerSpecValueConverters(t *testing.T) {
	for _, tt := range []struct {
		in, want string
	}{{"always", "always"}, {"on-failure", "on-failure"}, {"unless-stopped", "unless-stopped"}, {"", "no"}, {"no", "no"}} {
		if got := restartPolicyName(tt.in); got != tt.want {
			t.Fatalf("restartPolicyName(%q) = %q", tt.in, got)
		}
	}
	if boolPtr(false) != nil || *boolPtr(true) != true || int64Ptr(0) != nil || *int64Ptr(7) != 7 {
		t.Fatal("pointer converters mismatch")
	}
	if got := tmpfsMap(types.StringList{"/run:size=64m", "/cache", ":bad"}); !reflect.DeepEqual(got, map[string]string{"/run": "size=64m", "/cache": ""}) {
		t.Fatalf("tmpfsMap = %v", got)
	}
	if got := tmpfsMap(types.StringList{":bad"}); got != nil {
		t.Fatalf("invalid tmpfs = %v", got)
	}
	if got := stringMap(types.Mapping{"a": "1"}); !reflect.DeepEqual(got, map[string]string{"a": "1"}) {
		t.Fatalf("stringMap = %v", got)
	}
	if got := stringMap(nil); got != nil {
		t.Fatalf("stringMap(nil) = %v", got)
	}
	ulimits := dockerUlimits(map[string]*types.UlimitsConfig{
		"nofile": {Single: 1024}, "nproc": {Soft: 10, Hard: 20}, "": nil, "bad": nil,
	})
	if len(ulimits) != 2 || ulimits[0].Name != "nofile" || ulimits[0].Soft != 1024 || ulimits[1].Hard != 20 {
		t.Fatalf("dockerUlimits = %+v", ulimits)
	}
	if got := dockerUlimits(nil); got != nil {
		t.Fatalf("dockerUlimits(nil) = %v", got)
	}
	devices := dockerDeviceMappings([]types.DeviceMapping{{Source: "/dev/null"}, {Source: "/dev/zero", Target: "/dev/null", Permissions: "r"}})
	if len(devices) != 2 || devices[0].PathInContainer != "/dev/null" || devices[0].CgroupPermissions != "rwm" || devices[1].CgroupPermissions != "r" {
		t.Fatalf("dockerDeviceMappings = %+v", devices)
	}
	request := dockerDeviceRequest(types.DeviceRequest{Count: 2, IDs: []string{"gpu-0"}, Options: types.Mapping{"k": "v"}})
	if request.Count != 2 || len(request.Capabilities) != 1 || request.Capabilities[0][0] != "gpu" || request.Options["k"] != "v" {
		t.Fatalf("dockerDeviceRequest = %+v", request)
	}
	mounts := dockerMounts([]types.ServiceVolumeConfig{
		{Target: "", Source: "/tmp"},
		{Target: "/data", Source: "./data"},
		{Target: "/var/data", Source: "app-data"},
		{Target: "/anon"},
		{Target: "/broken", Source: "", Type: types.VolumeTypeBind},
	})
	if len(mounts) != 3 || mounts[0].Type != mount.TypeBind || mounts[1].Type != mount.TypeVolume || mounts[2].Target != "/anon" {
		t.Fatalf("dockerMounts = %+v", mounts)
	}
}

func TestApplyDockerPortsAndNetwork(t *testing.T) {
	config, host := &container.Config{}, &container.HostConfig{}
	applyDockerPorts(types.ServiceConfig{}, config, host)
	if config.ExposedPorts != nil || host.PortBindings != nil {
		t.Fatal("empty ports changed config")
	}
	applyDockerPorts(types.ServiceConfig{Ports: []types.ServicePortConfig{
		{Target: 0},
		{Target: 80, Published: "127.0.0.1:8080", Protocol: "TCP"},
		{Target: 443, Published: "8443", HostIP: "0.0.0.0"},
	}}, config, host)
	if config.ExposedPorts[nat.Port("80/tcp")] != struct{}{} || host.PortBindings["80/tcp"][0].HostIP != "127.0.0.1" || host.PortBindings["80/tcp"][0].HostPort != "8080" {
		t.Fatalf("ports = %v / %v", config.ExposedPorts, host.PortBindings)
	}
	if host.PortBindings["443/tcp"][0].HostIP != "0.0.0.0" {
		t.Fatalf("default host ip = %+v", host.PortBindings["443/tcp"])
	}
	applyDockerExpose(types.ServiceConfig{Expose: []string{"9090", "53/udp"}}, config)
	if _, ok := config.ExposedPorts["53/udp"]; !ok {
		t.Fatalf("expose = %v", config.ExposedPorts)
	}
	project := &types.Project{Networks: types.Networks{"frontend": {Name: "prod-net"}}}
	spec := &DockerCreateSpec{HostConfig: host}
	if err := applyDockerNetwork(project, types.ServiceConfig{Networks: map[string]*types.ServiceNetworkConfig{"frontend": {}}}, spec); err != nil || host.NetworkMode != "prod-net" {
		t.Fatalf("network mode = %q, %v", host.NetworkMode, err)
	}
	for _, mode := range []container.NetworkMode{"host", "none", "bridge", "default", "container:other", "existing-network"} {
		if err := applyDockerNetwork(project, types.ServiceConfig{NetworkMode: string(mode)}, spec); err != nil || host.NetworkMode != mode {
			t.Fatalf("explicit network mode = %q, %v; want %q", host.NetworkMode, err, mode)
		}
	}
	host = &container.HostConfig{}
	applyDockerResources(types.ServiceConfig{CPUS: 0.5, MemLimit: 32 << 20}, host)
	if host.NanoCPUs != 500000000 || host.Memory != 32<<20 {
		t.Fatalf("fallback resources = %d / %d", host.NanoCPUs, host.Memory)
	}
}
