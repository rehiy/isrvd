package monitoring

import (
	"encoding/json"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
)

// ContainerRecord 保留原文，供历史查询先筛选记录再解析统计。
type ContainerRecord struct {
	Ts          int64                     `json:"ts"`
	Data        json.RawMessage           `json:"data"`
	ContainerID string                    `json:"container_id,omitempty"`
	Swarm       *docker.SwarmTaskIdentity `json:"swarm,omitempty"`
}

// ContainerSample 是容器采样记录的可读形式，按原 JSONL 字段解码。
type ContainerSample struct {
	Ts          int64                     `json:"ts"`
	Data        *container.StatsResponse  `json:"data"`
	ContainerID string                    `json:"container_id"`
	Swarm       *docker.SwarmTaskIdentity `json:"swarm,omitempty"`
}
