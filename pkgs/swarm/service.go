package swarm

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/docker"
)

// ServiceList 获取服务列表，直接返回 Docker SDK 原始服务结构。
func (s *SwarmService) ServiceList(ctx context.Context) ([]swarm.Service, error) {
	services, err := s.client.ServiceList(ctx, swarm.ServiceListOptions{})
	if err != nil {
		logman.Error("ServiceList failed", "error", err)
		return nil, err
	}
	return services, nil
}

// ServiceListByLabel 按标签查找服务。
func (s *SwarmService) ServiceListByLabel(ctx context.Context, key, value string) ([]swarm.Service, error) {
	f := filters.NewArgs()
	f.Add("label", key+"="+value)
	return s.client.ServiceList(ctx, swarm.ServiceListOptions{Filters: f})
}

// ServiceAction 服务操作（scale/remove/force-update）
func (s *SwarmService) ServiceAction(ctx context.Context, id, action string, replicas *uint64) error {
	if action == "remove" {
		if err := s.client.ServiceRemove(ctx, id); err != nil {
			logman.Error("ServiceRemove failed", "id", id, "error", err)
			return err
		}
		return nil
	}

	if action == "scale" && replicas != nil {
		svc, _, err := s.client.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{InsertDefaults: true})
		if err != nil {
			logman.Error("ServiceInspect failed", "id", id, "error", err)
			return err
		}
		if svc.Spec.Mode.Replicated == nil {
			return fmt.Errorf("仅 replicated 模式服务支持 scale")
		}
		svc.Spec.Mode.Replicated.Replicas = replicas
		resp, err := s.client.ServiceUpdate(ctx, id, svc.Version, svc.Spec, s.serviceUpdateOptions(svc.Spec))
		if err != nil {
			logman.Error("ServiceScale failed", "id", id, "replicas", *replicas, "error", err)
			return err
		}
		for _, warning := range resp.Warnings {
			logman.Warn("ServiceScale warning", "id", id, "warning", warning)
		}
		return nil
	}

	if action == "force-update" {
		return s.ServiceForceUpdate(ctx, id)
	}

	return fmt.Errorf("不支持的操作: %s", action)
}

