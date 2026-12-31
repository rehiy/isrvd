package monitor

import (
	"encoding/json"

	"isrvd/pkgs/docker"
	svcDocker "isrvd/server/service/docker"
	"isrvd/server/service/local"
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

// HostSample 是已解码的主机采样。
type HostSample struct {
	Ts   int64
	Data *local.HostStat
}

// ContainerSample 是指标、容器概览与 Swarm 聚合共享的容器采样。
type ContainerSample = svcDocker.ContainerSample

// decodeRecord 解析监控记录，时间或数据缺失视为无效。
func decodeRecord(line []byte) (Record, bool) {
	var record Record
	err := json.Unmarshal(line, &record)
	return record, err == nil && record.Ts > 0 && len(record.Data) > 0 && string(record.Data) != "null"
}

// decodeHostSample 将监控记录解析为主机样本。
func decodeHostSample(record Record) (*HostSample, error) {
	var stat local.HostStat
	if err := json.Unmarshal(record.Data, &stat); err != nil {
		return nil, err
	}
	return &HostSample{Ts: record.Ts, Data: &stat}, nil
}

// decodeContainerSample 解析容器样本，时间或数据缺失视为无效。
func decodeContainerSample(line []byte) (ContainerSample, bool) {
	var sample ContainerSample
	err := json.Unmarshal(line, &sample)
	return sample, err == nil && sample.Ts > 0 && sample.Data != nil
}
