package node

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"isrvd/server/cluster/tunnel"
)

// 端口转发：中控监听 Bind:Listen，经隧道在受管机上连接 Target，双向中继 TCP 字节流或 UDP 数据报。
// 本文件只含规则模型与校验。中控规则提交与监听分别见 portmap_rules.go、portmap_listener.go。

// ErrPortMapConflict 表示提交的规则版本已过期。
var ErrPortMapConflict = errors.New("端口转发规则已变更，请刷新后重试")

// errPortMapBind 表示监听地址不是 IP。
var errPortMapBind = errors.New("监听地址必须是 IPv4 或 IPv6 地址")

// PortMap 端口转发规则
type PortMap struct {
	Name   string `yaml:"name,omitempty" json:"name,omitempty"` // 备注
	Proto  string `yaml:"proto" json:"proto"`                   // tcp / udp
	Bind   string `yaml:"bind" json:"bind"`                     // 中控监听 IP，留空默认 127.0.0.1
	Listen int    `yaml:"listen" json:"listen"`                 // 中控监听端口
	Target string `yaml:"target" json:"target"`                 // 节点侧目标 host:port，host 缺省为 127.0.0.1
}

// PortMapRequest 整体替换某节点的端口转发规则
type PortMapRequest struct {
	PortMaps         []PortMap `json:"portmaps"`
	ExpectedPortMaps []PortMap `json:"expected_portmaps"`
}

// portKey 标识一个监听套接字。
type portKey struct {
	proto string
	bind  netip.Addr
	port  int
}

// hasStoredBind 判断规则是否显式填写了监听 IP。
func (f PortMap) hasStoredBind() bool { return strings.TrimSpace(f.Bind) != "" }

// bindAddress 返回监听 IP，未填写时为回环地址。
func (f PortMap) bindAddress() string {
	if bind := strings.TrimSpace(f.Bind); bind != "" {
		return bind
	}
	return "127.0.0.1"
}

// key 返回规则占用的监听套接字标识。
func (f PortMap) key() portKey {
	bind, _ := netip.ParseAddr(f.bindAddress())
	return portKey{proto: f.Proto, bind: bind.Unmap(), port: f.Listen}
}

// address 返回监听地址 host:port。
func (k portKey) address() string {
	return net.JoinHostPort(k.bind.String(), strconv.Itoa(k.port))
}

// overlaps 判断同地址族的通配地址冲突，套接字也按地址族分别监听。
func (k portKey) overlaps(other portKey) bool {
	return k.proto == other.proto && k.port == other.port && k.bind.Is4() == other.bind.Is4() &&
		(k.bind == other.bind || k.bind.IsUnspecified() || other.bind.IsUnspecified())
}

// ─── 辅助函数 ───

// maxPortMaps 是单个节点的端口转发规则数上限。
const maxPortMaps = 32

// normalizePortMaps 校验并规整规则。
func normalizePortMaps(in []PortMap) ([]PortMap, error) {
	if len(in) > maxPortMaps {
		return nil, fmt.Errorf("每个节点最多 %d 条转发规则", maxPortMaps)
	}
	out := make([]PortMap, 0, len(in))
	for _, f := range in {
		f.Name = strings.TrimSpace(f.Name)
		f.Proto = strings.ToLower(strings.TrimSpace(f.Proto))
		if utf8.RuneCountInString(f.Name) > 64 {
			return nil, errors.New("转发备注不能超过 64 个字符")
		}
		if f.Proto != tunnel.TCP && f.Proto != tunnel.UDP {
			return nil, errors.New("转发协议只能是 tcp 或 udp")
		}
		if err := validateListenPort(f.Listen); err != nil {
			return nil, err
		}
		key := f.key()
		if !key.bind.IsValid() {
			return nil, errPortMapBind
		}
		f.Bind = key.bind.String()
		if slices.ContainsFunc(out, func(rule PortMap) bool { return key.overlaps(rule.key()) }) {
			return nil, fmt.Errorf("监听地址 %q 重复", key.address()+"/"+key.proto)
		}
		target, err := tunnel.NormalizeTarget(f.Target)
		if err != nil {
			return nil, err
		}
		f.Target = target
		out = append(out, f)
	}
	return out, nil
}

// validateListenPort 校验监听端口范围。
func validateListenPort(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("监听端口须为 1–65535")
	}
	return nil
}
