package node

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var (
	// ErrAlreadyOnline 表示同一节点已有连接在线，拒绝重复接入。
	ErrAlreadyOnline = errors.New("节点已在线，请勿重复连接")
	// ErrUnauthorized 节点凭据无效
	ErrUnauthorized = errors.New("节点凭据无效")
	// ErrRateLimited 请求过于频繁
	ErrRateLimited = errors.New("请求过于频繁，请稍后再试")
)

// Handshake 将已认证的节点和通道绑定到一次升级，避免网关重复传递会话标识。
type Handshake struct {
	node *Node
	kind string
	slot *channelSlot
}

// Authenticate 校验令牌并预占本次握手。仅控制连接可激活节点。
func (s *Service) Authenticate(ctx context.Context, token, ip, kind, generation string) (*Handshake, error) {
	if !s.authLimit.allow(ip) {
		return nil, ErrRateLimited
	}
	if len(token) < 64 || len(token) > 96 {
		logger.Warn("节点接入被拒绝", "reason", "missing_or_invalid_authorization", "remote", ip)
		s.authLimit.record(ip)
		return nil, ErrUnauthorized
	}
	tokenHash := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		logger.Warn("节点接入被拒绝", "reason", "service_closed", "remote", ip)
		return nil, ErrUnauthorized
	}
	n := s.nodes.find(func(n *Node) bool { return secretsEqual(n.TokenHash, tokenHash) })
	if n == nil || (n.Status != StatusPending && n.Status != StatusActive) {
		reason := "token_not_found"
		if n != nil {
			reason = "invalid_node_status"
		}
		logger.Warn("节点接入被拒绝", "reason", reason, "remote", ip)
		s.authLimit.record(ip)
		return nil, ErrUnauthorized
	}
	if kind != "" || generation != "" {
		parent := s.conns[n.ID]
		slot := parent.dataSlot(kind)
		if n.Status != StatusActive || slot == nil || parent.generation != generation {
			return nil, ErrUnauthorized
		}
		if slot.current.Load() != nil || slot.pending != nil {
			return nil, ErrAlreadyOnline
		}
		slot.pending = &Handshake{node: n, kind: kind, slot: slot}
		return slot.pending, nil
	}
	if s.conns[n.ID] != nil || s.connecting[n.ID] != nil {
		return nil, ErrAlreadyOnline
	}
	if n.Status == StatusPending {
		activated, err := s.nodes.update(ctx, n.ID, func(n *Node) error {
			if n.Status != StatusPending || !secretsEqual(n.TokenHash, tokenHash) {
				return ErrUnauthorized
			}
			n.Status = StatusActive
			return nil
		})
		if err != nil {
			logger.Warn("节点激活失败", "id", n.ID, "error", err)
			return nil, ErrUnauthorized
		}
		n = activated
	}
	s.connecting[n.ID] = n
	return &Handshake{node: n}, nil
}

// ReleaseConnection 只释放本次握手尚未消费的预占。
func (s *Service) ReleaseConnection(h *Handshake) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.slot != nil {
		if h.slot.pending == h {
			h.slot.pending = nil
		}
	} else if s.connecting[h.node.ID] == h.node {
		delete(s.connecting, h.node.ID)
	}
}

// rateLimiter 按来源 IP 在滑动窗口内计数，纯内存实现。
type rateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

// allow 判断窗口内的计数是否仍低于上限
func (l *rateLimiter) allow(key string) bool {
	const maxFailures = 10
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(key, time.Now())) < maxFailures
}

// record 记录一次计数
func (l *rateLimiter) record(key string) {
	const maxSources = 4096
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	previous := l.prune(key, now)
	if len(previous) == 0 && len(l.hits) >= maxSources {
		// 新来源达到容量时先清理过期来源，再回收最久未失败的来源。
		cutoff := now.Add(-time.Minute)
		var oldestKey string
		var oldestTime time.Time
		for source, hits := range l.hits {
			last := hits[len(hits)-1]
			if last.Before(cutoff) {
				delete(l.hits, source)
				continue
			}
			if oldestKey == "" || last.Before(oldestTime) {
				oldestKey, oldestTime = source, last
			}
		}
		if len(l.hits) >= maxSources && oldestKey != "" {
			delete(l.hits, oldestKey)
		}
	}
	l.hits[key] = append(previous, now)
}

// prune 清除一分钟窗口之外的记录，返回窗口内剩余的时间点。
func (l *rateLimiter) prune(key string, now time.Time) []time.Time {
	times := l.hits[key]
	cutoff := now.Add(-time.Minute)
	i := 0
	for i < len(times) && times[i].Before(cutoff) {
		i++
	}
	times = times[i:]
	if len(times) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = times
	return times
}

// ─── 辅助函数 ───

// hashToken 返回令牌的 SHA-256 摘要，存储中不保留令牌原文。
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// secretsEqual 常量时间比较两个密钥（或哈希）；任一为空视为不相等
func secretsEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
