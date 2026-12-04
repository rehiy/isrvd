package tunnel

// ConnectPath 是受管机建立隧道的中控入口。
const ConnectPath = "/api/node/connect"

// AgentInfoPath 仅供隧道内能力协商，不经 /api/ 转发或暴露给页面。
const AgentInfoPath = "/agent/info"

// FeaturePortMap 写入 AgentInfo.Features，表示受管机可处理转发流。
const FeaturePortMap = "portmap"

// AgentInfo 是受管机在协商时上报的版本、平台和能力。
type AgentInfo struct {
	Mode     string `json:"mode"`     // 运行模式，agent 恒为 agent
	Version  string `json:"version"`  // 程序版本
	Hostname string `json:"hostname"` // 主机名
	OS       string `json:"os"`       // 操作系统
	Arch     string `json:"arch"`     // CPU 架构

	Features []string `json:"features,omitempty"` // 可选能力，如 portmap（端口转发）
}

// AgentInfoResponse 是隧道内能力协商的响应。
type AgentInfoResponse struct {
	Success bool      `json:"success"`
	Payload AgentInfo `json:"payload"`
}
