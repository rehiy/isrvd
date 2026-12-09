package compose

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/go-connections/nat"
	"github.com/docker/go-units"
)

// ==================== Compose service -> Docker create spec ====================

// DockerCreateSpec 是 Docker SDK ContainerCreate 的参数集合。
type DockerCreateSpec struct {
	Name             string                    // 容器名称
	Config           *container.Config         // 容器配置（镜像、命令、环境等）
	HostConfig       *container.HostConfig     // 主机配置（端口、挂载、资源限制等）
	NetworkingConfig *network.NetworkingConfig // 网络配置
}

// ServiceToDockerCreateSpec 将 compose ServiceConfig 转换为 Docker SDK 创建参数。
func ServiceToDockerCreateSpec(project *types.Project, svc types.ServiceConfig) (DockerCreateSpec, error) {
	if svc.Image == "" {
		return DockerCreateSpec{}, fmt.Errorf("service %q 缺少 image", svc.Name)
	}

	name := cmp.Or(svc.ContainerName, svc.Name)
	spec := DockerCreateSpec{
		Name: name,
		Config: &container.Config{
			Image:      svc.Image,
			Domainname: svc.DomainName,
			Cmd:        []string(svc.Command),
			Entrypoint: []string(svc.Entrypoint),
			Env:        envToSlice(svc.Environment),
			WorkingDir: svc.WorkingDir,
			User:       svc.User,
			Hostname:   svc.Hostname,
			Tty:        svc.Tty,
			OpenStdin:  svc.StdinOpen,
			StopSignal: svc.StopSignal,
			Labels: buildServiceLabels(project, svc, map[string]string{
				ComposeContainerNumberLabel: "1",
				ComposeOneoffLabel:          "False",
			}),
		},
		HostConfig: &container.HostConfig{
			Privileged:     svc.Privileged,
			CapAdd:         svc.CapAdd,
			CapDrop:        svc.CapDrop,
			CgroupnsMode:   container.CgroupnsMode(svc.Cgroup),
			DNS:            []string(svc.DNS),
			DNSOptions:     svc.DNSOpts,
			DNSSearch:      []string(svc.DNSSearch),
			ExtraHosts:     svc.ExtraHosts.AsList(":"),
			GroupAdd:       svc.GroupAdd,
			Init:           svc.Init,
			IpcMode:        container.IpcMode(svc.Ipc),
			Isolation:      container.Isolation(svc.Isolation),
			PidMode:        container.PidMode(svc.Pid),
			ReadonlyRootfs: svc.ReadOnly,
			RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyMode(restartPolicyName(svc.Restart))},
			Runtime:        svc.Runtime,
			SecurityOpt:    svc.SecurityOpt,
			ShmSize:        int64(svc.ShmSize),
			Sysctls:        map[string]string(svc.Sysctls),
			Tmpfs:          tmpfsMap(svc.Tmpfs),
			UTSMode:        container.UTSMode(svc.Uts),

			// 内嵌 container.Resources
			CgroupParent:      svc.CgroupParent,
			DeviceCgroupRules: svc.DeviceCgroupRules,
			Devices:           dockerDeviceMappings(svc.Devices),
			OomKillDisable:    boolPtr(svc.OomKillDisable),
			PidsLimit:         int64Ptr(svc.PidsLimit),
			Ulimits:           dockerUlimits(svc.Ulimits),
		},
	}

	if err := applyDockerNetwork(project, svc, &spec); err != nil {
		return DockerCreateSpec{}, err
	}
	if h := svc.HealthCheck; h != nil {
		check := &container.HealthConfig{Test: slices.Clone([]string(h.Test))}
		if h.Disable {
			check.Test = []string{"NONE"}
		}
		if h.Interval != nil {
			check.Interval = time.Duration(*h.Interval)
		}
		if h.Timeout != nil {
			check.Timeout = time.Duration(*h.Timeout)
		}
		if h.StartPeriod != nil {
			check.StartPeriod = time.Duration(*h.StartPeriod)
		}
		if h.StartInterval != nil {
			check.StartInterval = time.Duration(*h.StartInterval)
		}
		if h.Retries != nil {
			if *h.Retries > uint64(^uint(0)>>1) {
				return DockerCreateSpec{}, fmt.Errorf("service %q: healthcheck retries 超出范围", svc.Name)
			}
			check.Retries = int(*h.Retries)
		}
		spec.Config.Healthcheck = check
	}
	applyDockerExpose(svc, spec.Config)
	applyDockerPorts(svc, spec.Config, spec.HostConfig)
	spec.HostConfig.Mounts = dockerMounts(svc.Volumes)
	applyDockerResources(svc, spec.HostConfig)
	applyDockerDeviceRequests(svc, spec.HostConfig)

	return spec, nil
}

// ─── 辅助函数 ───

// ==================== Docker host/config mapping ====================

func restartPolicyName(name string) string {
	switch name {
	case "always", "on-failure", "unless-stopped":
		return name
	default:
		return "no"
	}
}

