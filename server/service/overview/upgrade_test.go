package overview

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rehiy/libgo/upgrade"

	"isrvd/server/config"
)

type overviewTransport struct {
	mu        sync.Mutex
	country   string
	checkBody string
	pkgStatus int
	pkgBody   []byte
	checks    int
	downloads int
}

func (f *overviewTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var status int
	var body []byte
	switch {
	case req.URL.String() == countryCodeURL:
		status, body = http.StatusOK, []byte(f.country)
	case req.Method == http.MethodHead:
		// 这些用例验证原升级服务和下载处理。直连发布源另有独立测试。
		status = http.StatusForbidden
	case strings.Contains(req.URL.String(), "isrvd.rehiy.com/update/"):
		f.checks++
		status, body = http.StatusOK, []byte(f.checkBody)
	default:
		f.downloads++
		status, body = f.pkgStatus, f.pkgBody
	}
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status),
		Header: http.Header{"Content-Type": []string{"application/octet-stream"}},
		Body:   io.NopCloser(bytes.NewReader(body)), Request: req,
	}, nil
}

func installOverviewTransport(t *testing.T, country, checkBody string, status int, pkg []byte) *overviewTransport {
	t.Helper()
	resetOverviewCaches()
	t.Cleanup(resetOverviewCaches)
	f := &overviewTransport{country: country, checkBody: checkBody, pkgStatus: status, pkgBody: pkg}
	previous := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = previous })
	return f
}

func resetOverviewCaches() {
	versionCacheMu.Lock()
	cachedVersion, cacheTime = upgrade.UpdateInfo{}, time.Time{}
	versionCacheMu.Unlock()
	countryCacheMu.Lock()
	cachedChina, countryCacheTime = false, time.Time{}
	countryCacheMu.Unlock()
}

func updateCheckBody(packageURL string) string {
	data, _ := json.Marshal(map[string]string{
		"version": "9.9.9", "release": "https://example.invalid/release", "package": packageURL,
	})
	return string(data)
}

