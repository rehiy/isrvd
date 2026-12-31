package compose

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/network"
	"github.com/moby/docker-image-spec/specs-go/v1"
)

// DockerImageConfigResolver 按镜像引用读取镜像 Dockerfile 默认配置。
type DockerImageConfigResolver func(context.Context, string) (*v1.DockerOCIImageConfig, error)

// DockerImageConfig 根据容器 inspect 信息解析镜像默认配置。
// 优先使用容器创建时的镜像引用，失败后回退到 inspect 中的镜像 ID。
func DockerImageConfig(ctx context.Context, info container.InspectResponse, resolve DockerImageConfigResolver) *v1.DockerOCIImageConfig {
	if resolve == nil {
		return nil
	}
	if info.Config != nil && info.Config.Image != "" {
		if cfg, err := resolve(ctx, info.Config.Image); err == nil {
			return cfg
		}
	}
	if info.Image != "" {
		if cfg, err := resolve(ctx, info.Image); err == nil {
			return cfg
		}
	}
	return nil
}

// DockerImageConfigMap 为一组容器 inspect 结果构建镜像默认配置缓存。
func DockerImageConfigMap(ctx context.Context, infos []container.InspectResponse, resolve DockerImageConfigResolver) map[string]*v1.DockerOCIImageConfig {
	configs := make(map[string]*v1.DockerOCIImageConfig, len(infos))
	for _, info := range infos {
		if info.Config == nil || info.Config.Image == "" {
			continue
		}
		if _, ok := configs[info.Config.Image]; ok {
			continue
		}
		if cfg := DockerImageConfig(ctx, info, resolve); cfg != nil {
			configs[info.Config.Image] = cfg
			if info.Image != "" {
				configs[info.Image] = cfg
			}
		}
	}
	return configs
}

// DockerOverlayFilter 仅用于反推 Compose，原地处理本次读取的容器端点。
// 普通容器接入 Swarm Overlay 时，Docker 也会把分配结果填入 IPAMConfig，
// 但 inspect 不返回内部的 IPAMOperational 标记。只省略与当前地址一致的值，
// 保留容器停止后仍存在的配置，以及无法确认网络类型的地址。
func DockerOverlayFilter(ctx context.Context, inspect func(context.Context, string) (network.Inspect, error), infos ...container.InspectResponse) {
	overlays := make(map[string]bool)
	isSwarmOverlay := func(id string) bool {
		if overlay, ok := overlays[id]; ok {
			return overlay
		}
		n, err := inspect(ctx, id)
		overlays[id] = err == nil && n.Scope == "swarm" && n.Driver == "overlay"
		return overlays[id]
	}
	for _, info := range infos {
		if info.NetworkSettings == nil || dockerSwarmManaged(info) {
			continue
		}
		for _, ep := range info.NetworkSettings.Networks {
			if ep == nil || ep.IPAMConfig == nil || ep.NetworkID == "" {
				continue
			}
			ipam := *ep.IPAMConfig
			v4 := ep.IPAddress != "" && ep.IPAddress == ipam.IPv4Address
			v6 := ep.GlobalIPv6Address != "" && ep.GlobalIPv6Address == ipam.IPv6Address
			if (!v4 && !v6) || !isSwarmOverlay(ep.NetworkID) {
				continue
			}
			if v4 {
				ipam.IPv4Address = ""
			}
			if v6 {
				ipam.IPv6Address = ""
			}
			ep.IPAMConfig = &ipam
		}
	}
}

