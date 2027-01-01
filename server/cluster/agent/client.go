package agent

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/wstunnel"

	"isrvd/server/cluster/tunnel"
)

// logger 输出节点接入日志。
var logger = logman.Named("node")

// Options 受管机隧道客户端配置
type Options struct {
	CenterURL string                 // 中控地址（http(s)://host:port，不含 /api）
	NodeToken string                 // 节点令牌，由中控生成并从环境变量传入；不另存凭据文件
	Upstream  *url.URL               // 本机 isrvd 的回环地址
	Token     func() (string, error) // 返回访问本机 isrvd 的 API 令牌；每个转发的请求都会取一次，转发的请求以令牌所属成员身份执行
	Version   string                 // 程序版本
}

// Client 受管机侧隧道客户端：用节点令牌连接中控、保持常连，并把中控经隧道转发来的请求交给本机 isrvd。
// 自身不监听任何端口。
type Client struct {
	opt     Options
	handler http.Handler
}

// New 创建隧道客户端
func New(opt Options) *Client {
	a := &Client{opt: opt}
	a.handler = a.newHandler()
	return a
}

// retryDelay 是中控拒绝接入后再次尝试的间隔。
const retryDelay = time.Minute

// Run 阻塞运行常连循环，ctx 取消后返回
func (a *Client) Run(ctx context.Context) {
	for ctx.Err() == nil {
		logger.Info("正在连接中控", "center", a.opt.CenterURL)
		err := wstunnel.Maintain(ctx, wstunnel.MaintainOptions{
			Dial: func(ctx context.Context) (*wstunnel.Session, error) {
				return wstunnel.Dial(ctx, wstunnel.DialOptions{
					URL:    a.opt.CenterURL + tunnel.ConnectPath,
					Header: http.Header{"Authorization": {"Bearer " + a.opt.NodeToken}},
				})
			},
			Serve:        func(sess *wstunnel.Session) { a.serve(ctx, sess, tunnel.Control) },
			OnConnect:    func(*wstunnel.Session) { logger.Info("已连接中控", "center", a.opt.CenterURL) },
			OnDisconnect: func(*wstunnel.Session) { logger.Warn("与中控的连接已断开，将自动重连") },
			OnError:      func(err error) { logger.Warn("连接中控失败", "error", err) },
		})
		if errors.Is(err, wstunnel.ErrUnauthorized) {
			// 节点被吊销或删除，与中控数据被重置、恢复了旧备份，在这里看起来完全一样，
			// 所以只记录错误并重试：中控数据恢复后自动重连。
			logger.Error("中控入口拒绝节点接入，每分钟重试；请检查中控或反向代理认证",
				"center", a.opt.CenterURL, "error", err)
			if !wstunnel.Sleep(ctx, retryDelay) {
				return
			}
			continue
		}
		return
	}
}

// maintainData 为每种数据流量独立拨号和退避，生命周期受控制连接约束。
func (a *Client) maintainData(ctx context.Context, kind, generation string) {
	for ctx.Err() == nil {
		err := wstunnel.Maintain(ctx, wstunnel.MaintainOptions{
			Dial: func(ctx context.Context) (*wstunnel.Session, error) {
				return wstunnel.Dial(ctx, wstunnel.DialOptions{URL: a.opt.CenterURL + tunnel.DataPath, Header: http.Header{
					"Authorization": {"Bearer " + a.opt.NodeToken}, tunnel.ChannelHeader: {kind}, tunnel.GenerationHeader: {generation},
				}})
			},
			Serve:   func(sess *wstunnel.Session) { a.serve(ctx, sess, kind) },
			OnError: func(error) { logger.Warn("数据通道连接失败", "channel", kind) },
		})
		if !errors.Is(err, wstunnel.ErrUnauthorized) || !wstunnel.Sleep(ctx, retryDelay) {
			return
		}
	}
}

// serve 在控制通道收到协商确认后启动两个独立连接。
func (a *Client) serve(parent context.Context, sess *wstunnel.Session, kind string) {
	ctx, cancel := context.WithCancel(parent)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	var once sync.Once
	defer once.Do(func() {}) // 退出前等待启动回调完成，防止与 workers.Wait 并发添加任务。
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if kind == tunnel.Control && r.URL.Path == tunnel.EnablePath && r.Method == http.MethodGet {
			generation := r.Header.Get(tunnel.GenerationHeader)
			if generation == "" {
				http.Error(w, "invalid generation", 400)
				return
			}
			once.Do(func() {
				for _, k := range []string{tunnel.Interactive, tunnel.Business} {
					workers.Go(func() { a.maintainData(ctx, k, generation) })
				}
			})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if tunnel.HTTPChannel(r) != kind || (kind != tunnel.Control && r.URL.Path == tunnel.AgentInfoPath) {
			http.Error(w, "channel mismatch", http.StatusForbidden)
			return
		}
		a.handler.ServeHTTP(w, r)
	})
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	httpConns := &streamListener{ch: make(chan net.Conn), done: make(chan struct{})}
	startedAt := time.Now()
	go func() {
		if err := srv.Serve(httpConns); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Warn("节点隧道服务结束", "error", err, "duration", time.Since(startedAt))
		}
	}()
	defer srv.Close()
	defer httpConns.Close()

	for {
		conn, err := sess.Accept()
		if err != nil {
			return
		}
		go dispatchStream(conn, httpConns, kind)
	}
}

// bufConn 让已偷看首字节的连接继续经 bufio 读取，不丢失缓冲内的数据。
type bufConn struct {
	net.Conn
	r *bufio.Reader
}

// Read 先读出握手时已缓冲的数据，再读底层连接。
func (c *bufConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

// streamListener 把已分流的 HTTP 流交给 http.Server。
type streamListener struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

// push 将隧道流交给 Accept，监听已关闭时直接关闭该流。
func (l *streamListener) push(c net.Conn) {
	select {
	case l.ch <- c:
	case <-l.done:
		_ = c.Close()
	}
}

// Accept 等待中控打开的下一条连接，监听关闭后返回 net.ErrClosed。
func (l *streamListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

// Close 停止接收连接，可重复调用。
func (l *streamListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

// Addr 返回占位地址，仅用于满足 net.Listener。
func (l *streamListener) Addr() net.Addr {
	return streamAddr("wstunnel")
}

// streamAddr 是没有真实网络地址的占位地址。
type streamAddr string

// Network 实现 net.Addr。
func (a streamAddr) Network() string {
	return "wstunnel"
}

// String 实现 net.Addr。
func (a streamAddr) String() string {
	return string(a)
}

// ─── 辅助函数 ───

// dispatchStream 按首字节区分 HTTP 流与端口转发流。
func dispatchStream(conn net.Conn, httpConns *streamListener, kind string) {
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	first, err := r.Peek(1)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		_ = conn.Close()
		return
	}
	if (first[0] == tunnel.PortMapMagic) != (kind == tunnel.Business) {
		_ = conn.Close()
		return
	}
	if kind == tunnel.Business {
		servePortMap(conn, r)
		return
	}
	httpConns.push(&bufConn{Conn: conn, r: r})
}
