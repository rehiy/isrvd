package cluster

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rehiy/libgo/logman"

	"isrvd/server/app"
	"isrvd/server/cluster/gateway"
	"isrvd/server/cluster/node"
	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/notify"
)

// RunCenter 启动中控网关和仅监听回环地址的本机应用。
func RunCenter(ctx context.Context) error {
	cfg := config.Current()
	// 先占用管理入口端口，再恢复已保存的端口转发。
	public, err := net.Listen("tcp", cfg.Server.ListenAddr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", cfg.Server.ListenAddr, err)
	}
	defer public.Close()
	private, err := loopbackListen()
	if err != nil {
		return err
	}
	defer private.Close()
	nodes, err := node.NewService(cfg)
	if err != nil {
		return err
	}
	local := app.New(app.StartOptions{
		PermissionRoutes: nodePermissionRoutes(),
		NodeManagement:   true,
		ValidateRoot:     node.ValidateRoot,
		ApplyRoot:        nodes.ApplyRoot,
	})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	upstream := &url.URL{Scheme: "http", Host: private.Addr().String()}
	srv := &http.Server{
		Handler: gateway.Handler(gateway.Options{
			Upstream:          upstream,
			Nodes:             nodes,
			AllowedOrigins:    func() []string { return config.Current().Server.AllowedOrigins },
			RouteKeys:         local.RouteKeys(),
			UserHeader:        account.GatewayUserHeader,
			TrustIdentity:     account.TrustGatewayIdentity,
			CredentialHeaders: account.GatewayCredentialHeaders,
			Audit:             local,
			Authorize:         local.ExternalAuthorize,
			Bootstrap:         local.ExternalBootstrap,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	gatewayDone := make(chan error, 1)
	go func() {
		logman.Info("center gateway start", "listen", public.Addr().String(), "upstream", private.Addr().String())
		err := srv.Serve(public)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		gatewayDone <- err
		cancel()
	}()

	alertsDone := make(chan struct{})
	go func() {
		defer close(alertsDone)
		nodes.AlertWatch(ctx, nodeAlertsEnabled, nodeStatusNotify)
	}()
	appErr := local.Serve(ctx, private)
	cancel()
	<-alertsDone
	// 被劫持的隧道连接不受 HTTP Shutdown 管理，先关闭节点服务。
	nodes.Close()
	shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
	}
	if err := <-gatewayDone; err != nil {
		return errors.Join(appErr, fmt.Errorf("中控网关停止: %w", err))
	}
	return appErr
}

// RunAgent 在回环地址运行本机应用，并维持到中控的连接。
func RunAgent(ctx context.Context, deployment config.ClusterConfig) error {
	private, err := loopbackListen()
	if err != nil {
		return err
	}
	defer private.Close()
	local := app.New(app.StartOptions{AllowEmptyOrigin: true})
	agent := node.NewAgent(node.AgentOptions{
		CenterURL: deployment.CenterURL,
		NodeToken: deployment.NodeToken,
		Upstream:  &url.URL{Scheme: "http", Host: private.Addr().String()},
		Token:     account.ServiceToken,
		Version:   config.Version,
	})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		logman.Info("agent start", "center", deployment.CenterURL)
		agent.Run(ctx)
	}()
	err = local.Serve(ctx, private)
	cancel()
	<-done
	return err
}

// ─── 辅助函数 ───

func loopbackListen() (net.Listener, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("监听回环端口失败: %w", err)
	}
	return listener, nil
}

func nodePermissionRoutes() []app.Route {
	entries := node.PermissionRoutes()
	routes := make([]app.Route, 0, len(entries))
	for _, entry := range entries {
		routes = append(routes, app.Route{
			Key: entry.Method + " " + entry.Path, Method: entry.Method,
			Path: strings.TrimPrefix(entry.Path, app.APINamespace), Module: "node", Label: entry.Label,
		})
	}
	return routes
}

func nodeAlertsEnabled() bool {
	cfg := config.Current().Notify
	return cfg != nil && cfg.Events != nil && cfg.Events.NodeEnabled && notify.WebhooksAvailable(cfg)
}

func nodeStatusNotify(id, name string, recovered bool, offline time.Duration) {
	cfg := config.Current().Notify
	if cfg == nil || cfg.Events == nil || !cfg.Events.NodeEnabled {
		return
	}
	event, level := "node.alert", "warning"
	seconds := int64(offline.Seconds())
	title := fmt.Sprintf("节点 %s 已离线", name)
	message := fmt.Sprintf("受管节点 %s 已持续离线约 %d 秒", name, seconds)
	if recovered {
		event, level = "node.recover", "info"
		title = fmt.Sprintf("节点 %s 已恢复上线", name)
		message = fmt.Sprintf("受管节点 %s 已重新上线，离线约 %d 秒", name, seconds)
	}
	notify.EventSend(cfg, "node:"+id, &notify.Event{
		Event: event, Level: level, Title: title, Message: message,
		Data: map[string]any{"nodeId": id, "nodeName": name, "offlineSeconds": seconds},
	})
}
