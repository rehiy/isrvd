package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"isrvd/server/app"
	"isrvd/server/cluster"
	"isrvd/server/config"
)

// main 加载配置并运行服务，出错时以非零状态退出。
func main() {
	if err := config.Init(); err != nil {
		panic(err)
	}
	defer config.Close()

	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "isrvd:", err)
		config.Close()
		os.Exit(1)
	}
}

// ─── 辅助函数 ───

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
