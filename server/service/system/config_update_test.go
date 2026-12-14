package system

import (
	"os"
	"path/filepath"
	"testing"

	"isrvd/server/config"
)

// TestConfigUpdateWithFileStore 用临时文件配置存储驱动 ConfigUpdate 的持久化分支。
func TestConfigUpdateWithFileStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ISRVD_CONFIG", "file://"+filepath.Join(dir, "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatalf("config.Init = %v", err)
	}
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })

	stale := "stale-revision"
	if _, err := ConfigUpdate(t.Context(), ConfigPatch{BaseRevision: &stale}); err == nil {
		t.Fatal("stale revision accepted")
	}

	// 一次携带全部分区的提交，覆盖密钥保留、脱敏还原、TLS 合并与重载信号；
	// 不重复提交，避免与 Init 启动的异步重载监听竞态。
	empty := ""
	serverCfg := *config.Current().Server
	apisixCfg := config.ApisixConfig{AdminURL: "https://apisix.test", MetricsURL: redactedMetricsURL}
	dockerCfg := config.DockerConfig{Host: "unix:///var/run/docker.sock"}
	links := []*config.LinkConfig{{Label: "Example", URL: "https://example.test"}}
	revision, err := ConfigUpdate(t.Context(), ConfigPatch{
		BaseRevision: &empty,
		Server:       &serverCfg,
		Password:     config.Current().Password,
		Passkey:      config.Current().Passkey,
		OIDC:         config.Current().OIDC,
		THA:          config.Current().THA,
		Copilot:      config.Current().Copilot,
		Notify:       config.Current().Notify,
		Apisix:       &apisixCfg,
		Caddy:        config.Current().Caddy,
		Docker:       &dockerCfg,
		Monitor:      config.Current().Monitor,
		Metrics:      config.Current().Metrics,
		Marketplace:  config.Current().Marketplace,
		Links:        links,
	})
	if err != nil {
		t.Fatalf("ConfigUpdate = %v", err)
	}
	if revision == "" {
		t.Fatal("empty revision returned")
	}
	if _, err := os.Stat(filepath.Join(dir, "config.yml")); err != nil {
		t.Fatalf("config file was not persisted: %v", err)
	}
	stored, err := ConfigStored(t.Context())
	if err != nil || stored == nil || stored.Config == nil {
		t.Fatalf("ConfigStored = %+v (%v)", stored, err)
	}
	if stored.Config.Apisix == nil || stored.Config.Apisix.AdminURL != "https://apisix.test" || len(stored.Config.Links) != 1 {
		t.Fatalf("stored view = %+v", stored.Config)
	}
}