func testTarGZ(t *testing.T, entries map[string]string, dirEntries ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range dirEntries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0755}); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCheckVersionAndChinaCache(t *testing.T) {
	f := installOverviewTransport(t, "US", updateCheckBody("https://pkg.example.invalid/bundle.tar.gz"), http.StatusOK, nil)
	info := NewService().CheckVersion(context.Background())
	if info.Current != config.Version || info.Latest != "9.9.9" || !info.HasUpdate || info.Release != "https://example.invalid/release" || info.UpdaterImage != updaterImageGlobal {
		t.Fatalf("CheckVersion = %+v", info)
	}
	if f.checks != 1 {
		t.Fatalf("version check requests = %d", f.checks)
	}
	if again := NewService().CheckVersion(context.Background()); again.Latest != "9.9.9" || f.checks != 1 {
		t.Fatalf("cache miss: %+v, checks %d", again, f.checks)
	}
	versionCacheMu.Lock()
	cacheTime = time.Now().Add(-2 * cacheDuration)
	versionCacheMu.Unlock()
	countryCacheMu.Lock()
	cachedChina, countryCacheTime = true, time.Now()
	countryCacheMu.Unlock()
	if cn := NewService().CheckVersion(context.Background()); cn.UpdaterImage != updaterImageCN || f.checks != 2 {
		t.Fatalf("CN image = %+v, checks %d", cn, f.checks)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if got := NewService().CheckVersion(cancelled); got.Latest != "9.9.9" {
		t.Fatalf("CheckVersion with canceled context = %+v", got)
	}
	resetOverviewCaches()
	if inChina(cancelled) {
		t.Fatal("inChina with canceled context must be false")
	}
	resetOverviewCaches()
	f.mu.Lock()
	f.country = "cn\n"
	f.mu.Unlock()
	if !inChina(context.Background()) {
		t.Fatal("CN country code was not recognized")
	}
	if !inChina(context.Background()) {
		t.Fatal("second inChina call should use the cached CN result")
	}
	resetOverviewCaches()
	f.mu.Lock()
	f.checkBody = `{"version":"8.8.8"}`
	f.mu.Unlock()
	if got := NewService().CheckVersion(t.Context()); got.Latest != "8.8.8" || got.HasUpdate {
		t.Fatalf("no-update check = %+v", got)
	}
	resetOverviewCaches()
	f.mu.Lock()
	f.checkBody = `not-json`
	f.mu.Unlock()
	if got := NewService().CheckVersion(t.Context()); got.Latest != "" {
		t.Fatalf("invalid check response = %+v", got)
	}
}

func TestApplySelfUpgradeDownloadBranches(t *testing.T) {
	dir := t.TempDir()
	previousExecutable := executablePath
	executablePath = filepath.Join(dir, "isrvd-test-binary")
	t.Cleanup(func() { executablePath = previousExecutable })
	if err := os.WriteFile(executablePath, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	binaryName := "isrvd-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	pkg := testTarGZ(t, map[string]string{"release/" + binaryName: "new binary"}, "release/")
	f := installOverviewTransport(t, "US", updateCheckBody("https://pkg.example.invalid/bundle.tar.gz"), http.StatusOK, pkg)
	staged := filepath.Join(dir, "staged")
	if err := applySelfUpgrade(context.Background(), staged); err != nil {
		t.Fatalf("applySelfUpgrade: %v", err)
	}
	if data, err := os.ReadFile(staged); err != nil || string(data) != "new binary" {
		t.Fatalf("staged binary = %q, %v", data, err)
	}
	if f.downloads != 1 {
		t.Fatalf("download requests = %d", f.downloads)
	}
	for _, tt := range []struct {
		name   string
		status int
		pkg    []byte
		want   string
	}{
		{"http error", http.StatusForbidden, nil, "download returned HTTP 403"},
		{"missing gzip trailer", http.StatusOK, pkg[:len(pkg)-8], "EOF"},
		{"empty binary", http.StatusOK, testTarGZ(t, map[string]string{binaryName: ""}), "empty binary"},
		{"invalid gzip", http.StatusOK, []byte("not-gzip"), "EOF"},
		{"archive without binary", http.StatusOK, testTarGZ(t, map[string]string{"other": "x"}), "not found"},
		{"directory entry skipped", http.StatusOK, testTarGZ(t, nil, binaryName), "not found"},
		{"truncated tar", http.StatusOK, func() []byte {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			_, _ = gz.Write([]byte("short tar"))
			_ = gz.Close()
			return buf.Bytes()
		}(), "EOF"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_ = os.Remove(staged)
			f.mu.Lock()
			f.pkgStatus, f.pkgBody = tt.status, tt.pkg
			f.mu.Unlock()
			err := applySelfUpgrade(context.Background(), staged)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("applySelfUpgrade = %v, want %q", err, tt.want)
			}
		})
	}
	missing := executablePath
	executablePath = filepath.Join(dir, "missing-binary")
	if err := applySelfUpgrade(context.Background(), staged); err == nil {
		t.Fatal("missing executable accepted")
	}
	executablePath = missing
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := applySelfUpgrade(cancelled, staged); err == nil {
		t.Fatal("canceled upgrade accepted")
	}
}

func TestUpgradeUsesCheckedRelease(t *testing.T) {
	resetOverviewCaches()
	t.Cleanup(resetOverviewCaches)
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	const tag = "v9.9.9"
	name := "isrvd-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	pkg := testTarGZ(t, map[string]string{name: "new binary"})
	var requests []string
	http.DefaultTransport = releaseTransport(func(req *http.Request) (*http.Response, error) {
		key := req.Method + " " + req.URL.String()
		requests = append(requests, key)
		res := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody, Request: req}
		switch key {
		case "GET " + countryCodeURL:
			res.Body = io.NopCloser(strings.NewReader("SG"))
		case "HEAD " + githubReleases + "/latest":
			res.StatusCode = http.StatusFound
			res.Header.Set("Location", githubReleases+"/tag/"+tag)
		case "HEAD " + packageURL(githubReleases, tag):
			res.Header.Set("Content-Type", "application/octet-stream")
		case "GET " + packageURL(githubReleases, tag):
			res.StatusCode = http.StatusForbidden
		case "GET " + packageURL(cnbReleases, tag):
			res.StatusCode = http.StatusFound
			res.Header.Set("Location", "https://asset.cnb.cool/package")
		case "GET https://asset.cnb.cool/package":
			res.Body = io.NopCloser(bytes.NewReader(pkg))
		default:
			t.Fatalf("unexpected request %s", key)
		}
		return res, nil
	})
	if v := NewService().CheckVersion(t.Context()); !v.HasUpdate || v.Latest != tag {
		t.Fatalf("check = %+v", v)
	}
	staged := filepath.Join(t.TempDir(), "staged")
	if err := applySelfUpgrade(t.Context(), staged); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(staged); err != nil || string(data) != "new binary" || len(requests) != 6 {
		t.Fatalf("binary = %q, err = %v, requests = %v", data, err, requests)
	}
}

