package compose

import (
	"time"

	"github.com/compose-spec/compose-go/v2/types"
)

// DropDefaultDeployValues 剥掉 Swarm 隐式注入的 deploy 默认值，只保留用户声明过的部分。
//
// docker service inspect 对未声明的参数同样返回默认值：没写副本数也是 mode=replicated /
// replicas=1，没指定路由模式也是 vip，Resources 永远是非 nil 的空结构，重启策略永远是非
// nil 的默认值。这些值和省略后的行为完全一致，且与用户显式写下的同值无法区分，因此省略
// 才是无损选择——原样写回只会让"从运行态获取"的 compose.yml 充满噪声。
//
// 返回剥离后是否已无任何内容，调用方据此整段删除 deploy。
func DropDefaultDeployValues(deploy *types.DeployConfig) bool {
	if deploy == nil {
		return true
	}
	if deploy.Mode == "replicated" {
		// replicated 是默认部署模式；副本数 1 同样是未声明时的默认值。
		deploy.Mode = ""
		if deploy.Replicas != nil && *deploy.Replicas == 1 {
			deploy.Replicas = nil
		}
	}
	if deploy.EndpointMode == "vip" {
		deploy.EndpointMode = ""
	}
	deploy.Resources.Limits = dropEmptyResource(deploy.Resources.Limits)
	deploy.Resources.Reservations = dropEmptyResource(deploy.Resources.Reservations)
	deploy.UpdateConfig = dropDefaultUpdateConfig(deploy.UpdateConfig)
	deploy.RollbackConfig = dropDefaultUpdateConfig(deploy.RollbackConfig)
	if policy := deploy.RestartPolicy; policy != nil {
		// Swarm 默认重启策略：condition=any、delay=0、max_attempts=0、window=0。
		if policy.Condition == "any" {
			policy.Condition = ""
		}
		if policy.Delay != nil && *policy.Delay == 0 {
			policy.Delay = nil
		}
		if policy.Window != nil && *policy.Window == 0 {
			policy.Window = nil
		}
		if policy.MaxAttempts != nil && *policy.MaxAttempts == 0 {
			policy.MaxAttempts = nil
		}
		if policy.Condition == "" && policy.Delay == nil && policy.MaxAttempts == nil && policy.Window == nil && len(policy.Extensions) == 0 {
			deploy.RestartPolicy = nil
		}
	}
	return deployConfigEmpty(deploy)
}

// DropDefaultPortValues 剥掉端口的 compose 默认值：protocol=tcp、mode=ingress。
// 两个值被省略后 applySwarmPorts / applyDockerPorts 依然会补成同样的值。
func DropDefaultPortValues(ports []types.ServicePortConfig) {
	for i := range ports {
		ports[i].Protocol = diffDefaultString(ports[i].Protocol, "tcp")
		ports[i].Mode = diffDefaultString(ports[i].Mode, "ingress")
	}
}

// ─── 辅助函数 ───

// Docker 为未声明的滚动更新参数填入的默认值，取自 docker service create --help。
const (
	swarmUpdateParallelism   = 1
	swarmUpdateFailureAction = "pause"
	swarmUpdateOrder         = "stop-first"
	swarmUpdateMonitor       = types.Duration(5 * time.Second)
)

// dropDefaultUpdateConfig 剥掉滚动更新配置里的默认值，全部为默认时返回 nil。
// update_config 与 rollback_config 的默认值相同。
func dropDefaultUpdateConfig(config *types.UpdateConfig) *types.UpdateConfig {
	if config == nil {
		return nil
	}
	if config.Parallelism != nil && *config.Parallelism == swarmUpdateParallelism {
		config.Parallelism = nil
	}
	config.FailureAction = diffDefaultString(config.FailureAction, swarmUpdateFailureAction)
	config.Order = diffDefaultString(config.Order, swarmUpdateOrder)
	if config.Monitor == swarmUpdateMonitor {
		config.Monitor = 0
	}
	if config.Delay == 0 && config.MaxFailureRatio == 0 && config.Parallelism == nil && config.Monitor == 0 &&
		config.FailureAction == "" && config.Order == "" && len(config.Extensions) == 0 {
		return nil
	}
	return config
}

// dropEmptyResource 把 Swarm 填出来的全零 Limits/Reservations 视为未声明。
func dropEmptyResource(resource *types.Resource) *types.Resource {
	if resource == nil {
		return nil
	}
	if resource.NanoCPUs != 0 || resource.MemoryBytes != 0 || resource.Pids != 0 || len(resource.Devices) > 0 || len(resource.GenericResources) > 0 || len(resource.Extensions) > 0 {
		return resource
	}
	return nil
}

// deployConfigEmpty 判断 deploy 段是否已无任何用户声明的内容。
func deployConfigEmpty(deploy *types.DeployConfig) bool {
	placement := deploy.Placement
	return deploy.Mode == "" && deploy.Replicas == nil && len(deploy.Labels) == 0 &&
		deploy.UpdateConfig == nil && deploy.RollbackConfig == nil && deploy.RestartPolicy == nil &&
		deploy.EndpointMode == "" && deploy.Resources.Limits == nil && deploy.Resources.Reservations == nil &&
		len(deploy.Resources.Extensions) == 0 && len(deploy.Extensions) == 0 &&
		placement.MaxReplicas == 0 && len(placement.Constraints) == 0 && len(placement.Preferences) == 0 && len(placement.Extensions) == 0
}
