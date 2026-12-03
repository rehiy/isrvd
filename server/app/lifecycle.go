package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/rehiy/libgo/logman"

	"isrvd/server/config"
	"isrvd/server/service/notify"
	"isrvd/server/service/overview"
)

// watchReload 统一持有 HTTP 服务与信号生命周期，避免多个退出回调抢先终止进程。
func (app *App) watchReload(server *http.Server, listener net.Listener) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)

	// 单个协程串行重载，退出时等待它结束，避免与服务清理并发。
	reloadDone := make(chan struct{})
	go func() {
		defer close(reloadDone)
		retry := time.NewTicker(15 * time.Second)
		defer retry.Stop()
		for {
			force := false
			select {
			case <-ctx.Done():
				return
			case <-retry.C:
				app.retryGateways(ctx)
				continue
			case <-hup:
				force = true
				logman.Info("received SIGHUP, reloading...")
			case <-config.ReloadCh:
			}
			if ctx.Err() != nil {
				return
			}
			app.reload(ctx, force)
		}
	}()

	listenErr := make(chan error, 1)
	go func() {
		if listener != nil {
			logman.Info("httpd start", "address", listener.Addr().String())
			listenErr <- server.Serve(listener)
			return
		}
		logman.Info("httpd start", "address", server.Addr)
		listenErr <- server.ListenAndServe()
	}()

	select {
	case err := <-listenErr:
		if !errors.Is(err, http.ErrServerClosed) {
			logman.Error("httpd server stopped", "error", err)
		}
	case <-ctx.Done():
		logman.Info("received signal, shutting down...")
	}

	stop()
	app.shutdown(server, reloadDone)
}

func (app *App) cancelServiceRequests() {
	app.requestCtxMu.RLock()
	cancel := app.requestsCancel
	app.requestCtxMu.RUnlock()
	if cancel != nil {
		cancel()
	}
}

func (app *App) resetRequestContext() {
	ctx, cancel := context.WithCancel(app.lifecycleCtx)
	app.requestCtxMu.Lock()
	app.requestsCtx = ctx
	app.requestsCancel = cancel
	app.requestCtxMu.Unlock()
}

// tryLockRequestServices 获取当前请求代际。返回非 nil 时调用方持有 servicesMu 的读锁，使用完服务后释放。
func (app *App) tryLockRequestServices() context.Context {
	// 重载持有或等待写锁时快速失败，避免新请求排队。
	if app == nil || !app.servicesMu.TryRLock() {
		return nil
	}
	app.requestCtxMu.RLock()
	ctx := app.requestsCtx
	app.requestCtxMu.RUnlock()
	if ctx == nil || ctx.Err() != nil {
		app.servicesMu.RUnlock()
		return nil
	}
	return ctx
}

// shutdown 先等待 HTTP 请求，再为后台任务提供独立宽限期。
func (app *App) shutdown(server *http.Server, reloadDone <-chan struct{}) {
	upgradeDone := make(chan struct{})
	go func() {
		defer close(upgradeDone)
		overview.StopSelfUpgrade()
	}()
	httpCtx, httpCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := server.Shutdown(httpCtx); err != nil {
		logman.Warn("httpd shutdown grace period expired", "error", err)
		_ = server.Close()
	}
	httpCancel()

	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-upgradeDone
		<-reloadDone
		app.servicesMu.Lock()
		app.retireServices(app.serviceGeneration)
		app.servicesMu.Unlock()
		app.cleanupWG.Wait()
	}()

	serviceTimer := time.NewTimer(5 * time.Second)
	select {
	case <-closed:
		serviceTimer.Stop()
	case <-serviceTimer.C:
		logman.Warn("service shutdown grace period expired")
		app.lifecycleCancel()
		app.cancelServiceRequests()
		cleanupTimer := time.NewTimer(time.Second)
		select {
		case <-closed:
			cleanupTimer.Stop()
		case <-cleanupTimer.C:
		}
	}

	app.lifecycleCancel()
	app.cancelServiceRequests()
	notifyCtx, notifyCancel := context.WithTimeout(context.Background(), time.Second)
	defer notifyCancel()
	if !notify.Shutdown(notifyCtx) {
		logman.Warn("notification shutdown grace period expired")
	}
}

// reload probes optional backends before interrupting requests. Storage is rechecked at publication.
func (app *App) reload(ctx context.Context, force bool) {
	candidate, err := config.PreviewStored(force)
	for ctx.Err() == nil {
		if err != nil {
			logman.Error("config reload rejected, keeping previous runtime", "error", err)
			return
		}
		if candidate == nil {
			return
		}
		g := prepareServices(ctx, candidate)
		if ctx.Err() != nil {
			g.cancel()
			g.closeDocker()
			return
		}
		candidate, err = app.installServices(g, force)
		if candidate != nil && err == nil {
			continue // A different endpoint was saved during probing; prepare it outside the request lock.
		}
		if err != nil {
			logman.Error("config reload rejected, keeping previous runtime", "error", err)
		}
		return
	}
}

// installServices returns the newest candidate if it needs different prepared clients.
func (app *App) installServices(g *serviceGeneration, force bool) (*config.Snapshot, error) {
	candidate, prepared, err := config.ReservePrepared(force, g.matchesProbedConfig)
	if prepared == nil {
		g.cancel()
		g.closeDocker()
		return candidate, err
	}

	app.cancelServiceRequests()
	app.servicesMu.Lock()
	defer app.servicesMu.Unlock()
	defer app.resetRequestContext()
	var installErr error
	defer func() { prepared.Release(installErr) }()
	candidate, matches, err := prepared.Recheck(force)
	if !matches {
		g.cancel()
		g.closeDocker()
		return candidate, err
	}
	if app.nodes != nil {
		if installErr = app.nodes.ApplyRoot(candidate.Server.RootDirectory); installErr != nil {
			g.cancel()
			g.closeDocker()
			return nil, installErr
		}
	}
	prepared.Publish()
	g.cancel()
	g.ctx, g.cancel = context.WithCancel(app.lifecycleCtx)
	g.cfg = candidate
	app.wsConfig.AllowedOrigins = slices.Clone(candidate.Server.AllowedOrigins)
	previous := app.serviceGeneration
	app.retireServices(previous)
	app.serviceGeneration = g
	app.startServices(previous)
	logman.Info("reload complete")
	return nil, nil
}

func (app *App) retireServices(g *serviceGeneration) {
	cronDone := g.closeServices()
	app.cleanupWG.Go(func() {
		<-cronDone
		g.closeDocker()
	})
}
