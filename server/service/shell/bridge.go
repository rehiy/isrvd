package shell

import (
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/relay"
	"github.com/rehiy/libgo/websocket"
)

// ResizeControlPrefix 标记调整终端尺寸的控制消息，与普通输入区分。
const ResizeControlPrefix = "\x00isrvd:resize:"

// BridgeOptions 定义终端 WebSocket 双向桥接的可选行为。
type BridgeOptions struct {
	Name    string               // 会话名称，用于日志标识
	Welcome string               // 建立连接后发送的欢迎内容
	Resize  func(cols, rows int) // 终端尺寸变更回调
	Close   func()               // 连接结束回调
	Cleanup func()               // 清理终端资源的回调
}

// terminalResizeReader 从输入中分离出调整尺寸的消息。
type terminalResizeReader struct {
	reader io.Reader
	resize func(cols, rows int)
}

// Read 处理并跳过调整尺寸的消息，只返回普通输入。
func (r terminalResizeReader) Read(p []byte) (int, error) {
	for {
		n, err := r.reader.Read(p)
		if n > 0 {
			if cols, rows, ok := parseTerminalResize(p[:n]); ok {
				r.resize(cols, rows)
				continue
			}
		}
		return n, err
	}
}

// Bridge 在 WebSocket 与终端输入/输出流之间做双向转发。
// stdin/stdout 可来自本地 PTY、进程管道或容器 exec 会话。
func Bridge(conn *websocket.ServerConn, stdin io.Writer, stdout io.Reader, opt BridgeOptions) {
	name := opt.Name
	if name == "" {
		name = "terminal"
	}
	stop := websocket.KeepAlive(conn, 25*time.Second)
	defer stop()

	if opt.Welcome != "" {
		_, _ = conn.Write([]byte(opt.Welcome))
	}

	wsReader := io.Reader(conn)
	if opt.Resize != nil {
		wsReader = terminalResizeReader{reader: conn, resize: opt.Resize}
	}

	err := relay.Bridge(
		relay.NewEndpoint(wsReader, conn, conn),
		relay.NewEndpoint(stdout, stdin, terminalCloser(stdin, stdout, opt.Close)),
	)
	if err != nil && err != io.EOF {
		logman.Error("shell bridge error", "name", name, "error", err)
	}

	if opt.Cleanup != nil {
		opt.Cleanup()
	}
}

// closerFunc 把函数适配为 io.Closer。
type closerFunc func()

// Close 实现 io.Closer。
func (fn closerFunc) Close() error {
	fn()
	return nil
}

// multiCloser 依次关闭多个资源。
type multiCloser []io.Closer

// Close 关闭全部资源，返回遇到的第一个错误。
func (closers multiCloser) Close() error {
	var firstErr error
	for _, closer := range closers {
		if closer == nil {
			continue
		}
		if err := closer.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ─── 辅助函数 ───

// parseTerminalResize 解析终端尺寸控制消息；第三个返回值表示是否为控制消息，尺寸无效时为 0。
func parseTerminalResize(data []byte) (int, int, bool) {
	msg := string(data)
	if !strings.HasPrefix(msg, ResizeControlPrefix) {
		return 0, 0, false
	}
	size := strings.TrimPrefix(msg, ResizeControlPrefix)
	colsText, rowsText, ok := strings.Cut(size, ":")
	if !ok {
		return 0, 0, true
	}
	cols, err := strconv.Atoi(colsText)
	if err != nil {
		return 0, 0, true
	}
	rows, err := strconv.Atoi(rowsText)
	if err != nil {
		return 0, 0, true
	}
	if cols < 10 || rows < 3 || cols > 1000 || rows > 1000 {
		return 0, 0, true
	}
	return cols, rows, true
}

// terminalCloser 返回终端关闭器，优先使用 closeFn，否则关闭输入输出流。
func terminalCloser(stdin io.Writer, stdout io.Reader, closeFn func()) io.Closer {
	if closeFn != nil {
		return closerFunc(closeFn)
	}
	return multiCloser{closerFrom(stdout), closerFrom(stdin)}
}

// closerFrom 返回值实现的 io.Closer，未实现时为 nil。
func closerFrom(v any) io.Closer {
	closer, _ := v.(io.Closer)
	return closer
}
