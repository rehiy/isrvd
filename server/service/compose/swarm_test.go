package compose

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/api/types/registry"
	dockerswarm "github.com/docker/docker/api/types/swarm"

	pkgCompose "isrvd/pkgs/compose"
	"isrvd/pkgs/docker"
	"isrvd/pkgs/swarm"
	"isrvd/server/config"
)

func TestSwarmComposeDelegatesImagePull(t *testing.T) {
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

	const image = "registry.example.test/app:latest"
	const auth = "test-registry-auth"
	const pullError = "image pulls disabled on this daemon"
	firstDigest := "sha256:" + strings.Repeat("1", 64)
	secondDigest := "sha256:" + strings.Repeat("2", 64)
	var mu sync.Mutex
	var current dockerswarm.Service
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("API-Version", "1.51")
		_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		var response any
		switch {
		case r.URL.Path == "/_ping":
			return
		case path == "services/app" && current.ID == "":
			http.Error(w, `{"message":"service not found"}`, http.StatusNotFound)
			return
		case path == "services/app" || path == "services/test-service":
			response = current
		case path == "networks/example_default":
			response = map[string]string{"Name": "example_default"}
		case path == "distribution/"+image+"/json":
			if r.Header.Get(registry.AuthHeader) != auth {
				t.Error("registry auth missing from digest lookup")
			}
			digest := firstDigest
			if current.ID != "" {
				digest = secondDigest
			}
			response = map[string]any{"Descriptor": map[string]string{"digest": digest}}
		case path == "services/create" || path == "services/test-service/update":
			if r.Header.Get(registry.AuthHeader) != auth {
				t.Error("registry auth missing from service spec submission")
			}
			var spec dockerswarm.ServiceSpec
			if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			previous := current.Spec
			current.PreviousSpec = &previous
			current.Spec = spec
			current.ID = "test-service"
			current.Version.Index++
			response = map[string]string{"ID": current.ID}
		case path == "containers/app/json":
			http.Error(w, `{"message":"container not found"}`, http.StatusNotFound)
			return
		case path == "images/create":
			http.Error(w, `{"message":"`+pullError+`"}`, http.StatusForbidden)
			return
		default:
			t.Errorf("unexpected Docker request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(engine.Close)

	dockerClient, err := docker.NewDockerService(&docker.DockerConfig{
		Host: strings.Replace(engine.URL, "http://", "tcp://", 1), ContainerRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dockerClient.Close() })
	swarmClient := swarm.NewSwarmService(dockerClient.Client(), func(string) string { return auth })
	svc, err := NewService(dockerClient, swarmClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	content := "name: example\nservices:\n  app:\n    image: " + image + "\n"
	assertImage := func(digest string) {
		t.Helper()
		service, err := swarmClient.ServiceInspectRaw(ctx, "test-service")
		if err != nil {
			t.Fatal(err)
		}
		if got := service.Spec.TaskTemplate.ContainerSpec.Image; got != image+"@"+digest {
			t.Fatalf("image = %q, want %s@%s", got, image, digest)
		}
	}
	if _, err := svc.SwarmDeploy(ctx, DeployRequest{Content: content, ForcePull: true}); err != nil {
		t.Fatalf("Swarm deploy: %v", err)
	}
	assertImage(firstDigest)
	if _, err := svc.SwarmRedeploy(ctx, "example", RedeployRequest{Content: &content, ForcePull: true}); err != nil {
		t.Fatalf("Swarm redeploy: %v", err)
	}
	assertImage(secondDigest)
	standalone := strings.Replace(content, "name: example", "name: standalone", 1)
	if _, err := svc.DockerDeploy(ctx, DeployRequest{Content: standalone, ForcePull: true}); err == nil || !strings.Contains(err.Error(), pullError) {
		t.Fatalf("Docker deploy should pre-pull the image, got %v", err)
	}
}

func TestSwarmRuntimeProjectFiltersGeneratedLabels(t *testing.T) {
	service := dockerswarm.Service{Spec: dockerswarm.ServiceSpec{
		Annotations: dockerswarm.Annotations{Name: "app", Labels: map[string]string{
			swarmUpdateTokenLabel:        "update",
			"example.label":              "public",
			"com.docker.stack.namespace": "demo",
			"com.docker.stack.image":     "alpine",
		}},
		TaskTemplate: dockerswarm.TaskSpec{ContainerSpec: &dockerswarm.ContainerSpec{Image: "alpine"}},
	}}
	raw, err := pkgCompose.ProjectFromSwarmInspect(service, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := raw.Services["app"].Deploy.Labels[swarmUpdateTokenLabel]; got != "update" {
		t.Fatalf("SDK conversion must preserve labels, update label = %q", got)
	}
	filtered, err := swarmRuntimeProject(service, "")
	if err != nil {
		t.Fatal(err)
	}
	labels := filtered.Services["app"].Deploy.Labels
	if _, exists := labels[swarmUpdateTokenLabel]; exists || labels["example.label"] != "public" {
		t.Fatalf("unexpected runtime Compose labels: %v", labels)
	}
	for _, key := range []string{"com.docker.stack.namespace", "com.docker.stack.image"} {
		if _, exists := labels[key]; exists {
			t.Fatalf("generated label %s kept: %v", key, labels)
		}
	}
	if service.Spec.Labels[swarmUpdateTokenLabel] != "update" {
		t.Fatal("runtime Compose projection mutated the source service")
	}
}

func TestSwarmRuntimeProjectDropsDefaultDeployValues(t *testing.T) {
	render := func(t *testing.T, service dockerswarm.Service) string {
		t.Helper()
		raw, err := pkgCompose.ProjectFromSwarmInspect(service, "")
		if err != nil {
			t.Fatal(err)
		}
		if raw.Services["app"].Deploy == nil {
			t.Fatal("SDK conversion must keep the deploy section")
		}
		project, err := swarmRuntimeProject(service, "")
		if err != nil {
			t.Fatal(err)
		}
		project.Name = "demo"
		data, err := pkgCompose.ProjectToYAML(project)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	t.Run("默认值不写进 Compose", func(t *testing.T) {
		zero := time.Duration(0)
		maxZero := uint64(0)
		one := uint64(1)
		// 与 docker service inspect 对未声明参数的返回一致：默认值同样出现在 spec 里。
		data := render(t, dockerswarm.Service{Spec: dockerswarm.ServiceSpec{
			Annotations: dockerswarm.Annotations{Name: "app"},
			TaskTemplate: dockerswarm.TaskSpec{
				ContainerSpec: &dockerswarm.ContainerSpec{Image: "alpine"},
				Resources: &dockerswarm.ResourceRequirements{
					Limits:       &dockerswarm.Limit{},
					Reservations: &dockerswarm.Resources{},
				},
				Placement:     &dockerswarm.Placement{},
				RestartPolicy: &dockerswarm.RestartPolicy{Condition: dockerswarm.RestartPolicyConditionAny, Delay: &zero, MaxAttempts: &maxZero, Window: &zero},
			},
			Mode: dockerswarm.ServiceMode{Replicated: &dockerswarm.ReplicatedService{Replicas: &one}},
			EndpointSpec: &dockerswarm.EndpointSpec{
				Mode: dockerswarm.ResolutionModeVIP,
				Ports: []dockerswarm.PortConfig{
					{TargetPort: 80, PublishedPort: 8080, Protocol: dockerswarm.PortConfigProtocolTCP, PublishMode: dockerswarm.PortConfigPublishModeIngress},
				},
			},
			UpdateConfig: &dockerswarm.UpdateConfig{
				Parallelism: 1, FailureAction: "pause", Monitor: 5 * time.Second, Order: "stop-first",
			},
			RollbackConfig: &dockerswarm.UpdateConfig{
				Parallelism: 1, FailureAction: "pause", Monitor: 5 * time.Second, Order: "stop-first",
			},
		}})
		if strings.Contains(data, "deploy:") {
			t.Fatalf("默认值不应反推为 Compose 配置：\n%s", data)
		}
		for _, unwanted := range []string{"mode: ingress", "protocol: tcp"} {
			if strings.Contains(data, unwanted) {
				t.Fatalf("默认值 %q 不应反推为 Compose 配置：\n%s", unwanted, data)
			}
		}
	})
	t.Run("显式声明保留", func(t *testing.T) {
		zero := time.Duration(0)
		maxThree := uint64(3)
		three := uint64(3)
		two := uint64(2)
		data := render(t, dockerswarm.Service{Spec: dockerswarm.ServiceSpec{
			Annotations: dockerswarm.Annotations{Name: "app"},
			TaskTemplate: dockerswarm.TaskSpec{
				ContainerSpec: &dockerswarm.ContainerSpec{Image: "alpine"},
				Resources: &dockerswarm.ResourceRequirements{
					Limits:       &dockerswarm.Limit{NanoCPUs: 500000000},
					Reservations: &dockerswarm.Resources{},
				},
				RestartPolicy: &dockerswarm.RestartPolicy{Condition: dockerswarm.RestartPolicyConditionOnFailure, Delay: &zero, MaxAttempts: &maxThree},
			},
			Mode: dockerswarm.ServiceMode{Replicated: &dockerswarm.ReplicatedService{Replicas: &three}},
			EndpointSpec: &dockerswarm.EndpointSpec{
				Mode: dockerswarm.ResolutionModeDNSRR,
				Ports: []dockerswarm.PortConfig{
					{TargetPort: 80, PublishedPort: 8080, Protocol: dockerswarm.PortConfigProtocolTCP, PublishMode: dockerswarm.PortConfigPublishModeIngress},
					{TargetPort: 53, PublishedPort: 5353, Protocol: dockerswarm.PortConfigProtocolUDP, PublishMode: dockerswarm.PortConfigPublishModeHost},
				},
			},
			UpdateConfig:   &dockerswarm.UpdateConfig{Parallelism: two, FailureAction: "pause", Monitor: 5 * time.Second, Order: "start-first"},
			RollbackConfig: &dockerswarm.UpdateConfig{Parallelism: 1, FailureAction: "pause", Monitor: 5 * time.Second, Order: "stop-first"},
		}})
		for _, want := range []string{"replicas: 3", "endpoint_mode: dnsrr", "condition: on-failure", "max_attempts: 3", "cpus", "parallelism: 2", "order: start-first", "protocol: udp", "mode: host"} {
			if !strings.Contains(data, want) {
				t.Fatalf("%q missing from runtime Compose:\n%s", want, data)
			}
		}
		for _, unwanted := range []string{"mode: replicated", "rollback_config", "failure_action", "monitor:", "parallelism: 1", "mode: ingress", "protocol: tcp"} {
			if strings.Contains(data, unwanted) {
				t.Fatalf("%q should not be reverse-derived:\n%s", unwanted, data)
			}
		}
	})
	t.Run("反推结果重新部署得到同一个服务", func(t *testing.T) {
		zero := time.Duration(0)
		maxThree := uint64(3)
		three := uint64(3)
		two := uint64(2)
		data := render(t, dockerswarm.Service{Spec: dockerswarm.ServiceSpec{
			Annotations: dockerswarm.Annotations{Name: "app"},
			TaskTemplate: dockerswarm.TaskSpec{
				ContainerSpec: &dockerswarm.ContainerSpec{Image: "alpine"},
				Resources: &dockerswarm.ResourceRequirements{
					Limits:       &dockerswarm.Limit{NanoCPUs: 500000000, MemoryBytes: 64 << 20},
					Reservations: &dockerswarm.Resources{},
				},
				RestartPolicy: &dockerswarm.RestartPolicy{Condition: dockerswarm.RestartPolicyConditionOnFailure, Delay: &zero, MaxAttempts: &maxThree},
			},
			Mode: dockerswarm.ServiceMode{Replicated: &dockerswarm.ReplicatedService{Replicas: &three}},
			EndpointSpec: &dockerswarm.EndpointSpec{
				Mode: dockerswarm.ResolutionModeDNSRR,
				Ports: []dockerswarm.PortConfig{
					{TargetPort: 80, PublishedPort: 8080, Protocol: dockerswarm.PortConfigProtocolTCP, PublishMode: dockerswarm.PortConfigPublishModeIngress},
					{TargetPort: 53, PublishedPort: 5353, Protocol: dockerswarm.PortConfigProtocolUDP, PublishMode: dockerswarm.PortConfigPublishModeHost},
				},
			},
			UpdateConfig: &dockerswarm.UpdateConfig{Parallelism: two, FailureAction: "pause", Monitor: 5 * time.Second, Order: "start-first"},
		}})
		project, err := pkgCompose.ProjectLoadContent(t.Context(), data, t.TempDir(), "demo", nil)
		if err != nil {
			t.Fatalf("反推的 Compose 无法加载：%v\n%s", err, data)
		}
		spec, err := pkgCompose.ServiceToSwarmSpec(project, project.Services["app"])
		if err != nil {
			t.Fatal(err)
		}
		// 用户声明的每一项都必须还原成原来的 service spec，默认值可以靠 Docker 补齐。
		if spec.Mode.Replicated == nil || spec.Mode.Replicated.Replicas == nil || *spec.Mode.Replicated.Replicas != 3 {
			t.Fatalf("replicas lost: %+v", spec.Mode)
		}
		if spec.EndpointSpec.Mode != dockerswarm.ResolutionModeDNSRR {
			t.Fatalf("endpoint mode lost: %q", spec.EndpointSpec.Mode)
		}
		limits := spec.TaskTemplate.Resources.Limits
		if limits == nil || limits.NanoCPUs != 500000000 || limits.MemoryBytes != 64<<20 {
			t.Fatalf("limits lost: %+v", limits)
		}
		policy := spec.TaskTemplate.RestartPolicy
		if policy == nil || policy.Condition != dockerswarm.RestartPolicyConditionOnFailure || policy.MaxAttempts == nil || *policy.MaxAttempts != 3 {
			t.Fatalf("restart policy lost: %+v", policy)
		}
		if spec.UpdateConfig == nil || spec.UpdateConfig.Parallelism != 2 || spec.UpdateConfig.Order != "start-first" {
			t.Fatalf("update config lost: %+v", spec.UpdateConfig)
		}
		if spec.RollbackConfig != nil {
			t.Fatalf("全默认的 rollback config 不应存在：%+v", spec.RollbackConfig)
		}
		ports := spec.EndpointSpec.Ports
		if len(ports) != 2 || ports[0].TargetPort != 80 || ports[0].Protocol != dockerswarm.PortConfigProtocolTCP || ports[0].PublishMode != dockerswarm.PortConfigPublishModeIngress ||
			ports[1].TargetPort != 53 || ports[1].Protocol != dockerswarm.PortConfigProtocolUDP || ports[1].PublishMode != dockerswarm.PortConfigPublishModeHost {
			t.Fatalf("ports lost: %+v", ports)
		}
	})
}