func TestUpgradeChecksum(t *testing.T) {
	name := "isrvd-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	pkg := testTarGZ(t, map[string]string{name: "verified"})
	sum := sha256.Sum256([]byte("verified"))
	for _, checksum := range []string{"bad", strings.Repeat("0", 64), hex.EncodeToString(sum[:])} {
		t.Run(checksum[:3], func(t *testing.T) {
			body, _ := json.Marshal(upgrade.UpdateInfo{Version: "v9.9.9", Package: packageURL(githubReleases, "v9.9.9"), Checksum: checksum})
			f := installOverviewTransport(t, "US", string(body), http.StatusOK, pkg)
			staged := filepath.Join(t.TempDir(), "staged")
			err := applySelfUpgrade(t.Context(), staged)
			if checksum == hex.EncodeToString(sum[:]) {
				if err != nil {
					t.Fatal(err)
				}
			} else if _, statErr := os.Stat(staged); err == nil || !errors.Is(statErr, os.ErrNotExist) || f.downloads > 1 {
				t.Fatalf("invalid checksum: err = %v, staged = %v, downloads = %d", err, statErr, f.downloads)
			}
		})
	}
}

func TestSelfUpgradeLifecycleAndBackupCleanup(t *testing.T) {
	dir := t.TempDir()
	previousExecutable := executablePath
	executablePath = filepath.Join(dir, "isrvd-test-binary")
	t.Cleanup(func() {
		executablePath = previousExecutable
		selfUpgrade.Lock()
		selfUpgrade.stopped = false
		selfUpgrade.cancel = nil
		selfUpgrade.Unlock()
	})
	if err := os.WriteFile(executablePath, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	installOverviewTransport(t, "US", `{"version":"9.9.9"}`, http.StatusOK, nil)
	backup := executablePath + upgradeBackupSuffix
	if err := os.WriteFile(backup, []byte("backup"), 0600); err != nil {
		t.Fatal(err)
	}
	ConfirmSelfUpgrade()
	if _, err := os.Stat(backup); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup was not removed: %v", err)
	}
	ConfirmSelfUpgrade()
	if err := NewService().SelfUpgradeStart(); err != nil {
		t.Fatalf("SelfUpgradeStart: %v", err)
	}
	selfUpgrade.Lock()
	running := selfUpgrade.cancel != nil
	selfUpgrade.Unlock()
	if !running {
		t.Fatal("upgrade task was not registered")
	}
	if err := NewService().SelfUpgradeStart(); err != nil {
		t.Fatalf("duplicate start = %v", err)
	}
	SelfUpgradeStop()
	if err := NewService().SelfUpgradeStart(); !errors.Is(err, context.Canceled) {
		t.Fatalf("start after stop = %v", err)
	}
	selfUpgrade.Lock()
	selfUpgrade.stopped = false
	selfUpgrade.Unlock()
	executablePath = ""
	if err := NewService().SelfUpgradeStart(); err == nil || err.Error() != "获取可执行文件路径失败" {
		t.Fatalf("missing executable path = %v", err)
	}
	ConfirmSelfUpgrade()
}

func TestSelfUpgradeStartFullBackgroundFlow(t *testing.T) {
	dir := t.TempDir()
	previousExecutable := executablePath
	executablePath = filepath.Join(dir, "isrvd-test-binary")
	t.Cleanup(func() {
		executablePath = previousExecutable
		selfUpgrade.Lock()
		selfUpgrade.stopped = false
		selfUpgrade.cancel = nil
		selfUpgrade.Unlock()
	})
	if err := os.WriteFile(executablePath, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	binaryName := "isrvd-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	pkg := testTarGZ(t, map[string]string{binaryName: "new binary"})
	installOverviewTransport(t, "US", updateCheckBody("https://pkg.example.invalid/bundle.tar.gz"), http.StatusOK, pkg)
	if err := NewService().SelfUpgradeStart(); err != nil {
		t.Fatalf("SelfUpgradeStart: %v", err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		selfUpgrade.Lock()
		idle := selfUpgrade.cancel == nil
		selfUpgrade.Unlock()
		if idle {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	SelfUpgradeStop()
	ConfirmSelfUpgrade()
	if _, err := os.Stat(executablePath + upgradeBackupSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup was not cleaned: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".isrvd-upgrade-") {
			t.Fatalf("staging directory was not removed: %s", entry.Name())
		}
	}
}
