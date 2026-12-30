package overview

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rehiy/libgo/request"
	"github.com/rehiy/libgo/upgrade"

	"isrvd/server/config"
)

const (
	githubReleases = "https://github.com/rehiy/isrvd/releases"
	cnbReleases    = "https://cnb.cool/rehiy/isrvd/-/releases"
	upgradeServer  = "https://isrvd.rehiy.com/update/"
	sourceTimeout  = 6 * time.Second
)

// 下载附件需要跟随平台的 CDN 重定向，禁止降级到明文 HTTP。
var packageClient = http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) >= 10 {
		return errors.New("invalid package redirect")
	}
	return nil
}}

// lookupUpdate 直接查询公开发布页，避免依赖平台 API 的凭据和匿名配额。
// 各源独立限时，给下一来源和原升级服务留出时间。
func lookupUpdate(ctx context.Context, china bool) (upgrade.UpdateInfo, error) {
	sources := []string{githubReleases, cnbReleases}
	if china {
		slices.Reverse(sources)
	}
	var failures error
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return upgrade.UpdateInfo{}, err
		}
		probe, cancel := context.WithTimeout(ctx, sourceTimeout)
		info, err := checkRelease(probe, source)
		cancel()
		if err == nil {
			return info, nil
		}
		failures = errors.Join(failures, fmt.Errorf("%s: %w", source, err))
	}
	if err := ctx.Err(); err != nil {
		return upgrade.UpdateInfo{}, err
	}
	probe, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	info, err := checkUpgradeServer(probe, china)
	if err != nil {
		return upgrade.UpdateInfo{}, errors.Join(failures, fmt.Errorf("%s: %w", upgradeServer, err))
	}
	return info, nil
}

// checkUpgradeServer 在两个发布页都不可用时兼容原升级协议。
func checkUpgradeServer(ctx context.Context, china bool) (upgrade.UpdateInfo, error) {
	server := upgradeServer
	if china {
		server += "?area=cn"
	}
	info, err := upgrade.NewUpdaterContext(ctx, server, config.Version).Check()
	if err != nil && !errors.Is(err, upgrade.ErrNoUpdate) {
		// 原服务不支持当前平台时仍会给出发布版本，供前端显示「不支持」。
		if info == nil || info.Error == "" || info.Version == "" {
			return upgrade.UpdateInfo{}, err
		}
		info.Package = ""
	}
	order, err := compareRelease(info.Version, config.Version)
	if err != nil {
		return upgrade.UpdateInfo{}, err
	}
	if order <= 0 || !strings.HasPrefix(info.Package, "https://") {
		info.Package = ""
	}
	return *info, nil
}

// checkRelease 只读 latest 的首跳 Location，CNB 返回相对路径，GitHub 返回绝对地址。
// 缺少对应架构的附件时继续尝试另一来源，避免使用正在上传的发布包。
func checkRelease(ctx context.Context, source string) (upgrade.UpdateInfo, error) {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := (&request.Client{Method: http.MethodHead, Url: source + "/latest"}).DoContext(ctx, client)
	if err != nil {
		return upgrade.UpdateInfo{}, err
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusFound, http.StatusMovedPermanently, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return upgrade.UpdateInfo{}, fmt.Errorf("latest returned HTTP %d", res.StatusCode)
	}
	location, err := res.Location()
	if err != nil {
		return upgrade.UpdateInfo{}, err
	}
	tag, ok := strings.CutPrefix(location.String(), source+"/tag/")
	if !ok || !strings.HasPrefix(tag, "v") {
		return upgrade.UpdateInfo{}, errors.New("unexpected release location")
	}
	order, err := compareRelease(tag, config.Version)
	if err != nil {
		return upgrade.UpdateInfo{}, err
	}
	if order < 0 {
		return upgrade.UpdateInfo{}, errors.New("release source behind current version")
	}
	info := upgrade.UpdateInfo{Version: tag, Release: location.String()}
	if order == 0 {
		return info, nil
	}
	info.Package = packageURL(source, tag)
	res, err = (&request.Client{Method: http.MethodHead, Url: info.Package}).DoContext(ctx, &packageClient)
	if err != nil {
		return upgrade.UpdateInfo{}, err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		return upgrade.UpdateInfo{}, fmt.Errorf("archive unavailable: HTTP %d", res.StatusCode)
	}
	return info, nil
}

// ─── 辅助函数 ───

func packageURL(source, tag string) string {
	return source + "/download/" + tag + "/isrvd-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
}

// 发布流水线只生成 vX.Y.Z 稳定版。旧升级服务也可能省略 v。
func compareRelease(latest, current string) (int, error) {
	var versions [2][3]uint64
	for i, version := range []string{latest, current} {
		parts := strings.Split(strings.TrimPrefix(version, "v"), ".")
		if len(parts) != 3 {
			return 0, errors.New("invalid release version")
		}
		for j, part := range parts {
			n, err := strconv.ParseUint(part, 10, 64)
			if err != nil {
				return 0, errors.New("invalid release version")
			}
			versions[i][j] = n
		}
	}
	return slices.Compare(versions[0][:], versions[1][:]), nil
}
