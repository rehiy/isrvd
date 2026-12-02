package monitor

import (
	"encoding/json"

	"isrvd/pkgs/docker"
)

const (
	// HostPrefix 主机监控文件前缀
	HostPrefix = "host"
	// ContainerPrefix 容器监控文件前缀
	ContainerPrefix = "ctr"
)

// Record 主机或容器的持久化历史记录（一行 NDJSON）
// Data 为原始 JSON，存储时不感知具体数据结构
type Record struct {
	Ts          int64                     `json:"ts"`                     // 采集时间戳（Unix 秒）
	Data        json.RawMessage           `json:"data"`                   // 原始监控数据（主机或容器）
	ContainerID string                    `json:"container_id,omitempty"` // 仅容器监控有值
	Swarm       *docker.SwarmTaskIdentity `json:"swarm,omitempty"`        // Swarm 容器采样时的任务身份
}
