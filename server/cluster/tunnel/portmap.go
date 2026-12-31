package tunnel

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// 端口转发支持的协议。
const (
	TCP = "tcp"
	UDP = "udp"

	// maxTargetLen 是目标地址的长度上限。
	maxTargetLen = 200
)

// PortMapMagic 是转发流的首字节，与以 ASCII 请求方法开头的 HTTP 流区分。
// 两类流的格式如下。
//
//	HTTP 流  首字节是请求方法的 ASCII 字母
//	转发流   PortMapMagic | 协议(1=tcp 2=udp) | 目标长度(1 字节) | 目标 host:port
//
// UDP 在流上以「2 字节大端长度 + 数据报」分帧。
const PortMapMagic byte = 0x00

// WritePortMapHeader 发送转发流头部，target 须经 NormalizeTarget 校验。
func WritePortMapHeader(w io.Writer, proto, target string) error {
	var kind byte
	switch proto {
	case TCP:
		kind = 1
	case UDP:
		kind = 2
	default:
		return fmt.Errorf("未知的转发协议 %q", proto)
	}
	if len(target) > 0xff {
		return fmt.Errorf("转发目标过长 %d", len(target))
	}
	_, err := w.Write(append([]byte{PortMapMagic, kind, byte(len(target))}, target...))
	return err
}

// ReadPortMapHeader 读取转发流头部，目标地址由接收方校验。
func ReadPortMapHeader(r io.Reader) (proto, target string, err error) {
	var head [3]byte
	if _, err = io.ReadFull(r, head[:]); err != nil {
		return "", "", err
	}
	if head[0] != PortMapMagic {
		return "", "", fmt.Errorf("无效的转发流标识 %d", head[0])
	}
	switch head[1] {
	case 1:
		proto = TCP
	case 2:
		proto = UDP
	default:
		return "", "", fmt.Errorf("未知的转发协议 %d", head[1])
	}
	buf := make([]byte, head[2])
	if _, err = io.ReadFull(r, buf); err != nil {
		return "", "", err
	}
	return proto, string(buf), nil
}

// WriteUDPFrame 写入一个 UDP 数据报帧：2 字节大端长度 + 数据；超长的数据报直接丢弃。
func WriteUDPFrame(w io.Writer, p []byte) error {
	if len(p) > 0xffff {
		return nil
	}
	buf := make([]byte, 2+len(p))
	binary.BigEndian.PutUint16(buf, uint16(len(p)))
	copy(buf[2:], p)
	_, err := w.Write(buf)
	return err
}

// ReadUDPFrame 读取一个 UDP 数据报帧到 buf（至少 65535 字节），返回数据长度。
func ReadUDPFrame(r io.Reader, buf []byte) (int, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, err
	}
	n := int(binary.BigEndian.Uint16(head[:]))
	_, err := io.ReadFull(r, buf[:n])
	return n, err
}

// hostPattern 目标主机名（IP 另行用 net.ParseIP 校验）
var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,251}[A-Za-z0-9])?$`)

// NormalizeTarget 校验 host:port，host 缺省为 127.0.0.1。
func NormalizeTarget(target string) (string, error) {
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

// RelayTCP 双向拷贝：一侧正常结束时只半关闭写端，让另一方向继续排空；任一方向出错则关闭两端。
func RelayTCP(a, b net.Conn) {
	var wg sync.WaitGroup
	cp := func(dst, src net.Conn) {
		if _, err := io.Copy(dst, src); err != nil {
			_ = a.Close()
			_ = b.Close()
			return
		}
		closeWrite(dst)
	}
	wg.Go(func() { cp(a, b) })
	wg.Go(func() { cp(b, a) })
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
}

// ─── 辅助函数 ───

// closeWrite 半关闭写端；隧道流（yamux）的 Close 本身就是半关闭。
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}
