package agent

import (
	"context"
	"errors"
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

// Run 保持控制连接，数据连接只在中控确认协商后启动。
func (a *Client) Run(ctx context.Context) {
	a.maintain(ctx, tunnel.Control, "")
}

// maintain 每个通道独立拨号和退避，认证被拒绝时每分钟重试。
func (a *Client) maintain(ctx context.Context, kind, generation string) {
	headers := http.Header{"Authorization": {"Bearer " + a.opt.NodeToken}}
	if kind != tunnel.Control {
		headers.Set(tunnel.ChannelHeader, kind)
		headers.Set(tunnel.GenerationHeader, generation)
	}
	for ctx.Err() == nil {
		err := wstunnel.Maintain(ctx, wstunnel.MaintainOptions{
			Dial: func(ctx context.Context) (*wstunnel.Session, error) {
				return wstunnel.Dial(ctx, wstunnel.DialOptions{URL: a.opt.CenterURL + tunnel.ConnectPath, Header: headers})
			},
			Serve:        func(sess *wstunnel.Session) { a.serve(ctx, sess, kind) },
			OnConnect:    func(*wstunnel.Session) { logger.Info("已连接中控", "channel", kind) },
			OnDisconnect: func(*wstunnel.Session) { logger.Info("与中控的连接已断开", "channel", kind) },
			OnError:      func(err error) { logger.Warn("连接中控失败", "channel", kind, "error", err) },
		})
		if !errors.Is(err, wstunnel.ErrUnauthorized) {
			return
		}
		logger.Warn("中控拒绝接入，每分钟重试", "channel", kind)
		if !wstunnel.Sleep(ctx, retryDelay) {
			return
		}
	}
}

// serve 按已认证的连接类型分派流，业务连接只接收端口转发协议。
func (a *Client) serve(ctx context.Context, sess *wstunnel.Session, kind string) {
	switch kind {
	case tunnel.Business:
		for {
			conn, err := sess.Accept()
			if err != nil {
				return
			}
			go servePortMap(conn)
		}
	case tunnel.Control:
		ctx, cancel := context.WithCancel(ctx)
		var workers sync.WaitGroup
		var once sync.Once
		defer workers.Wait()
		defer cancel()
		defer once.Do(func() {}) // 等待协商回调完成注册后再回收工作协程。
		a.serveHTTP(sess, kind, func(generation string) {
			once.Do(func() {
				for _, k := range []string{tunnel.Interactive, tunnel.Business} {
					workers.Go(func() { a.maintain(ctx, k, generation) })
				}
			})
		})
	case tunnel.Interactive:
		a.serveHTTP(sess, kind, nil)
	}
}

func (a *Client) serveHTTP(sess *wstunnel.Session, kind string, enable func(string)) {
	srv := &http.Server{
		Handler:           a.channelHandler(kind, enable),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	defer srv.Close()
	if err := srv.Serve(sess.Listener()); err != nil && !errors.Is(err, http.ErrServerClosed) {
		select {
		case <-sess.Done():
		default:
			logger.Warn("节点隧道服务结束", "channel", kind, "error", err)
		}
	}
}

// channelHandler 在签发本机令牌前复核请求所属通道。
func (a *Client) channelHandler(kind string, enable func(string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tunnel.HTTPChannel(r) != kind {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// 普通信息查询沿用原接口；控制会话登记后，带标识的查询确认数据通道启动。
		if generations := r.Header.Values(tunnel.GenerationHeader); r.URL.Path == tunnel.AgentInfoPath && len(generations) != 0 {
			if enable == nil || r.Method != http.MethodGet || len(generations) != 1 || generations[0] == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			enable(generations[0])
			w.WriteHeader(http.StatusNoContent)
			return
		}
		a.handler.ServeHTTP(w, r)
	})
}
