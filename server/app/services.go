package app

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/logman"

	"isrvd/public"
	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/apisix"
	"isrvd/server/service/caddy"
	"isrvd/server/service/compose"
	"isrvd/server/service/copilot"
	"isrvd/server/service/cron"
	"isrvd/server/service/docker"
	"isrvd/server/service/filer"
	"isrvd/server/service/metrics"
	"isrvd/server/service/monitor"
	"isrvd/server/service/notify"
	"isrvd/server/service/overview"
	"isrvd/server/service/shell"
	"isrvd/server/service/swarm"
	"isrvd/server/service/system"
	"isrvd/server/service/webssh"
)

// serviceGeneration owns the resources and immutable settings installed together at startup or reload.
type serviceGeneration struct {
	cfg              *config.Snapshot
	ctx              context.Context
	cancel           context.CancelFunc
	availability     atomic.Pointer[availableServices]
	monitorCollector *monitor.Collector
	apisixMonitor    *monitor.ApisixMonitor
	caddyMonitor     *monitor.CaddyMonitor
	faultWatcher     *notify.FaultWatcher
	hostAlerts       *notify.HostAlerts
	overviewSvc      *overview.Service
	configSvc        *system.ConfigService
	auditSvc         *system.AuditService
	accountSvc       *account.Service
	filerSvc         *filer.Service
	dockerSvc        *docker.Service
	swarmSvc         *swarm.Service
	swarmMonitor     *monitor.SwarmResourceMonitor
	composeSvc       *compose.Service
	cronSvc          *cron.Service
	copilotSvc       *copilot.Service
	shellSvc         *shell.Service
	websshSvc        *webssh.Service
}

// availableServices is cloned before publishing changes; only the lifecycle loop writes it.
type availableServices struct {
	apisixSvc  *apisix.Service
	caddySvc   *caddy.Service
	metricsSvc *metrics.Service
	probes     map[string]func(context.Context) bool
}

const serviceProbeTimeout = 5 * time.Second

// prepareServices probes independent clients before stopping the old generation or blocking requests.
func prepareServices(parent context.Context, cfg *config.Snapshot) *serviceGeneration {
	g := &serviceGeneration{cfg: cfg}
	g.ctx, g.cancel = context.WithCancel(parent)
	available := &availableServices{probes: map[string]func(context.Context) bool{}}
	var err error
	if g.dockerSvc, err = docker.NewService(cfg.Docker); err != nil {
		logman.Warn("Docker service unavailable", "error", err)
	} else {
		available.markReady("docker", g.dockerSvc.CheckAvailability)
	}
	g.probeServices(available)
	g.availability.Store(available)
	return g
}

// matchesProbedConfig only compares the settings read by prepareServices.
func (g *serviceGeneration) matchesProbedConfig(cfg *config.Snapshot) bool {
	return reflect.DeepEqual(g.cfg.Docker, cfg.Docker) && reflect.DeepEqual(g.cfg.Apisix, cfg.Apisix) && reflect.DeepEqual(g.cfg.Caddy, cfg.Caddy)
}