func applyDockerNetwork(project *types.Project, svc types.ServiceConfig, spec *DockerCreateSpec) error {
	switch {
	case len(svc.Networks) > 1:
		return fmt.Errorf("service %q: Docker 仅支持连接一个网络", svc.Name)
	case svc.NetworkMode != "" && len(svc.Networks) != 0:
		return fmt.Errorf("service %q: Docker 不支持网络配置 %s", svc.Name, "network_mode + networks")
	case strings.HasPrefix(strings.ToLower(svc.NetworkMode), "service:"):
		return fmt.Errorf("service %q: Docker 不支持网络配置 %s", svc.Name, svc.NetworkMode)
	case svc.MacAddress != "":
		return fmt.Errorf("service %q: Docker 不支持网络配置 %s", svc.Name, "mac_address")
	}
	for key, cfg := range svc.Networks {
		if field := unsupportedDockerNetworkOption(cfg); field != "" {
			return fmt.Errorf("service %q: network %q 不支持 %s", svc.Name, key, field)
		}
		if project != nil {
			if field := unsupportedDockerNetworkDefinition(project.Networks[key]); field != "" {
				return fmt.Errorf("service %q: network %q 不支持 %s", svc.Name, key, field)
			}
		}
		name := resolveNetworkName(project, key)
		spec.HostConfig.NetworkMode = container.NetworkMode(name)
		if cfg != nil && len(cfg.Aliases) > 0 {
			if !spec.HostConfig.NetworkMode.IsUserDefined() {
				return fmt.Errorf("service %q: network %q 不支持 %s", svc.Name, key, "aliases")
			}
			spec.NetworkingConfig = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
				name: {Aliases: slices.Clone(cfg.Aliases)},
			}}
		}
		return nil
	}
	spec.HostConfig.NetworkMode = container.NetworkMode(svc.NetworkMode)
	return nil
}

func unsupportedDockerNetworkOption(cfg *types.ServiceNetworkConfig) string {
	if cfg == nil {
		return ""
	}
	switch {
	case len(cfg.DriverOpts) > 0:
		return "driver_opts"
	case cfg.GatewayPriority != 0:
		return "gw_priority"
	case cfg.InterfaceName != "":
		return "interface_name"
	case cfg.Ipv4Address != "":
		return "ipv4_address"
	case cfg.Ipv6Address != "":
		return "ipv6_address"
	case len(cfg.LinkLocalIPs) > 0:
		return "link_local_ips"
	case cfg.MacAddress != "":
		return "mac_address"
	case cfg.Priority != 0:
		return "priority"
	case cfg.UseServiceNameAlias != nil:
		return "use_service_name_alias"
	}
	return ""
}

func unsupportedDockerNetworkDefinition(cfg types.NetworkConfig) string {
	switch {
	case len(cfg.DriverOpts) > 0:
		return "driver_opts"
	case cfg.Ipam.Driver != "" || len(cfg.Ipam.Config) > 0 || len(cfg.Ipam.Options) > 0:
		return "ipam"
	case cfg.Internal:
		return "internal"
	case cfg.Attachable:
		return "attachable"
	case len(cfg.Labels) > 0:
		return "labels"
	case cfg.EnableIPv4 != nil:
		return "enable_ipv4"
	case cfg.EnableIPv6 != nil:
		return "enable_ipv6"
	}
	return ""
}

func applyDockerExpose(svc types.ServiceConfig, containerConfig *container.Config) {
	if len(svc.Expose) == 0 {
		return
	}
	if containerConfig.ExposedPorts == nil {
		containerConfig.ExposedPorts = make(nat.PortSet)
	}
	for _, raw := range svc.Expose {
		proto := "tcp"
		port := raw
		if before, after, ok := strings.CutLast(raw, "/"); ok {
			port = before
			proto = after
		}
		containerConfig.ExposedPorts[nat.Port(port+"/"+proto)] = struct{}{}
	}
}

func applyDockerPorts(svc types.ServiceConfig, containerConfig *container.Config, hostConfig *container.HostConfig) {
	if len(svc.Ports) == 0 {
		return
	}
	if containerConfig.ExposedPorts == nil {
		containerConfig.ExposedPorts = make(nat.PortSet)
	}
	portBindings := make(nat.PortMap)
	for _, p := range svc.Ports {
		if p.Target == 0 {
			continue
		}
		proto := cmp.Or(strings.ToLower(p.Protocol), "tcp")
		host := p.Published
		hostIP := "0.0.0.0"
		if p.HostIP != "" && p.HostIP != "0.0.0.0" {
			hostIP = p.HostIP
		}
		if before, after, ok := strings.CutLast(host, ":"); ok {
			hostIP = before
			host = after
		}
		port := nat.Port(strconv.Itoa(int(p.Target)) + "/" + proto)
		portBindings[port] = append(portBindings[port], nat.PortBinding{HostIP: hostIP, HostPort: host})
		containerConfig.ExposedPorts[port] = struct{}{}
	}
	if len(portBindings) > 0 {
		hostConfig.PortBindings = portBindings
	}
}

