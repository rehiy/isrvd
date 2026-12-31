package swarm

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/docker/docker/api/types/swarm"
)

// NodeInfo Swarm 节点信息（列表项），保持前端稳定响应结构。
type NodeInfo struct {
	ID            string `json:"id"`            // 节点 ID
	Hostname      string `json:"hostname"`      // 主机名
	Role          string `json:"role"`          // 角色（manager/worker）
	Availability  string `json:"availability"`  // 可用状态（active/pause/drain）
	State         string `json:"state"`         // 节点状态（ready/down）
	Addr          string `json:"addr"`          // 节点地址
	EngineVersion string `json:"engineVersion"` // Docker 引擎版本
	Leader        bool   `json:"leader"`        // 是否为 Leader 节点
}

// NodeList 获取节点列表
func (s *Service) NodeList(ctx context.Context) ([]NodeInfo, error) {
	list, err := s.svc.NodeList(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取节点列表失败: %w", err)
	}
	result := make([]NodeInfo, 0, len(list))
	for _, node := range list {
		result = append(result, nodeInfoFromRaw(node))
	}
	return result, nil
}

// NodeAction 节点操作
func (s *Service) NodeAction(ctx context.Context, id, action string) error {
	if id == "" {
		return fmt.Errorf("节点 ID 不能为空")
	}
	if action == "" {
		return fmt.Errorf("操作类型不能为空")
	}
	if err := s.svc.NodeAction(ctx, id, action); err != nil {
		return fmt.Errorf("节点操作 %s 失败: %w", action, err)
	}
	return nil
}

// NodeDetail 节点详情，保持前端稳定响应结构。
type NodeDetail struct {
	ID            string            `json:"id"`            // 节点 ID
	Version       uint64            `json:"version"`       // 节点版本，更新标签时用于并发校验
	Hostname      string            `json:"hostname"`      // 主机名
	Role          string            `json:"role"`          // 角色（manager/worker）
	Availability  string            `json:"availability"`  // 可用状态
	State         string            `json:"state"`         // 节点状态
	Addr          string            `json:"addr"`          // 节点地址
	EngineVersion string            `json:"engineVersion"` // Docker 引擎版本
	Leader        bool              `json:"leader"`        // 是否为 Leader
	OS            string            `json:"os"`            // 操作系统
	Architecture  string            `json:"architecture"`  // CPU 架构
	CPUs          int64             `json:"cpus"`          // CPU 核心数
	MemoryBytes   int64             `json:"memoryBytes"`   // 内存大小（字节）
	Labels        map[string]string `json:"labels"`        // 节点标签
	CreatedAt     string            `json:"createdAt"`     // 创建时间
	UpdatedAt     string            `json:"updatedAt"`     // 更新时间
}

// NodeInspect 获取节点详情
func (s *Service) NodeInspect(ctx context.Context, id string) (*NodeDetail, error) {
	node, err := s.nodeInspectRaw(ctx, id)
	if err != nil {
		return nil, err
	}
	return nodeDetailFromRaw(node), nil
}

// NodeLabelUpdate 标签整体替换请求，空对象表示清空全部标签。
type NodeLabelUpdate struct {
	Version *uint64           `json:"version" binding:"required"` // 读取节点详情时的版本
	Labels  map[string]string `json:"labels" binding:"required"`  // 完整标签集合，允许空值
}

// Validate 校验标签请求，不对已有键值做隐式规范化。
func (req NodeLabelUpdate) Validate() error {
	if req.Version == nil || req.Labels == nil {
		return fmt.Errorf("节点版本和标签不能为空")
	}
	for key, value := range req.Labels {
		if key == "" || key != strings.TrimSpace(key) {
			return fmt.Errorf("标签键不能为空或包含首尾空白")
		}
		if !utf8.ValidString(key) || !utf8.ValidString(value) {
			return fmt.Errorf("标签必须是有效的 UTF-8")
		}
	}
	return nil
}

// NodeLabelUpdate 更新节点标签。
func (s *Service) NodeLabelUpdate(ctx context.Context, id string, req NodeLabelUpdate) error {
	if id == "" {
		return fmt.Errorf("缺少节点 ID")
	}
	if err := req.Validate(); err != nil {
		return err
	}
	if err := s.svc.NodeLabelUpdate(ctx, id, *req.Version, req.Labels); err != nil {
		return fmt.Errorf("更新节点标签失败: %w", err)
	}
	return nil
}

// NodeServiceList 列出节点上实际运行的服务，runningTasks 仅统计当前节点。
func (s *Service) NodeServiceList(ctx context.Context, id string) ([]ServiceInfo, error) {
	node, err := s.nodeInspectRaw(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := s.svc.NodeTaskList(ctx, node.ID)
	if err != nil {
		return nil, fmt.Errorf("获取节点任务失败: %w", err)
	}
	running := make(map[string]int)
	for _, task := range tasks {
		if task.NodeID == node.ID && task.Status.State == swarm.TaskStateRunning && task.ServiceID != "" {
			running[task.ServiceID]++
		}
	}
	result := make([]ServiceInfo, 0, len(running))
	if len(running) == 0 {
		return result, nil
	}
	services, err := s.svc.ServiceList(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取服务列表失败: %w", err)
	}
	netNames := s.serviceNetworkNames(ctx)
	for _, service := range services {
		if count := running[service.ID]; count > 0 {
			result = append(result, serviceInfoFromRaw(service, count, netNames))
		}
	}
	slices.SortFunc(result, func(a, b ServiceInfo) int { return strings.Compare(a.Name, b.Name) })
	return result, nil
}

// nodeInspectRaw 校验 ID 并读取节点原始信息。
func (s *Service) nodeInspectRaw(ctx context.Context, id string) (swarm.Node, error) {
	if id == "" {
		return swarm.Node{}, fmt.Errorf("缺少节点 ID")
	}
	node, err := s.svc.NodeInspect(ctx, id)
	if err != nil {
		return swarm.Node{}, fmt.Errorf("获取节点详情失败: %w", err)
	}
	return node, nil
}

// ─── 辅助函数 ───

// nodeInfoFromRaw 将节点转换为列表结构。
func nodeInfoFromRaw(node swarm.Node) NodeInfo {
	return NodeInfo{
		ID:            node.ID,
		Hostname:      node.Description.Hostname,
		Role:          string(node.Spec.Role),
		Availability:  string(node.Spec.Availability),
		State:         string(node.Status.State),
		Addr:          node.Status.Addr,
		EngineVersion: node.Description.Engine.EngineVersion,
		Leader:        node.ManagerStatus != nil && node.ManagerStatus.Leader,
	}
}

// nodeDetailFromRaw 将节点转换为详情结构。
func nodeDetailFromRaw(node swarm.Node) *NodeDetail {
	info := nodeInfoFromRaw(node)
	return &NodeDetail{
		ID: info.ID, Version: node.Version.Index, Hostname: info.Hostname, Role: info.Role, Availability: info.Availability, State: info.State,
		Addr: info.Addr, EngineVersion: info.EngineVersion, Leader: info.Leader,
		OS: node.Description.Platform.OS, Architecture: node.Description.Platform.Architecture,
		CPUs: node.Description.Resources.NanoCPUs / 1e9, MemoryBytes: node.Description.Resources.MemoryBytes,
		Labels: node.Spec.Labels, CreatedAt: node.Meta.CreatedAt.Format(time.RFC3339), UpdatedAt: node.Meta.UpdatedAt.Format(time.RFC3339),
	}
}
