package cluster

import (
	"context"
	"net/url"

	"github.com/rehiy/libgo/logman"

	"isrvd/server/app"
	"isrvd/server/cluster/agent"
	"isrvd/server/config"
	"isrvd/server/service/account"
)

// RunAgent 在回环地址运行本机应用，并维持到中控的连接。
func RunAgent(ctx context.Context, deployment config.ClusterConfig) error {
	private, err := loopbackListen()
	if err != nil {
		return err
	}
	defer private.Close()
	local := app.New(app.StartOptions{AllowEmptyOrigin: true})
	client := agent.New(agent.Options{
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
		client.Run(ctx)
	}()
	err = local.Serve(ctx, private)
	cancel()
	<-done
	return err
}
