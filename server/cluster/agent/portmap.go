package agent

import (
	"bufio"
	"errors"
	"net"
	"syscall"
	"time"

	"isrvd/server/cluster/tunnel"
)

// servePortMap 受管机侧处理中控发起的转发流：读取转发头部、拨号目标并双向中继；
// r 是偷看过首字节的读取缓冲。
func servePortMap(conn net.Conn, r *bufio.Reader) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	proto, raw, err := tunnel.ReadPortMapHeader(r)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		logger.Warn("转发头部无效", "error", err)
		return
	}
	target, err := tunnel.NormalizeTarget(raw)
	if err != nil {
		logger.Warn("转发目标无效", "target", raw, "error", err)
		return
	}
	out, err := (&net.Dialer{Timeout: 10 * time.Second}).Dial(proto, target)
	if err != nil {
		logger.Warn("连接转发目标失败", "proto", proto, "target", target, "error", err)
		return
	}
	defer out.Close()

	stream := &bufConn{Conn: conn, r: r}
	if proto == tunnel.UDP {
		relayUDP(stream, out)
		return
	}
	tunnel.RelayTCP(stream, out)
}

// relayUDP 在转发流（带长度分帧）与已连接的 UDP 套接字之间中继；任一侧结束即返回，由调用方关闭两端。
func relayUDP(stream, out net.Conn) {
	go func() {
		buf := make([]byte, 65535)
		for {
			n, err := out.Read(buf)
			if errors.Is(err, syscall.ECONNREFUSED) {
				continue // 目标暂不可达的 ICMP 回执，不终止会话
			}
			if err != nil || tunnel.WriteUDPFrame(stream, buf[:n]) != nil {
				_ = stream.Close()
				return
			}
		}
	}()
	buf := make([]byte, 65535)
	for {
		n, err := tunnel.ReadUDPFrame(stream, buf)
		if err != nil {
			return
		}
		if _, err := out.Write(buf[:n]); err != nil && !errors.Is(err, syscall.ECONNREFUSED) {
			return
		}
	}
}