// ServiceRemoveAndWait 移除服务，并轮询等待其从集群状态中彻底消失后再返回。
// service rm 在 daemon 内部是异步清理的，若不等待确认就立即以同名重建，
// 存在竞态窗口会导致 create 返回 AlreadyExists。
func (s *SwarmService) ServiceRemoveAndWait(ctx context.Context, id string, timeout time.Duration) error {
	if err := s.client.ServiceRemove(ctx, id); err != nil && !errdefs.IsNotFound(err) {
		logman.Error("ServiceRemove failed", "id", id, "error", err)
		return err
	}

	deadline := time.Now().Add(timeout)
	for {
		_, _, err := s.client.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{})
		if errdefs.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待服务 %s 移除超时", id)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// ServiceCreate 创建服务，直接接收 Docker SDK 原始 ServiceSpec。
func (s *SwarmService) ServiceCreate(ctx context.Context, spec swarm.ServiceSpec) (string, error) {
	resp, err := s.client.ServiceCreate(ctx, spec, swarm.ServiceCreateOptions{
		EncodedRegistryAuth: s.serviceRegistryAuth(spec),
		QueryRegistry:       true,
	})
	if err != nil {
		logman.Error("ServiceCreate failed", "error", err)
		return "", err
	}
	for _, warning := range resp.Warnings {
		logman.Warn("ServiceCreate warning", "service", spec.Name, "warning", warning)
	}
	return resp.ID, nil
}

// ServiceUpdate 使用调用方读取的版本更新；registryAuthFrom 指定无显式认证时的凭据来源。
func (s *SwarmService) ServiceUpdate(ctx context.Context, current swarm.Service, spec swarm.ServiceSpec, forcePull bool, registryAuthFrom string) error {
	if registryAuthFrom == swarm.RegistryAuthFromPreviousSpec {
		_, err := s.client.ServiceUpdate(ctx, current.ID, current.Version, spec, swarm.ServiceUpdateOptions{RegistryAuthFrom: registryAuthFrom})
		return err
	}
	spec.TaskTemplate.ForceUpdate = current.Spec.TaskTemplate.ForceUpdate
	if spec.TaskTemplate.ContainerSpec != nil && current.Spec.TaskTemplate.ContainerSpec != nil {
		newContainer, oldContainer := spec.TaskTemplate.ContainerSpec, current.Spec.TaskTemplate.ContainerSpec
		if sameUnorderedStrings(newContainer.Env, oldContainer.Env) {
			newContainer.Env = slices.Clone(oldContainer.Env)
		}
		if sameUnorderedStrings(newContainer.Hosts, oldContainer.Hosts) {
			newContainer.Hosts = slices.Clone(oldContainer.Hosts)
		}
		if sameUnorderedUlimits(newContainer.Ulimits, oldContainer.Ulimits) {
			newContainer.Ulimits = slices.Clone(oldContainer.Ulimits)
		}
	}
	if !forcePull && spec.TaskTemplate.ContainerSpec != nil && current.Spec.TaskTemplate.ContainerSpec != nil {
		oldImage := current.Spec.TaskTemplate.ContainerSpec.Image
		if base, _, ok := strings.Cut(oldImage, "@"); ok && base == spec.TaskTemplate.ContainerSpec.Image {
			spec.TaskTemplate.ContainerSpec.Image = oldImage
		}
	}
	opts := s.serviceUpdateOptions(spec)
	if opts.EncodedRegistryAuth == "" {
		opts.RegistryAuthFrom = registryAuthFrom
	}
	resp, err := s.client.ServiceUpdate(ctx, current.ID, current.Version, spec, opts)
	if err != nil {
		return err
	}
	for _, warning := range resp.Warnings {
		logman.Warn("ServiceUpdate warning", "service", spec.Name, "warning", warning)
	}
	return nil
}

// ServiceForceUpdate 强制重新部署服务
func (s *SwarmService) ServiceForceUpdate(ctx context.Context, id string) error {
	svc, _, err := s.client.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{InsertDefaults: true})
	if err != nil {
		logman.Error("ServiceInspect failed", "id", id, "error", err)
		return err
	}

	svc.Spec.TaskTemplate.ForceUpdate++

	resp, err := s.client.ServiceUpdate(ctx, id, svc.Version, svc.Spec, s.serviceUpdateOptions(svc.Spec))
	if err != nil {
		logman.Error("ServiceForceUpdate failed", "error", err)
		return err
	}
	for _, warning := range resp.Warnings {
		logman.Warn("ServiceForceUpdate warning", "id", id, "warning", warning)
	}
	return nil
}

// ServiceLogs 获取服务日志
func (s *SwarmService) ServiceLogs(ctx context.Context, serviceID, tail string) ([]string, error) {
	reader, err := s.client.ServiceLogs(ctx, serviceID, docker.LogOptions(tail, false))
	if err != nil {
		logman.Error("ServiceLogs failed", "error", err)
		return nil, err
	}
	defer reader.Close()

	return docker.LogSnapshotRead(reader, false)
}

// ServiceLogsStream 实时转发服务日志到 writer。
// writer 可选实现 WriteEvent 以区分错误事件与普通日志。
func (s *SwarmService) ServiceLogsStream(ctx context.Context, w io.Writer, serviceID, tail string) {
	reader, err := s.client.ServiceLogs(ctx, serviceID, docker.LogOptions(tail, true))
	if err != nil {
		if ctx.Err() == nil {
			logman.Error("Start service logs stream failed", "id", serviceID, "error", err)
			docker.LogErrorWrite(w, "获取服务日志失败: "+err.Error())
		}
		return
	}
	if err := docker.LogStream(ctx, w, reader, false, serviceID); err != nil {
		logman.Warn("Service logs stream stopped with error", "id", serviceID, "error", err)
	}
}

