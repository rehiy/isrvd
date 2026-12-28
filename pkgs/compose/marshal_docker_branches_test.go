package compose

import (
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"
	"github.com/moby/docker-image-spec/specs-go/v1"
)

func TestApplyInspectBindFallbackAndPortSkips(t *testing.T) {
	info := newInspect("id", "/name", "image")
	info.HostConfig = &container.HostConfig{
		Binds: []string{"/data:/app:ro", "invalid", "./conf:/etc:rw", "/tmp:/tmp"},
		PortBindings: nat.PortMap{
			"80/tcp":  nil,
			"443/tcp": {{HostPort: "8443"}},
		},
	}
	info.Config = &container.Config{ExposedPorts: nat.PortSet{
		"443/tcp": {}, "443/udp": {}, "7000/tcp": {}, "9000/tcp": {},
	}}
	imageConfig := &v1.DockerOCIImageConfig{ExposedPorts: map[string]struct{}{"9000/tcp": {}}}
	svc := &types.ServiceConfig{}
	projectVolumes := applyInspectVolumes(svc, info, "/project")
	applyInspectPorts(svc, info, imageConfig)

	if len(projectVolumes) != 0 {
		t.Fatalf("bind volumes should not be declared: %+v", projectVolumes)
	}

	if len(svc.Volumes) != 3 || !svc.Volumes[0].ReadOnly || svc.Volumes[0].Target != "/app" || svc.Volumes[1].ReadOnly {
		t.Fatalf("bind fallback = %+v", svc.Volumes)
	}
	if len(svc.Ports) != 1 || svc.Ports[0].Published != "8443" {
		t.Fatalf("published ports = %+v", svc.Ports)
	}
	// 已发布端口不重复写入 expose；同号不同协议要保留后缀，否则会退化成重复条目。
	if len(svc.Expose) != 2 || svc.Expose[0] != "443/udp" || svc.Expose[1] != "7000" {
		t.Fatalf("exposed ports = %+v", svc.Expose)
	}
}

func TestDockerProjectYAMLFailureBranches(t *testing.T) {
	if _, err := DockerProjectYAMLFromInspect(t.Context(), container.InspectResponse{}, nil, "", nil); err == nil {
		t.Fatal("incomplete inspect accepted")
	}
	if _, err := DockerProjectYAMLFromInspects(t.Context(), nil, nil, "", "", nil); err == nil {
		t.Fatal("empty project name accepted")
	}
	if _, err := ProjectFromDockerInspects([]container.InspectResponse{
		newInspect("id", "/name", "image"),
	}, nil, "proj", ""); err == nil {
		t.Fatal("incomplete service inspect accepted")
	}

	info := newInspect("id", "/name", "image")
	info.Config = &container.Config{Image: "alpine:3", StopSignal: "SIGTERM"}
	info.HostConfig = &container.HostConfig{}
	svc, _, _, err := serviceFromDockerInspect(info, &v1.DockerOCIImageConfig{StopSignal: "SIGKILL"}, "", "svc", "name")
	if err != nil || svc.StopSignal != "SIGTERM" {
		t.Fatalf("stop signal diff = %+v (%v)", svc, err)
	}
}

func TestApplyInspectHelpersEarlyReturns(t *testing.T) {
	info := newInspect("id", "/name", "image")
	if dockerComposeOneoff(info) {
		t.Fatal("inspect without config reported as oneoff")
	}
	info.HostConfig = &container.HostConfig{}
	svc := &types.ServiceConfig{}
	applyInspectResources(svc, info)
	applyInspectDeviceRequests(svc, info)
	if svc.Deploy != nil {
		t.Fatalf("empty resources created a deploy config: %+v", svc.Deploy)
	}
	if got := tmpfsToList(nil); got != nil {
		t.Fatalf("tmpfsToList(nil) = %+v", got)
	}
	if got := extraHostsToMap(nil); got != nil {
		t.Fatalf("extraHostsToMap(nil) = %+v", got)
	}
}