// dockerMounts 将 Compose 挂载统一转换为 Docker SDK 挂载配置。
func dockerMounts(volumes []types.ServiceVolumeConfig) []mount.Mount {
	result := make([]mount.Mount, 0, len(volumes))
	for _, volume := range volumes {
		if volume.Target == "" {
			continue
		}
		mountType := volume.Type
		if mountType == "" {
			if strings.HasPrefix(volume.Source, "/") || strings.HasPrefix(volume.Source, ".") {
				mountType = types.VolumeTypeBind
			} else {
				mountType = types.VolumeTypeVolume
			}
		}
		if volume.Source == "" && mountType != types.VolumeTypeVolume {
			continue
		}
		result = append(result, mount.Mount{
			Type:     mount.Type(mountType),
			Source:   volume.Source,
			Target:   volume.Target,
			ReadOnly: volume.ReadOnly,
		})
	}
	return result
}

func applyDockerResources(svc types.ServiceConfig, hostConfig *container.HostConfig) {
	if svc.Deploy != nil && svc.Deploy.Resources.Limits != nil {
		lim := svc.Deploy.Resources.Limits
		if lim.MemoryBytes > 0 {
			hostConfig.Memory = int64(lim.MemoryBytes)
		}
		if lim.NanoCPUs > 0 {
			hostConfig.NanoCPUs = int64(float64(lim.NanoCPUs) * 1e9)
		}
	}
	if hostConfig.Memory == 0 && svc.MemLimit > 0 {
		hostConfig.Memory = int64(svc.MemLimit)
	}
	if hostConfig.NanoCPUs == 0 && svc.CPUS > 0 {
		hostConfig.NanoCPUs = int64(float64(svc.CPUS) * 1e9)
	}
}

// ==================== Docker value converters ====================

func boolPtr(v bool) *bool {
	if !v {
		return nil
	}
	return &v
}

func int64Ptr(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

func tmpfsMap(tmpfs types.StringList) map[string]string {
	if len(tmpfs) == 0 {
		return nil
	}
	result := make(map[string]string, len(tmpfs))
	for _, raw := range tmpfs {
		target, options, _ := strings.Cut(raw, ":")
		if target == "" {
			continue
		}
		result[target] = options
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func dockerUlimits(ulimits map[string]*types.UlimitsConfig) []*container.Ulimit {
	if len(ulimits) == 0 {
		return nil
	}
	result := make([]*container.Ulimit, 0, len(ulimits))
	for name, cfg := range ulimits {
		if cfg == nil || name == "" {
			continue
		}
		soft := int64(cfg.Soft)
		hard := int64(cfg.Hard)
		if cfg.Single != 0 {
			soft = int64(cfg.Single)
			hard = int64(cfg.Single)
		}
		result = append(result, &units.Ulimit{Name: name, Soft: soft, Hard: hard})
	}
	slices.SortFunc(result, func(a, b *container.Ulimit) int {
		return strings.Compare(a.Name, b.Name)
	})
	return result
}

// ==================== Docker device/GPU mapping ====================

func dockerDeviceMappings(devices []types.DeviceMapping) []container.DeviceMapping {
	if len(devices) == 0 {
		return nil
	}
	result := make([]container.DeviceMapping, 0, len(devices))
	for _, dev := range devices {
		result = append(result, container.DeviceMapping{
			PathOnHost:        dev.Source,
			PathInContainer:   cmp.Or(dev.Target, dev.Source),
			CgroupPermissions: cmp.Or(dev.Permissions, "rwm"),
		})
	}
	return result
}

func applyDockerDeviceRequests(svc types.ServiceConfig, hostConfig *container.HostConfig) {
	for _, dev := range svc.Gpus {
		hostConfig.DeviceRequests = append(hostConfig.DeviceRequests, dockerDeviceRequest(dev))
	}
	if svc.Deploy == nil || svc.Deploy.Resources.Reservations == nil {
		return
	}
	for _, dev := range svc.Deploy.Resources.Reservations.Devices {
		hostConfig.DeviceRequests = append(hostConfig.DeviceRequests, dockerDeviceRequest(dev))
	}
}

func dockerDeviceRequest(dev types.DeviceRequest) container.DeviceRequest {
	caps := dev.Capabilities
	if len(caps) == 0 {
		caps = []string{"gpu"}
	}
	return container.DeviceRequest{
		Driver:       dev.Driver,
		Count:        int(dev.Count),
		DeviceIDs:    dev.IDs,
		Capabilities: [][]string{caps},
		Options:      stringMap(dev.Options),
	}
}

func stringMap(values types.Mapping) map[string]string {
	if len(values) == 0 {
		return nil
	}
	return map[string]string(values)
}
