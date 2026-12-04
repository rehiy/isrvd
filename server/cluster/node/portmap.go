package node

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 端口转发：中控监听 Bind:Listen，经隧道在受管机上连接 Target，双向中继 TCP 字节流或 UDP 数据报。
// 本文件只含规则模型与校验。中控规则提交与监听分别见 portmap_rules.go、portmap_listener.go。
// 隧道格式、双向中继与受管机侧处理见 portmap_wire.go。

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
	PortMaps []PortMap `json:"portmaps"`
}

// 转发协议与规则上限
const (
	ProtoTCP = "tcp"
	ProtoUDP = "udp"

	maxPortMaps  = 32
	maxTargetLen = 200
)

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
		if f.Proto != ProtoTCP && f.Proto != ProtoUDP {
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
		target, err := normalizeTarget(f.Target)
		if err != nil {
			return nil, err
		}
		f.Target = target
		out = append(out, f)
	}
	return out, nil
}

func validateListenPort(port int) error {
	if port < 1 || port > 65535 {
		return errors.New("监听端口须为 1–65535")
	}
	return nil
}

// hostPattern 目标主机名（IP 另行用 net.ParseIP 校验）
var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,251}[A-Za-z0-9])?$`)

// normalizeTarget 校验 host:port，host 缺省为 127.0.0.1。
func normalizeTarget(target string) (string, error) {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(target))
	if err != nil {
		return "", errors.New("目标地址格式应为 host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("目标端口须为 1–65535")
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if net.ParseIP(host) == nil && !hostPattern.MatchString(host) {
		return "", errors.New("目标主机无效")
	}
	out := net.JoinHostPort(host, portText)
	if len(out) > maxTargetLen {
		return "", errors.New("目标地址过长")
	}
	return out, nil
}

var errPortMapBind = errors.New("监听地址必须是 IPv4 或 IPv6 地址")

// portKey 标识一个监听套接字。
type portKey struct {
	proto string
	bind  netip.Addr
	port  int
}

func (f PortMap) hasStoredBind() bool { return strings.TrimSpace(f.Bind) != "" }

func (f PortMap) bindAddress() string {
	if bind := strings.TrimSpace(f.Bind); bind != "" {
		return bind
	}
	return "127.0.0.1"
}

func (f PortMap) key() portKey {
	bind, _ := netip.ParseAddr(f.bindAddress())
	return portKey{proto: f.Proto, bind: bind.Unmap(), port: f.Listen}
}

func (k portKey) address() string {
	return net.JoinHostPort(k.bind.String(), strconv.Itoa(k.port))
}

// overlaps 判断同地址族的通配地址冲突，套接字也按地址族分别监听。
func (k portKey) overlaps(other portKey) bool {
	return k.proto == other.proto && k.port == other.port && k.bind.Is4() == other.bind.Is4() &&
		(k.bind == other.bind || k.bind.IsUnspecified() || other.bind.IsUnspecified())
}
