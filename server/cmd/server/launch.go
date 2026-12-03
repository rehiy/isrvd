package main

import (
	"context"
	"os/signal"
	"syscall"

	"isrvd/server/app"
	"isrvd/server/cluster"
	"isrvd/server/config"
)

// run 按部署模式启动，信号统一交由入口处理。
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	deployment := config.Cluster()
	switch deployment.Mode {
	case config.ModeCenter:
		return cluster.RunCenter(ctx)
	case config.ModeAgent:
		return cluster.RunAgent(ctx, deployment)
	default:
		return app.New(app.StartOptions{}).Serve(ctx, nil)
	}
}
