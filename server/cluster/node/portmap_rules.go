package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"

	"isrvd/server/cluster/tunnel"
)

// NodePortMapUpdate 整体替换节点的端口转发规则。先绑定端口，保存成功后开始转发。
// 修改到重叠地址时先释放旧监听，失败时尝试恢复。
func (s *Service) NodePortMapUpdate(ctx context.Context, id string, req *PortMapRequest) (*NodeInfo, error) {
	rules, err := normalizePortMaps(req.PortMaps)
	if err != nil {
		return nil, err
	}

	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	if s.closed {
		return nil, net.ErrClosed
	}

	n := s.nodes.byID(id)
	if n == nil {
		return nil, ErrNotFound
	}
	if n.Status == StatusRevoked {
		return nil, errors.New("已吊销的节点不能配置端口转发")
	}
	if req.ExpectedPortMaps != nil && !slices.Equal(editablePortMaps(n.PortMaps), req.ExpectedPortMaps) {
		return nil, ErrPortMapConflict
	}
	if len(rules) > 0 && !s.agentSupportsPortMap(id) {
		return nil, errors.New("该节点程序不支持端口转发，请先升级节点")
	}
	for _, other := range s.nodes.list() {
		if other.ID == id {
			continue
		}
		for _, f := range other.PortMaps {
			if !f.hasStoredBind() {
				continue
			}
			key := f.key()
			if slices.ContainsFunc(rules, func(r PortMap) bool { return key.overlaps(r.key()) }) {
				return nil, fmt.Errorf("监听地址 %s/%s 已被节点 %s 使用", key.address(), key.proto, other.Name)
			}
		}
	}

	var pending []*portListener
	var released []PortMap
	committed := false
	defer func() {
		if committed {
			return
		}
		for _, listener := range pending {
			listener.close()
		}
		for _, old := range released {
			if err := s.portmapStart(id, old); err != nil {
				logger.Warn("恢复端口转发失败", "node", id, "listen", old.key().address(), "proto", old.Proto, "error", err)
			}
		}
	}()
	keep := make(map[portKey]bool, len(rules))
	for _, rule := range rules {
		keep[rule.key()] = true
	}
	for _, r := range rules {
		key := r.key()
		if l := s.listeners[key]; l != nil {
			if l.nodeID != id {
				return nil, fmt.Errorf("监听地址 %s/%s 已被占用", key.address(), key.proto)
			}
			continue
		}
		for _, old := range n.PortMaps {
			if !old.hasStoredBind() {
				continue
			}
			oldKey := old.key()
			if l := s.listeners[oldKey]; l != nil && l.nodeID == id && !keep[oldKey] && key.overlaps(oldKey) {
				s.portmapStop(oldKey)
				released = append(released, old)
			}
		}
		listener, err := bindPortMap(id, r)
		if err != nil {
			return nil, err
		}
		pending = append(pending, listener)
	}

	updated, err := s.nodes.update(ctx, id, func(m *Node) error {
		m.PortMaps = rules
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("保存端口转发失败: %w", err)
	}
	committed = true

	for key, l := range s.listeners {
		if l.nodeID == id && !keep[key] {
			s.portmapStop(key)
		}
	}
	for _, listener := range pending {
		s.activatePortMap(listener)
	}
	for _, r := range rules {
		s.listeners[r.key()].replaceTarget(r.Target)
	}
	logger.Info("端口转发已更新", "id", id, "count", len(rules))
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nodeInfo(updated), nil
}

// agentSupportsPortMap 判断节点是否明确不支持端口转发：离线或未能协商出能力清单时无法判断，放行；
// 协商成功但清单里没有该能力，才视为不支持。
func (s *Service) agentSupportsPortMap(id string) bool {
	s.mu.RLock()
	c := s.conns[id]
	s.mu.RUnlock()
	return c == nil || c.info == nil || slices.Contains(c.info.Features, tunnel.FeaturePortMap)
}

// portmapRestore 启动时按持久化的规则恢复监听；单条失败只告警，不影响其他规则。
func (s *Service) portmapRestore() {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	for _, n := range s.nodes.list() {
		if n.Status == StatusRevoked {
			continue
		}
		for _, f := range n.PortMaps {
			if !f.hasStoredBind() {
				logger.Warn("已跳过缺少监听地址的端口转发，请重新配置", "node", n.ID, "port", f.Listen, "proto", f.Proto)
				continue
			}
			if s.listeners[f.key()] != nil {
				continue
			}
			if err := s.portmapStart(n.ID, f); err != nil {
				logger.Warn("恢复端口转发失败", "node", n.ID, "listen", f.key().address(), "proto", f.Proto, "error", err)
			}
		}
	}
}

// ─── 辅助函数 ───

// editablePortMaps 排除没有显式监听地址的旧规则，避免编辑时意外启用。
func editablePortMaps(rules []PortMap) []PortMap {
	return slices.DeleteFunc(slices.Clone(rules), func(rule PortMap) bool { return !rule.hasStoredBind() })
}