// DockerInspectYAML 将单个 Docker 容器 inspect 结果反推为 compose YAML。
// envContent 是项目 .env 的原始内容，用于还原静态 env_file 引用。
func DockerInspectYAML(ctx context.Context, info container.InspectResponse, resolve DockerImageConfigResolver, containerDir string, envContent string) (string, error) {
	imageConfig := DockerImageConfig(ctx, info, resolve)
	project, err := ProjectFromDockerInspect(info, imageConfig, containerDir)
	if err != nil {
		return "", err
	}
	ProjectEnvRestore(project, envContent)
	data, err := ProjectToYAML(project)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// DockerInspectsYAML 将同一 Compose 项目的多个 Docker 容器 inspect 结果反推为 compose YAML。
func DockerInspectsYAML(ctx context.Context, infos []container.InspectResponse, resolve DockerImageConfigResolver, projectName, containerDir string, envContent string) (string, error) {
	configs := DockerImageConfigMap(ctx, infos, resolve)
	project, err := ProjectFromDockerInspects(infos, configs, projectName, containerDir)
	if err != nil {
		return "", err
	}
	ProjectEnvRestore(project, envContent)
	data, err := ProjectToYAML(project)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ProjectFromDockerInspect 将 docker inspect 结果反推为单服务 compose Project。
// containerDir 非空时，位于该目录内的 bind source 会输出为相对路径。
func ProjectFromDockerInspect(info container.InspectResponse, imageConfig *v1.DockerOCIImageConfig, containerDir string) (*types.Project, error) {
	containerName := dockerInspectName(info)
	svc, projectNetworks, projectVolumes, err := serviceFromDockerInspect(info, imageConfig, containerDir, containerName, containerName)
	if err != nil {
		return nil, err
	}
	return &types.Project{
		Name:     containerName,
		Services: types.Services{containerName: svc},
		Networks: projectNetworks,
		Volumes:  projectVolumes,
	}, nil
}

// ProjectFromDockerInspects 将同一 compose project 的多个容器反推为多服务 compose Project。
// containerDir 非空时，位于该目录内的 bind source 会输出为相对路径。
func ProjectFromDockerInspects(infos []container.InspectResponse, imageConfigs map[string]*v1.DockerOCIImageConfig, projectName, containerDir string) (*types.Project, error) {
	if projectName == "" {
		return nil, fmt.Errorf("compose project 名称为空")
	}
	if len(infos) == 0 {
		return nil, fmt.Errorf("compose project %s 未找到容器", projectName)
	}

	services := make(types.Services, len(infos))
	projectNetworks := types.Networks{}
	projectVolumes := types.Volumes{}
	for _, info := range infos {
		if strings.EqualFold(dockerLabel(info, ComposeOneoffLabel), "true") {
			continue
		}
		containerName := dockerInspectName(info)
		serviceName := dockerLabel(info, ComposeServiceLabel)
		if serviceName == "" {
			serviceName = containerName
		}
		if _, ok := services[serviceName]; ok {
			return nil, fmt.Errorf("compose 服务 %s 存在多个容器，暂不支持接管 scaled 服务", serviceName)
		}

		var imageConfig *v1.DockerOCIImageConfig
		if info.Config != nil && imageConfigs != nil {
			imageConfig = imageConfigs[info.Config.Image]
		}
		svc, networks, volumes, err := serviceFromDockerInspect(info, imageConfig, containerDir, serviceName, containerName)
		if err != nil {
			return nil, err
		}
		services[serviceName] = svc
		maps.Copy(projectNetworks, networks)
		maps.Copy(projectVolumes, volumes)
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("compose project %s 未找到可接管服务容器", projectName)
	}

	return &types.Project{
		Name:     projectName,
		Services: services,
		Networks: projectNetworks,
		Volumes:  projectVolumes,
	}, nil
}

// ─── 辅助函数 ───

// serviceFromDockerInspect 由容器信息反推 compose 服务，与镜像默认值相同的配置不输出。
func serviceFromDockerInspect(info container.InspectResponse, imageConfig *v1.DockerOCIImageConfig, containerDir, serviceName, containerName string) (types.ServiceConfig, types.Networks, types.Volumes, error) {
	if info.ContainerJSONBase == nil || info.Config == nil || info.HostConfig == nil {
		return types.ServiceConfig{}, nil, nil, fmt.Errorf("容器 inspect 数据不完整")
	}

	var entrypoint types.ShellCommand
	if len(info.Config.Entrypoint) > 0 && (imageConfig == nil || !slices.Equal(info.Config.Entrypoint, imageConfig.Entrypoint)) {
		entrypoint = types.ShellCommand(info.Config.Entrypoint)
	}

	hostname := info.Config.Hostname
	if hostname == containerName || isGeneratedID(hostname) {
		hostname = ""
	}

	svc := types.ServiceConfig{
		Name:          serviceName,
		ContainerName: containerName,
		Restart:       restartPolicy(string(info.HostConfig.RestartPolicy.Name)),

		// 内嵌 types.ContainerSpec
		Image:             info.Config.Image,
		Command:           types.ShellCommand(diffCmd(info.Config.Cmd, imageConfig)),
		Entrypoint:        entrypoint,
		Environment:       sliceToEnv(diffEnv(info.Config.Env, imageConfig)),
		DomainName:        info.Config.Domainname,
		WorkingDir:        diffString(info.Config.WorkingDir, imageConfig, func(c *v1.DockerOCIImageConfig) string { return c.WorkingDir }),
		User:              diffString(info.Config.User, imageConfig, func(c *v1.DockerOCIImageConfig) string { return c.User }),
		Hostname:          hostname,
		Privileged:        info.HostConfig.Privileged,
		CgroupParent:      info.HostConfig.CgroupParent,
		Cgroup:            diffDefaultString(string(info.HostConfig.CgroupnsMode), "private"),
		CapAdd:            []string(info.HostConfig.CapAdd),
		CapDrop:           []string(info.HostConfig.CapDrop),
		ExtraHosts:        extraHostsToMap(info.HostConfig.ExtraHosts),
		GroupAdd:          info.HostConfig.GroupAdd,
		Init:              info.HostConfig.Init,
		Ipc:               diffDefaultString(string(info.HostConfig.IpcMode), "private"),
		Isolation:         string(info.HostConfig.Isolation),
		OomKillDisable:    info.HostConfig.OomKillDisable != nil && *info.HostConfig.OomKillDisable,
		Pid:               string(info.HostConfig.PidMode),
		PidsLimit:         int64Value(info.HostConfig.PidsLimit),
		Runtime:           diffDefaultString(info.HostConfig.Runtime, "runc"),
		SecurityOpt:       info.HostConfig.SecurityOpt,
		ShmSize:           diffDefaultShmSize(info.HostConfig.ShmSize),
		Tmpfs:             tmpfsToList(info.HostConfig.Tmpfs),
		Ulimits:           inspectUlimits(info.HostConfig.Ulimits),
		Uts:               string(info.HostConfig.UTSMode),
		ReadOnly:          info.HostConfig.ReadonlyRootfs,
		StopSignal:        diffString(info.Config.StopSignal, imageConfig, func(c *v1.DockerOCIImageConfig) string { return c.StopSignal }),
		Sysctls:           types.Mapping(info.HostConfig.Sysctls),
		DeviceCgroupRules: info.HostConfig.DeviceCgroupRules,
		Devices:           inspectDeviceMappings(info.HostConfig.Devices),
		Labels:            diffLabels(info.Config.Labels, imageConfig),

		// 内嵌 types.WorkloadSpec
		Tty:       info.Config.Tty,
		StdinOpen: info.Config.OpenStdin,
	}

	applyInspectDNS(&svc, info)
	projectNetworks := applyInspectNetworks(&svc, info, containerName)
	applyInspectPorts(&svc, info, imageConfig)
	projectVolumes := applyInspectVolumes(&svc, info, containerDir)
	applyInspectResources(&svc, info)
	applyInspectDevices(&svc, info)

	return svc, projectNetworks, projectVolumes, nil
}

// dockerInspectName 返回容器名称，缺失时使用 ID。
func dockerInspectName(info container.InspectResponse) string {
	if info.ContainerJSONBase == nil {
		return ""
	}
	return cmp.Or(strings.TrimPrefix(info.Name, "/"), info.ID)
}

// dockerLabel 读取容器标签，inspect 数据缺失时返回空串。
func dockerLabel(info container.InspectResponse, key string) string {
	if info.Config == nil {
		return ""
	}
	return info.Config.Labels[key]
}

// applyInspectDNS 还原 DNS 配置。
func applyInspectDNS(svc *types.ServiceConfig, info container.InspectResponse) {
	if len(info.HostConfig.DNS) > 0 {
		svc.DNS = info.HostConfig.DNS
	}
	if len(info.HostConfig.DNSSearch) > 0 {
		svc.DNSSearch = info.HostConfig.DNSSearch
	}
}

// swarmLabelPrefix 是 Swarm 托管对象的标签前缀。
const swarmLabelPrefix = "com.docker.swarm."

// swarmTaskLabel 是 Swarm 任务 ID 标签，任务 ID 会被写进网络别名。
const swarmTaskLabel = swarmLabelPrefix + "task.id"

// dockerSwarmManaged 判断容器是否由 Swarm 调度创建；
// 任务容器可能只带 task.id / node.id 而缺少 service.id，按前缀统一识别。
func dockerSwarmManaged(info container.InspectResponse) bool {
	if info.Config == nil {
		return false
	}
	for key := range info.Config.Labels {
		if strings.HasPrefix(key, swarmLabelPrefix) {
			return true
		}
	}
	return false
}

// applyInspectNetworks 还原网络配置，返回需要在项目级声明的网络。
func applyInspectNetworks(svc *types.ServiceConfig, info container.InspectResponse, name string) types.Networks {
	networkMode := string(info.HostConfig.NetworkMode)
	var endpoints map[string]*network.EndpointSettings
	if info.NetworkSettings != nil {
		endpoints = info.NetworkSettings.Networks
	}
	// 保留多网络拓扑，避免以内置 network_mode 隐去额外连接后重部署。
	if len(endpoints) == 0 || (len(endpoints) == 1 && isBuiltinNetworkMode(networkMode)) {
		svc.NetworkMode = networkMode
		return nil
	}

	// 普通容器保留过滤运行态地址后的 IPAM 配置，Swarm 任务的地址均由调度器分配。
	// 别名里容器名、Docker 生成的 ID 和 Swarm 任务 ID 都来自运行时。
	swarmManaged := dockerSwarmManaged(info)
	taskID := dockerLabel(info, swarmTaskLabel)

	svc.Networks = make(map[string]*types.ServiceNetworkConfig, len(endpoints))
	projectNetworks := make(types.Networks, len(endpoints))
	for netName, ep := range endpoints {
		netCfg := &types.ServiceNetworkConfig{}
		if ep != nil {
			if ep.IPAMConfig != nil && !swarmManaged {
				netCfg.Ipv4Address = ep.IPAMConfig.IPv4Address
				netCfg.Ipv6Address = ep.IPAMConfig.IPv6Address
				netCfg.LinkLocalIPs = ep.IPAMConfig.LinkLocalIPs
			}
			for _, alias := range ep.Aliases {
				if alias == name || alias == taskID || isGeneratedID(alias) {
					continue
				}
				netCfg.Aliases = append(netCfg.Aliases, alias)
			}
		}
		svc.Networks[netName] = netCfg
		projectNetworks[netName] = types.NetworkConfig{External: true}
	}
	return projectNetworks
}

// applyInspectPorts 还原端口发布与暴露端口，忽略镜像自带的暴露端口。
func applyInspectPorts(svc *types.ServiceConfig, info container.InspectResponse, imageConfig *v1.DockerOCIImageConfig) {
	seen := map[string]struct{}{}
	for containerPort, bindings := range info.HostConfig.PortBindings {
		target := parsePort(containerPort.Port())
		proto := cmp.Or(containerPort.Proto(), "tcp")
		if len(bindings) == 0 {
			continue
		}
		for _, b := range bindings {
			seen[string(containerPort)] = struct{}{}
			svc.Ports = append(svc.Ports, types.ServicePortConfig{
				Target:    target,
				Published: b.HostPort,
				HostIP:    b.HostIP,
				// tcp 是 compose 默认协议，省略后重建时依然按 tcp 处理。
				Protocol: diffDefaultString(proto, "tcp"),
			})
		}
	}
	for containerPort := range info.Config.ExposedPorts {
		if _, ok := seen[string(containerPort)]; ok {
			continue
		}
		if imageHasExposedPort(imageConfig, string(containerPort)) {
			continue
		}
		// 同一端口号可能同时存在 tcp/udp，需保留协议后缀区分。
		value := strconv.Itoa(containerPort.Int())
		if proto := containerPort.Proto(); proto != "" && proto != "tcp" {
			value += "/" + proto
		}
		svc.Expose = append(svc.Expose, value)
	}
	// 端口来自 map 遍历，排序后才能保证反推结果稳定，避免配置对比出现假差异。
	slices.Sort(svc.Expose)
	slices.SortFunc(svc.Ports, func(a, b types.ServicePortConfig) int {
		return cmp.Or(
			cmp.Compare(a.Target, b.Target),
			cmp.Compare(a.Protocol, b.Protocol),
			cmp.Compare(a.Published, b.Published),
			cmp.Compare(a.HostIP, b.HostIP),
		)
	})
}

// imageHasExposedPort 判断端口是否由镜像声明。
func imageHasExposedPort(imageConfig *v1.DockerOCIImageConfig, port string) bool {
	if imageConfig == nil || len(imageConfig.ExposedPorts) == 0 {
		return false
	}
	_, ok := imageConfig.ExposedPorts[port]
	return ok
}

// applyInspectVolumes 反推服务的挂载，并返回需要声明的具名卷（匿名卷不留名字）。
func applyInspectVolumes(svc *types.ServiceConfig, info container.InspectResponse, containerDir string) types.Volumes {
	projectVolumes := types.Volumes{}
	for _, m := range info.Mounts {
		if m.Destination == "" {
			continue
		}
		source := inspectMountSource(m, containerDir)
		if source != "" && m.Type == mount.TypeVolume {
			projectVolumes[source] = types.VolumeConfig{External: true}
		}
		// docker mount.Type 值（"bind"/"volume"/"tmpfs"）与 compose VolumeType 字符串一致
		svc.Volumes = append(svc.Volumes, types.ServiceVolumeConfig{
			Type:     string(m.Type),
			Source:   source,
			Target:   m.Destination,
			ReadOnly: !m.RW,
		})
	}
	if len(svc.Volumes) > 0 {
		return projectVolumes
	}
	for _, bind := range info.HostConfig.Binds {
		parts := strings.SplitN(bind, ":", 3)
		if len(parts) < 2 {
			continue
		}
		vol := types.ServiceVolumeConfig{
			Type:   types.VolumeTypeBind,
			Source: relativeBindSource(parts[0], containerDir),
			Target: parts[1],
		}
		if len(parts) == 3 && strings.Contains(parts[2], "ro") {
			vol.ReadOnly = true
		}
		svc.Volumes = append(svc.Volumes, vol)
	}
	return projectVolumes
}

// inspectMountSource 还原挂载来源，匿名卷返回空以便重建时复用原卷。
func inspectMountSource(m container.MountPoint, containerDir string) string {
	switch m.Type {
	case mount.TypeBind:
		return relativeBindSource(m.Source, containerDir)
	case mount.TypeVolume:
		// 匿名卷名由 Docker 随机生成，写进 compose 会指向新卷并丢数据；留空由重建复用原卷。
		if isGeneratedID(m.Name) {
			return ""
		}
		return m.Name
	}
	return m.Source
}

// relativeBindSource 将项目目录内的来源转换为相对路径，其余保持不变。
func relativeBindSource(source, baseDir string) string {
	if source == "" || baseDir == "" || !filepath.IsAbs(source) {
		return source
	}

	rel, err := filepath.Rel(filepath.Clean(baseDir), filepath.Clean(source))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return source
	}
	// source == baseDir 本身时保留绝对路径，避免挂载整个容器目录
	if rel == "." {
		return source
	}
	return "." + string(filepath.Separator) + rel
}

// applyInspectResources 还原内存、CPU 与进程数限制。
func applyInspectResources(svc *types.ServiceConfig, info container.InspectResponse) {
	if info.HostConfig.Memory == 0 && info.HostConfig.NanoCPUs == 0 {
		return
	}
	ensureDeploy(svc)
	svc.Deploy.Resources.Limits = &types.Resource{
		MemoryBytes: types.UnitBytes(info.HostConfig.Memory),
		NanoCPUs:    types.NanoCPUs(float64(info.HostConfig.NanoCPUs) / 1e9),
		// compose-go 要求 pids_limit 与 deploy.resources.limits.pids 取值一致。
		Pids: int64Value(info.HostConfig.PidsLimit),
	}
}

// int64Value 返回指针的值，nil 为 0。
func int64Value(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// tmpfsToList 将 tmpfs 映射转换为 target:options 列表。
func tmpfsToList(tmpfs map[string]string) types.StringList {
	if len(tmpfs) == 0 {
		return nil
	}
	result := make(types.StringList, 0, len(tmpfs))
	for target, options := range tmpfs {
		if options == "" {
			result = append(result, target)
		} else {
			result = append(result, target+":"+options)
		}
	}
	return result
}

// inspectUlimits 还原 ulimit 配置，软硬限制相同时使用单值形式。
func inspectUlimits(ulimits []*container.Ulimit) map[string]*types.UlimitsConfig {
	if len(ulimits) == 0 {
		return nil
	}
	result := make(map[string]*types.UlimitsConfig, len(ulimits))
	for _, u := range ulimits {
		if u == nil || u.Name == "" {
			continue
		}
		if u.Soft == u.Hard {
			result[u.Name] = &types.UlimitsConfig{Single: int(u.Soft)}
		} else {
			result[u.Name] = &types.UlimitsConfig{Soft: int(u.Soft), Hard: int(u.Hard)}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// inspectDeviceMappings 还原设备映射。
func inspectDeviceMappings(devices []container.DeviceMapping) []types.DeviceMapping {
	if len(devices) == 0 {
		return nil
	}
	result := make([]types.DeviceMapping, 0, len(devices))
	for _, dev := range devices {
		result = append(result, types.DeviceMapping{
			Source:      dev.PathOnHost,
			Target:      dev.PathInContainer,
			Permissions: dev.CgroupPermissions,
		})
	}
	return result
}

// applyInspectDevices 将 GPU 等设备请求还原为资源预留。
func applyInspectDevices(svc *types.ServiceConfig, info container.InspectResponse) {
	if len(info.HostConfig.DeviceRequests) == 0 {
		return
	}
	ensureDeploy(svc)
	if svc.Deploy.Resources.Reservations == nil {
		svc.Deploy.Resources.Reservations = &types.Resource{}
	}
	for _, req := range info.HostConfig.DeviceRequests {
		var caps []string
		if len(req.Capabilities) > 0 {
			caps = req.Capabilities[0]
		}
		svc.Deploy.Resources.Reservations.Devices = append(svc.Deploy.Resources.Reservations.Devices, types.DeviceRequest{
			Driver:       req.Driver,
			Count:        types.DeviceCount(req.Count),
			IDs:          req.DeviceIDs,
			Capabilities: caps,
			Options:      types.Mapping(req.Options),
		})
	}
}

// ensureDeploy 确保服务存在 deploy 配置。
func ensureDeploy(svc *types.ServiceConfig) {
	if svc.Deploy == nil {
		svc.Deploy = &types.DeployConfig{}
	}
}

// extraHostsToMap 将 []string{"host:ip"} 转换为 compose HostsList（map[string][]string）
func extraHostsToMap(hosts []string) types.HostsList {
	if len(hosts) == 0 {
		return nil
	}
	result := types.HostsList{}
	for _, host := range hosts {
		name, addr, ok := strings.Cut(host, ":")
		if ok && name != "" && addr != "" {
			result[name] = append(result[name], addr)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// isGeneratedID 判断字符串是否为 Docker 生成的标识（容器 ID 12/64 位、匿名卷名 64 位十六进制）。
func isGeneratedID(s string) bool {
	if len(s) != 12 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// restartPolicy 将 Docker RestartPolicy.Name 映射到 compose restart 值。
// Docker 未指定时也返回 "no"，与 compose 默认行为一致，因此不再写入 compose；
// 其他值（always/on-failure/unless-stopped）直接透传。
func restartPolicy(name string) string {
	if name == "no" {
		return ""
	}
	return name
}

// parsePort 解析 "8080" 或 "8080/tcp" 为端口号
func parsePort(s string) uint32 {
	s, _, _ = strings.Cut(s, "/")
	n, _ := strconv.Atoi(s)
	if n < 0 {
		return 0
	}
	return uint32(n)
}
