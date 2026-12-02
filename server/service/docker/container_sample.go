package docker

import (
	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
)

// ContainerSample 是容器采样记录的可读形式，按原 JSONL 字段解码。
type ContainerSample struct {
	Ts          int64                     `json:"ts"`
	Data        *container.StatsResponse  `json:"data"`
	ContainerID string                    `json:"container_id"`
	Swarm       *docker.SwarmTaskIdentity `json:"swarm,omitempty"`
}
