package compose

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
)

func TestProjectFromSwarmInspectFullSpec(t *testing.T) {
	dir := t.TempDir()
	grace := 5 * time.Second
	delay, window := time.Second, 2*time.Second
	attempts := uint64(3)
	init := true
	replicas := uint64(2)
	base := swarm.Service{
		ID: "svc-id",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "demo", Labels: map[string]string{"tier": "web"}},
			Mode:        swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
			TaskTemplate: swarm.TaskSpec{
				ContainerSpec: &swarm.ContainerSpec{
					Image: "nginx:1", Env: []string{"A=1", "B"}, Command: []string{"/entry"}, Args: []string{"-g"},
					Dir: "/app", User: "1000", Hostname: "web", Hosts: []string{"1.2.3.4 host1", "invalid"},
					Labels: map[string]string{"app": "demo"}, ReadOnly: true, StopSignal: "SIGTERM",
					Sysctls: map[string]string{"net.core.somaxconn": "1024"}, CapabilityAdd: []string{"NET_ADMIN"},
					CapabilityDrop: []string{"MKNOD"}, Groups: []string{"staff"}, TTY: true, OpenStdin: true,
					Init: &init, StopGracePeriod: &grace, OomScoreAdj: 100,
					Isolation: container.Isolation("default"),
					DNSConfig: &swarm.DNSConfig{Nameservers: []string{"8.8.8.8"}, Options: []string{"ndots:1"}, Search: []string{"example.invalid"}},
					Healthcheck: &container.HealthConfig{
						Test: []string{"CMD", "curl"}, Interval: time.Second, Timeout: 2 * time.Second,
						StartPeriod: 3 * time.Second, StartInterval: 4 * time.Second, Retries: 5,
					},
					Ulimits: []*container.Ulimit{{Name: "nofile", Soft: 1024, Hard: 2048}},
					Mounts: []mount.Mount{
						{Type: mount.TypeBind, Source: filepath.Join(dir, "data"), Target: "/data",
							BindOptions: &mount.BindOptions{Propagation: "rprivate", CreateMountpoint: true}},
						{Type: mount.TypeVolume, Source: "vol1", Target: "/cache", ReadOnly: true,
							VolumeOptions: &mount.VolumeOptions{NoCopy: true, Subpath: "sub", Labels: map[string]string{"x": "y"}}},
						{Type: mount.TypeTmpfs, Target: "/tmp"},
					},
				},
				LogDriver: &swarm.Driver{Name: "json-file", Options: map[string]string{"max-size": "10m"}},
				Resources: &swarm.ResourceRequirements{
					Limits:       &swarm.Limit{NanoCPUs: 2e9, MemoryBytes: 1 << 30, Pids: 100},
					Reservations: &swarm.Resources{NanoCPUs: 5e8, MemoryBytes: 1 << 20},
				},
				Placement: &swarm.Placement{
					Constraints: []string{"node.role==manager"}, MaxReplicas: 4,
					Preferences: []swarm.PlacementPreference{{Spread: &swarm.SpreadOver{SpreadDescriptor: "node.labels.zone"}}, {}},
				},
				RestartPolicy: &swarm.RestartPolicy{
					Condition: swarm.RestartPolicyConditionAny, Delay: &delay, MaxAttempts: &attempts, Window: &window,
				},
				Networks: []swarm.NetworkAttachmentConfig{{Target: "frontend", Aliases: []string{"web"}}},
			},
			EndpointSpec: &swarm.EndpointSpec{
				Mode: swarm.ResolutionModeVIP,
				Ports: []swarm.PortConfig{
					{TargetPort: 80, PublishedPort: 8080, Protocol: swarm.PortConfigProtocolTCP, PublishMode: swarm.PortConfigPublishModeIngress},
					{TargetPort: 53, PublishedPort: 5353},
				},
			},
			UpdateConfig:   &swarm.UpdateConfig{Parallelism: 2, Delay: time.Second, FailureAction: "pause", Monitor: time.Second, MaxFailureRatio: 0.5, Order: "start-first"},
			RollbackConfig: &swarm.UpdateConfig{Parallelism: 1, Order: "stop-first"},
		},
	}
	project, err := ProjectFromSwarmInspect(base, dir)
	if err != nil {
		t.Fatalf("ProjectFromSwarmInspect: %v", err)
	}
	svc := project.Services["demo"]
	if svc.Image != "nginx:1" || svc.WorkingDir != "/app" || svc.User != "1000" || !svc.Tty || !svc.StdinOpen || !svc.ReadOnly {
		t.Fatalf("basic conversion = %+v", svc)
	}
	if len(svc.DNS) != 1 || len(svc.DNSOpts) != 1 || len(svc.DNSSearch) != 1 || svc.HealthCheck == nil || svc.HealthCheck.Retries == nil || *svc.HealthCheck.Retries != 5 {
		t.Fatalf("DNS/health = %+v, %+v", svc.DNS, svc.HealthCheck)
	}
	if svc.Logging == nil || svc.Logging.Driver != "json-file" || len(svc.Ulimits) != 1 || svc.StopGracePeriod == nil {
		t.Fatalf("logging/ulimits = %+v, %+v", svc.Logging, svc.Ulimits)
	}
	if svc.Deploy == nil || svc.Deploy.Mode != "replicated" || *svc.Deploy.Replicas != 2 || svc.Deploy.EndpointMode != "vip" || svc.Deploy.Labels["tier"] != "web" {
		t.Fatalf("deploy = %+v", svc.Deploy)
	}
	if svc.Deploy.Resources.Limits == nil || svc.Deploy.Resources.Limits.NanoCPUs != 2 || svc.Deploy.Resources.Reservations == nil || svc.Deploy.Placement.MaxReplicas != 4 || len(svc.Deploy.Placement.Preferences) != 1 {
		t.Fatalf("resources/placement = %+v", svc.Deploy)
	}
	if svc.Deploy.RestartPolicy == nil || svc.Deploy.UpdateConfig == nil || svc.Deploy.RollbackConfig == nil || *svc.Deploy.UpdateConfig.Parallelism != 2 {
		t.Fatalf("policies = %+v", svc.Deploy)
	}
	if len(svc.Ports) != 2 || svc.Ports[0].Mode != "ingress" || svc.Ports[1].Protocol != "tcp" || svc.Ports[1].Published != "5353" {
		t.Fatalf("ports = %+v", svc.Ports)
	}
	if len(svc.Volumes) != 3 || svc.Volumes[0].Source != "./data" || svc.Volumes[0].Bind == nil || svc.Volumes[1].Volume == nil || svc.Volumes[2].Source != "" {
		t.Fatalf("volumes = %+v", svc.Volumes)
	}
	if project.Volumes["vol1"].Name != "vol1" || !project.Volumes["vol1"].External || svc.Networks["frontend"].Aliases[0] != "web" || project.Networks["frontend"].Driver != "overlay" {
		t.Fatalf("project volumes/networks = %+v, %+v", project.Volumes, project.Networks)
	}
	// Global 模式 + 最小 Deploy 创建路径（labels 触发）
	global := base
	global.Spec.Mode = swarm.ServiceMode{Global: &swarm.GlobalService{}}
	global.Spec.TaskTemplate.Resources = nil
	global.Spec.TaskTemplate.Placement = nil
	global.Spec.UpdateConfig = nil
	global.Spec.RollbackConfig = nil
	global.Spec.TaskTemplate.RestartPolicy = nil
	global.Spec.EndpointSpec = nil
	if got, err := ProjectFromSwarmInspect(global, ""); err != nil || got.Services["demo"].Deploy.Mode != "global" {
		t.Fatalf("global mode = %+v, %v", got, err)
	}
	// 无 Mode、仅 Constraints 触发 Deploy 创建
	minimal := swarm.Service{Spec: swarm.ServiceSpec{
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{Image: "alpine"},
			Placement:     &swarm.Placement{Constraints: []string{"node.role==worker"}},
		},
	}}
	if got, err := ProjectFromSwarmInspect(minimal, ""); err != nil || got.Services[got.Name].Deploy == nil || len(got.Services[got.Name].Deploy.Placement.Constraints) != 1 {
		t.Fatalf("constraint-only deploy = %+v, %v", got, err)
	}
	// 仅 Resources 触发 Deploy 创建
	onlyResources := swarm.Service{Spec: swarm.ServiceSpec{TaskTemplate: swarm.TaskSpec{
		ContainerSpec: &swarm.ContainerSpec{Image: "alpine"},
		Resources:     &swarm.ResourceRequirements{Limits: &swarm.Limit{MemoryBytes: 1024}},
	}}}
	if got, err := ProjectFromSwarmInspect(onlyResources, ""); err != nil || got.Services[got.Name].Deploy == nil {
		t.Fatalf("resource-only deploy = %+v, %v", got, err)
	}
	// 仅 EndpointSpec.Mode 触发 Deploy 创建
	onlyEndpoint := swarm.Service{Spec: swarm.ServiceSpec{
		TaskTemplate: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{Image: "alpine"}},
		EndpointSpec: &swarm.EndpointSpec{Mode: "dnsrr"},
	}}
	if got, err := ProjectFromSwarmInspect(onlyEndpoint, ""); err != nil || got.Services[got.Name].Deploy.EndpointMode != "dnsrr" {
		t.Fatalf("endpoint-only deploy = %+v, %v", got, err)
	}
	if got := swarmExtraHostsToMap([]string{"", "only-one"}); got != nil {
		t.Fatalf("invalid hosts = %+v", got)
	}
	if got := swarmUpdateConfigToCompose(nil); got != nil {
		t.Fatalf("nil update config = %+v", got)
	}
}
