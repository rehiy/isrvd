package swarm

import (
	"context"
	"fmt"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
)

// LocalTaskSource 是本引擎的原始任务容器列表，兼容 Manager 和 Worker。
type LocalTaskSource struct {
	NodeID     string
	Containers []container.Summary
}

// LocalTaskSourceRead 只读取引擎身份和任务容器，不采集用量或访问历史。
func LocalTaskSourceRead(ctx context.Context, engine *docker.DockerService, all bool) (*LocalTaskSource, error) {
	if engine == nil {
		return nil, fmt.Errorf("Docker 不可用")
	}
	info, err := engine.Info(ctx)
	if err != nil {
		return nil, err
	}
	result := &LocalTaskSource{NodeID: info.Swarm.NodeID, Containers: []container.Summary{}}
	if result.NodeID == "" {
		return result, nil
	}
	result.Containers, err = engine.ContainerList(ctx, all, `{"label":["com.docker.swarm.service.id"]}`)
	if err != nil {
		return nil, err
	}
	return result, nil
}
