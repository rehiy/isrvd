package overview

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/request"
	"github.com/rehiy/libgo/upgrade"

	"isrvd/server/config"
)

// 本文件管理站点类型、版本展示与缓存。发布源查询见 release.go，升级执行见 upgrade.go。

const (
	// countryCodeURL 国家代码探测服务，与 scripts 下的安装脚本保持一致
	countryCodeURL = "https://ipip.rehi.org/country_code"

	// updaterImageCN 中国大陆使用的 docker-updater 镜像（CNB 镜像源）
	updaterImageCN = "docker.cnb.cool/rehiy/docker-updater:latest"
	// updaterImageGlobal 默认（海外）使用的 docker-updater 镜像
	updaterImageGlobal = "rehiy/docker-updater:latest"
)

// VersionInfo 版本信息
type VersionInfo struct {
	Current      string `json:"current"`           // 当前版本号
	Latest       string `json:"latest"`            // 最新版本号
	Release      string `json:"release,omitempty"` // 最新版本发布页 URL
	HasUpdate    bool   `json:"hasUpdate"`         // 是否有可用更新
	UpdaterImage string `json:"updaterImage"`      // 推荐的 docker-updater 镜像（按国家代码自动选择）
}

var (
	versionCacheMu sync.Mutex
	cachedVersion  upgrade.UpdateInfo
	cacheTime      time.Time
	cacheDuration  = 5 * time.Minute
)

var (
	countryCacheMu       sync.Mutex
	cachedChina          bool
	countryCacheTime     time.Time // 零值表示尚未探测成功
	countryCacheDuration = 6 * time.Hour
)

// CheckVersion 返回本机版本和当前平台可用的发布信息。
func (s *Service) CheckVersion(ctx context.Context) *VersionInfo {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	china := inChina(ctx)
	release, err := latestUpdate(ctx, china)
	if err != nil && ctx.Err() == nil {
		logman.Warn("version check failed", "error", err)
	}
	info := VersionInfo{
		Current:      config.Version,
		Latest:       release.Version,
		Release:      release.Release,
		HasUpdate:    err == nil && release.Package != "",
		UpdaterImage: updaterImageGlobal,
	}
	if china {
		info.UpdaterImage = updaterImageCN
	}
	return &info
}

// ─── 辅助函数 ───

// latestUpdate 缓存已核对的版本和固定标签下载地址。过期后重新查询，查询失败不复用旧下载地址。
func latestUpdate(ctx context.Context, china bool) (upgrade.UpdateInfo, error) {
	versionCacheMu.Lock()
	defer versionCacheMu.Unlock()

	if cachedVersion.Version != "" && time.Since(cacheTime) < cacheDuration {
		return cachedVersion, nil
	}
	info, err := lookupUpdate(ctx, china)
	if err != nil {
		return upgrade.UpdateInfo{}, err
	}
	cachedVersion, cacheTime = info, time.Now()
	return info, nil
}

// inChina 由本机出口 IP 的国家代码判定是否位于中国大陆，带内存缓存。
// 升级下载源与 docker-updater 镜像都据此选择；探测失败时按海外处理。
func inChina(ctx context.Context) bool {
	countryCacheMu.Lock()
	defer countryCacheMu.Unlock()

	if !countryCacheTime.IsZero() && time.Since(countryCacheTime) < countryCacheDuration {
		return cachedChina
	}

	client := request.Client{Method: http.MethodGet, Url: countryCodeURL, Headers: request.Header{"User-Agent": "isrvd"}, Timeout: 8 * time.Second}
	code, err := client.RequestContext(ctx)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		logman.Warn("country code detect failed", "error", err)
	}

	cachedChina = err == nil && strings.EqualFold(strings.TrimSpace(string(code)), "CN")
	countryCacheTime = time.Now()
	return cachedChina
}