func (app *App) startServices(previous *serviceGeneration) {
	g := app.serviceGeneration
	available := g.availability.Load()
	g.overviewSvc = overview.NewService()
	var validateRoot func(string) error
	if app.nodeStorage != nil {
		validateRoot = app.nodeStorage.ValidateRoot
	}
	g.configSvc = system.NewConfigService(validateRoot)
	g.auditSvc = system.NewAuditService()
	g.accountSvc = account.NewService()
	g.filerSvc = filer.NewService()
	g.shellSvc = shell.NewService()
	g.copilotSvc = copilot.NewService()
	if spec, err := public.Efs.ReadFile("openapi/data.json"); err != nil {
		logman.Warn("copilot catalog unavailable", "error", err)
	} else if err := g.copilotSvc.LoadOpenAPI(spec); err != nil {
		logman.Warn("copilot catalog invalid", "error", err)
	}

	var err error
	if g.websshSvc, err = webssh.NewService(); err != nil {
		logman.Warn("WebSSH service unavailable", "error", err)
	} else {
		available.markReady("ssh", nil)
	}
	if config.IsCenter() {
		available.markReady("node", func(context.Context) bool { return true })
	}

	dockerRaw := g.dockerSvc.Raw()
	if g.composeSvc, err = compose.NewService(dockerRaw, g.swarmSvc.Raw(), http.DefaultClient); err != nil {
		logman.Warn("Compose service unavailable", "error", err)
	} else {
		available.markReady("compose", g.composeSvc.CheckAvailability)
	}
	cfg := g.cfg
	g.cronSvc = cron.NewService(app.lifecycleCtx, cfg, dockerRaw, app.cronRuntime)
	var previousHostAlerts *notify.HostAlerts
	if previous != nil {
		previousHostAlerts = previous.hostAlerts
	}
	g.hostAlerts = notify.NewHostAlerts(cfg.Notify, previousHostAlerts)
	monitorDir := filepath.Join(cfg.Server.RootDirectory, "monitor")
	g.monitorCollector = monitor.NewCollectorWithConfig(cfg, dockerRaw, func(cpu, memory, disk float64) {
		g.hostAlerts.Check(&notify.HostUsage{CPUPercent: cpu, MemoryPercent: memory, DiskPercent: disk})
	})
	g.swarmMonitor = monitor.NewSwarmResourceMonitor(dockerRaw, g.monitorCollector)
	g.apisixMonitor = monitor.NewApisixMonitor(monitorDir, apisix.MetricsURL(cfg.Apisix), cfg.Monitor.Interval)
	g.caddyMonitor = monitor.NewCaddyMonitor(monitorDir, caddy.MetricsURL(cfg.Caddy), cfg.Monitor.Interval)
	available.metricsSvc = g.newMetricsService()
	g.availability.Store(available)

	sources := notify.FaultSources{
		DockerKey: cfg.Docker.Host, CaddyKey: cfg.Caddy.AdminURL, ApisixKey: cfg.Apisix.AdminURL,
		Gateways: g.faultGateways,
	}
	if dockerRaw != nil {
		sources.Docker = dockerRaw
	}
	var previousWatcher *notify.FaultWatcher
	if previous != nil {
		previousWatcher = previous.faultWatcher
	}
	g.faultWatcher = notify.NewFaultWatcher(cfg.Notify, sources, previousWatcher)
	g.faultWatcher.Start(g.ctx)
	g.monitorCollector.Start(g.ctx)
	g.apisixMonitor.Start(g.ctx)
	g.caddyMonitor.Start(g.ctx)
}

func (g *serviceGeneration) newMetricsService() *metrics.Service {
	service := metrics.NewService(g.dockerSvc.Raw() != nil, g.monitorCollector.LocalCollectionStatus)
	if u := apisix.MetricsURL(g.cfg.Apisix); u != "" {
		service.AddDynamicGateway(metrics.GatewayApisix, u, apisix.ScrapeMetrics, func() func(context.Context) (bool, error) {
			if svc := g.availability.Load().apisixSvc; svc != nil {
				return svc.MetricsStatus
			}
			return nil
		})
	}
	if u := caddy.MetricsURL(g.cfg.Caddy); u != "" {
		service.AddDynamicGateway(metrics.GatewayCaddy, u, caddy.ScrapeMetrics, func() func(context.Context) (bool, error) {
			if svc := g.availability.Load().caddySvc; svc != nil {
				return svc.MetricsStatus
			}
			return nil
		})
	}
	return service
}

func (g *serviceGeneration) faultGateways() (caddySource notify.CaddyFaultSource, apisixSource notify.ApisixFaultSource) {
	available := g.availability.Load()
	if available.caddySvc != nil {
		caddySource = caddyCertSource{available.caddySvc}
	}
	if available.apisixSvc != nil {
		apisixSource = available.apisixSvc
	}
	return
}

func (g *serviceGeneration) probeServices(available *availableServices) {
	ctx, cancel := context.WithTimeout(g.ctx, serviceProbeTimeout)
	defer cancel()

	var wg sync.WaitGroup
	var apisixErr, caddyErr, swarmErr error
	wg.Go(func() { available.apisixSvc, apisixErr = apisix.NewServiceWithConfig(ctx, g.cfg.Apisix) })
	wg.Go(func() { available.caddySvc, caddyErr = caddy.NewServiceWithConfig(ctx, g.cfg.Caddy) })
	if raw := g.dockerSvc.Raw(); raw != nil {
		wg.Go(func() { g.swarmSvc, swarmErr = swarm.NewService(ctx, raw) })
	}
	wg.Wait()

	if apisixErr != nil {
		logman.Warn("Apisix service unavailable", "error", apisixErr)
	} else {
		available.markReady("apisix", available.apisixSvc.CheckAvailability)
	}
	if caddyErr != nil {
		logman.Warn("Caddy service unavailable", "error", caddyErr)
	} else {
		available.markReady("caddy", available.caddySvc.CheckAvailability)
	}
	if swarmErr != nil {
		logman.Warn("Swarm service unavailable", "error", swarmErr)
	} else if g.swarmSvc != nil {
		available.markReady("swarm", g.swarmSvc.CheckAvailability)
	}
}