// ServiceRunningTasksMap 一次性统计所有服务运行中的任务数。
func (s *SwarmService) ServiceRunningTasksMap(ctx context.Context) map[string]int {
	tasks, err := s.client.TaskList(ctx, swarm.TaskListOptions{})
	if err != nil {
		logman.Warn("TaskList failed in ServiceRunningTasksMap", "error", err)
		return map[string]int{}
	}
	runningMap := map[string]int{}
	for _, t := range tasks {
		if t.Status.State == swarm.TaskStateRunning {
			runningMap[t.ServiceID]++
		}
	}
	return runningMap
}

// ServiceRunningTasks 统计服务运行中的任务数，供需要附加运行态信息的调用方使用。
func (s *SwarmService) ServiceRunningTasks(ctx context.Context, serviceID string) int {
	f := filters.NewArgs()
	f.Add("service", serviceID)
	tasks, _ := s.client.TaskList(ctx, swarm.TaskListOptions{Filters: f})
	runningTasks := 0
	for _, t := range tasks {
		if t.Status.State == swarm.TaskStateRunning {
			runningTasks++
		}
	}
	return runningTasks
}

// ServiceInspect 获取服务详情，直接返回 Docker SDK 原始服务结构。
func (s *SwarmService) ServiceInspect(ctx context.Context, id string) (swarm.Service, error) {
	svc, _, err := s.client.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{InsertDefaults: true})
	if err != nil {
		logman.Error("InspectService failed", "id", id, "error", err)
		return swarm.Service{}, err
	}
	return svc, nil
}

// ServiceInspectRaw 获取未插入默认值的服务快照，用于比较并发更新前后的原始 spec。
func (s *SwarmService) ServiceInspectRaw(ctx context.Context, id string) (swarm.Service, error) {
	svc, _, err := s.client.ServiceInspectWithRaw(ctx, id, swarm.ServiceInspectOptions{})
	return svc, err
}

// serviceUpdateOptions 返回服务更新选项，附带镜像仓库认证。
func (s *SwarmService) serviceUpdateOptions(spec swarm.ServiceSpec) swarm.ServiceUpdateOptions {
	return swarm.ServiceUpdateOptions{
		EncodedRegistryAuth: s.serviceRegistryAuth(spec),
		RegistryAuthFrom:    swarm.RegistryAuthFromSpec,
		QueryRegistry:       true,
	}
}

// serviceRegistryAuth 返回服务镜像对应的仓库认证，未配置时为空。
func (s *SwarmService) serviceRegistryAuth(spec swarm.ServiceSpec) string {
	if s.registryAuth == nil {
		return ""
	}
	imageRef := serviceImageRef(spec)
	if imageRef == "" {
		return ""
	}
	return s.registryAuth(imageRef)
}

// ─── 辅助函数 ───

// sameUnorderedStrings 忽略顺序比较字符串列表。
func sameUnorderedStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aCopy, bCopy := slices.Clone(a), slices.Clone(b)
	slices.Sort(aCopy)
	slices.Sort(bCopy)
	return slices.Equal(aCopy, bCopy)
}

// sameUnorderedUlimits 忽略顺序比较 ulimit 列表。
func sameUnorderedUlimits(a, b []*container.Ulimit) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[container.Ulimit]int, len(a))
	nilCount := 0
	for _, limit := range a {
		if limit == nil {
			nilCount++
		} else {
			counts[*limit]++
		}
	}
	for _, limit := range b {
		if limit == nil {
			nilCount--
		} else {
			if counts[*limit] == 0 {
				return false
			}
			counts[*limit]--
		}
	}
	return nilCount == 0
}

// serviceImageRef 返回服务使用的镜像或插件引用。
func serviceImageRef(spec swarm.ServiceSpec) string {
	if spec.TaskTemplate.ContainerSpec != nil {
		return spec.TaskTemplate.ContainerSpec.Image
	}
	if spec.TaskTemplate.PluginSpec != nil {
		return spec.TaskTemplate.PluginSpec.Remote
	}
	return ""
}
