package overview

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/request"
	"github.com/rehiy/libgo/upgrade"

	"isrvd/server/config"
)

// 本文件负责二进制自升级：后台任务的生命周期与发布包（tar.gz）解包。
// 与版本展示共用发布信息，校验、提交暂存文件和重启复用 libgo。

// executablePath 启动时记录，避免升级替换后 /proc/self/exe 失效
var executablePath, _ = os.Executable()

// selfUpgrade 跨配置重载保留（Service 会随重载重建）：同一时间只有一个升级任务；
// 服务关闭后拒绝新的升级与重启，并等待进行中的任务结束，确保不打断文件替换。
var selfUpgrade struct {
	sync.Mutex
	stopped bool
	cancel  context.CancelFunc // 非 nil 表示有任务在执行
	wg      sync.WaitGroup
}

// SelfUpgradeStart 在后台升级并重启，重复请求不再启动第二次升级。
func (s *Service) SelfUpgradeStart() error {
	selfUpgrade.Lock()
	defer selfUpgrade.Unlock()
	if selfUpgrade.stopped {
		return context.Canceled
	}
	if selfUpgrade.cancel != nil {
		return nil
	}
	if executablePath == "" {
		return errors.New("获取可执行文件路径失败")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 270*time.Second)
	selfUpgrade.cancel = cancel
	selfUpgrade.wg.Go(func() {
		defer func() {
			cancel()
			selfUpgrade.Lock()
			selfUpgrade.cancel = nil
			selfUpgrade.Unlock()
		}()

		logger := logman.Named("upgrade")
		dir, err := os.MkdirTemp(filepath.Dir(executablePath), ".isrvd-upgrade-")
		if err != nil {
			logger.Error("upgrade staging failed", "error", err)
			return
		}
		defer os.RemoveAll(dir)
		staged := filepath.Join(dir, filepath.Base(executablePath))
		if err := applySelfUpgrade(ctx, staged); err != nil {
			if errors.Is(err, upgrade.ErrNoUpdate) {
				logger.Info("no update available")
			} else {
				logger.Error("upgrade failed", "error", err)
			}
			return
		}
		timer := time.NewTimer(500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		selfUpgrade.Lock()
		defer selfUpgrade.Unlock()
		if selfUpgrade.stopped || ctx.Err() != nil {
			return
		}
		backup := executablePath + upgradeBackupSuffix
		savePrevious := os.Link
		if runtime.GOOS == "windows" {
			// Windows 不允许直接替换正在运行的文件，沿用先重命名旧文件的顺序。
			if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
				logger.Error("upgrade backup path unavailable", "path", backup, "error", err)
				return
			}
			savePrevious = os.Rename
		}
		if err := savePrevious(executablePath, backup); err != nil {
			logger.Error("upgrade backup failed", "error", err)
			return
		}
		if err := os.Rename(staged, executablePath); err != nil {
			if runtime.GOOS == "windows" {
				err = errors.Join(err, os.Rename(backup, executablePath))
			} else {
				err = errors.Join(err, os.Remove(backup))
			}
			logger.Error("upgrade replacement failed", "error", err)
			return
		}
		_ = os.Remove(dir)
		u := upgrade.NewUpdater("", "")
		u.TargetPath = executablePath
		if err := u.Restart(); err != nil {
			restoreErr := os.Rename(backup, executablePath)
			logger.Error("upgrade restart failed", "error", err, "restore_error", restoreErr)
		}
	})
	return nil
}

// SelfUpgradeStop 取消升级并等待实际工作退出，之后不再接受升级。
func SelfUpgradeStop() {
	selfUpgrade.Lock()
	selfUpgrade.stopped = true
	if selfUpgrade.cancel != nil {
		selfUpgrade.cancel()
	}
	selfUpgrade.Unlock()
	selfUpgrade.wg.Wait()
}

const upgradeBackupSuffix = ".upgrade-backup"

// ConfirmSelfUpgrade 在新进程已监听时清理上一版备份。
func ConfirmSelfUpgrade() {
	if executablePath == "" {
		return
	}
	if err := os.Remove(executablePath + upgradeBackupSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		logman.Warn("remove confirmed upgrade backup failed", "error", err)
	}
}

// ─── 辅助函数 ───

// applySelfUpgrade 按检查时确定的版本下载，保留原服务对解包后二进制的校验。
func applySelfUpgrade(ctx context.Context, staged string) error {
	info, err := os.Stat(executablePath)
	if err != nil {
		return err
	}
	release, err := latestUpdate(ctx, inChina(ctx))
	if err != nil {
		return err
	}
	if release.Package == "" {
		return upgrade.ErrNoUpdate
	}
	u := upgrade.BinaryUpdater{
		OldVersion: config.Version,
		NewVersion: release.Version,
		TargetPath: staged,
		TargetMode: info.Mode().Perm(),
		NewBinary:  staged + ".tmp",
	}
	if release.Checksum != "" {
		u.Checksum, err = hex.DecodeString(release.Checksum)
		if err != nil || len(u.Checksum) != sha256.Size {
			return errors.New("invalid update checksum")
		}
	}
	if err := u.Init(); err != nil {
		return err
	}
	defer os.Remove(u.NewBinary)
	if err := downloadRelease(ctx, release, u.NewBinary); err != nil {
		return err
	}
	if err := u.VerifyChecksum(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return u.CommitBinary()
}

// 两个平台独立构建。只有官方直链可切换到另一平台的同版本附件，不能跨源复用校验和。
func downloadRelease(ctx context.Context, release upgrade.UpdateInfo, target string) error {
	urls := []string{release.Package}
	if release.Checksum == "" {
		github, cnb := packageURL(githubReleases, release.Version), packageURL(cnbReleases, release.Version)
		switch release.Package {
		case github:
			urls = append(urls, cnb)
		case cnb:
			urls = append(urls, github)
		}
	}
	var failures error
	for _, url := range urls {
		if err := ctx.Err(); err != nil {
			return err
		}
		attempt, cancel := context.WithTimeout(ctx, 120*time.Second)
		err := downloadBinary(attempt, url, target)
		cancel()
		if err == nil {
			return nil
		}
		failures = errors.Join(failures, err)
	}
	return failures
}

func downloadBinary(ctx context.Context, url, target string) error {
	res, err := (&request.Client{Method: http.MethodGet, Url: url}).DoContext(ctx, &packageClient)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", res.StatusCode)
	}
	gz, err := gzip.NewReader(res.Body)
	if err != nil {
		return err
	}
	defer gz.Close()
	binaryName := "isrvd-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	limited := &io.LimitedReader{R: gz, N: (512 << 20) + 1}
	tr := tar.NewReader(limited)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("archive: %s not found", binaryName)
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == binaryName {
			if hdr.Size == 0 {
				return errors.New("archive: empty binary")
			}
			if _, err := request.SaveStream(tr, target); err != nil {
				return err
			}
			// 读到 gzip 流末尾才会检查 CRC 和原始长度，剩余内容也计入解压上限。
			if _, err := io.Copy(io.Discard, limited); err != nil {
				return err
			}
			if limited.N == 0 {
				return errors.New("archive exceeds 512 MiB")
			}
			return nil
		}
	}
}