// retryGateways publishes recovered clients without rebuilding metrics or interrupting fault polling.
func (g *serviceGeneration) retryGateways(ctx context.Context) {
	current := g.availability.Load()
	wantApisix := current.apisixSvc == nil && g.cfg.Apisix.AdminURL != ""
	wantCaddy := current.caddySvc == nil && g.cfg.Caddy.AdminURL != ""
	if !wantApisix && !wantCaddy {
		return
	}
	probeCtx, cancel := context.WithTimeout(ctx, serviceProbeTimeout)
	defer cancel()
	var apisixSvc *apisix.Service
	var caddySvc *caddy.Service
	var wg sync.WaitGroup
	if wantApisix {
		wg.Go(func() { apisixSvc, _ = apisix.NewServiceWithConfig(probeCtx, g.cfg.Apisix) })
	}
	if wantCaddy {
		wg.Go(func() { caddySvc, _ = caddy.NewServiceWithConfig(probeCtx, g.cfg.Caddy) })
	}
	wg.Wait()
	if ctx.Err() != nil || apisixSvc == nil && caddySvc == nil {
		return
	}
	available := *current
	available.probes = maps.Clone(current.probes)
	if apisixSvc != nil {
		available.apisixSvc = apisixSvc
		available.markReady("apisix", apisixSvc.CheckAvailability)
	}
	if caddySvc != nil {
		available.caddySvc = caddySvc
		available.markReady("caddy", caddySvc.CheckAvailability)
	}
	g.availability.Store(&available)
	g.faultWatcher.Wake()
}

// closeServices stops generation-owned workers. Previously accepted Cron jobs may still hold the Docker client.
func (g *serviceGeneration) closeServices() <-chan struct{} {
	g.cancel()
	closed := make(chan struct{})
	close(closed)
	var cronDone <-chan struct{} = closed
	if g.cronSvc != nil {
		cronDone = g.cronSvc.Close()
	}
	if g.monitorCollector != nil {
		g.monitorCollector.Stop()
	}
	if g.apisixMonitor != nil {
		g.apisixMonitor.Stop()
	}
	if g.caddyMonitor != nil {
		g.caddyMonitor.Stop()
	}
	if g.faultWatcher != nil {
		g.faultWatcher.Stop()
	}
	if g.accountSvc != nil {
		g.accountSvc.Close()
	}
	if g.auditSvc != nil {
		if err := g.auditSvc.Close(); err != nil {
			logman.Warn("close audit service failed", "error", err)
		}
	}
	return cronDone
}

func (g *serviceGeneration) closeDocker() {
	if dockerRaw := g.dockerSvc.Raw(); dockerRaw != nil {
		if err := dockerRaw.Close(); err != nil {
			logman.Warn("close Docker service failed", "error", err)
		}
	}
}

// serviceAvailableMiddleware 根据路由的可用性依赖动态检查服务，不可用返回 503。
// 匿名/登录即可访问的路由不因可选后端（如未配置 LLM）而拒绝。
func (app *App) serviceAvailableMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		route, ok := lookupRoute(app.routeIndex, c)
		module := route.AvailabilityModule
		if module == "" {
			module = route.Module
		}
		if !ok || route.Access == AccessAnon || route.Access == AccessAuth || app.isServiceAvailable(module) {
			c.Next()
			return
		}
		c.Abort()
		respondError(c, http.StatusServiceUnavailable,
			fmt.Sprintf(translateResponse(c, "%s服务不可用"), translateResponse(c, route.Label)))
	}
}

// optionalModules 依赖外部服务、初始化失败时整体不可用的模块。
var optionalModules = map[string]bool{"ssh": true, "node": true, "apisix": true, "caddy": true, "docker": true, "swarm": true, "compose": true}

func (available *availableServices) markReady(module string, probe func(context.Context) bool) {
	if !optionalModules[module] {
		logman.Warn("module not declared in optionalModules", "module", module)
	}
	available.probes[module] = probe
}

func (g *serviceGeneration) isServiceAvailable(module string) bool {
	if module == "copilot" {
		return g.cfg.Copilot.BaseURL != ""
	}
	if !optionalModules[module] {
		return true
	}
	_, ready := g.availability.Load().probes[module]
	return ready
}

// caddyCertSource 将 Caddy 服务的证书列表适配为告警层所需的精简结构。
type caddyCertSource struct{ svc *caddy.Service }

func (s caddyCertSource) CertList(ctx context.Context) ([]notify.CaddyCert, bool, error) {
	list, complete, err := s.svc.CertListForAlerts(ctx)
	if err != nil {
		return nil, false, err
	}
	certs := make([]notify.CaddyCert, 0, len(list))
	for _, c := range list {
		certs = append(certs, notify.CaddyCert{
			Key: c.Key, AlertKey: c.AlertKey, Subject: c.Subject, NotAfter: c.NotAfter,
		})
	}
	return certs, complete, nil
}
