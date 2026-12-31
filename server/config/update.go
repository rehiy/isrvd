package config

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"isrvd/pkgs/cstore"
)

var (
	// ErrReloadPending 表示上一次修改仍在重载，暂不接受新的修改。
	ErrReloadPending = errors.New("配置正在重载，请稍后重试")
	// ErrRevisionConflict 表示提交所基于的配置版本已过期。
	ErrRevisionConflict = errors.New("配置版本已变化，请复制草稿后重载")

	// updateMu 串行化配置修改。
	updateMu       = make(configUpdateMutex, 1)
	preparedReload *PreparedReload // 受 updateMu 保护
)

// configUpdateMutex 允许取消请求等待，同时保持生命周期和请求使用同一串行边界。
type configUpdateMutex chan struct{}

// Lock 阻塞直到取得锁。
func (m configUpdateMutex) Lock() {
	m <- struct{}{}
}

// Unlock 释放锁。
func (m configUpdateMutex) Unlock() {
	<-m
}

// LockContext 获取串行边界，上下文取消时立即返回错误且不占用锁。
func (m configUpdateMutex) LockContext(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m <- struct{}{}:
		if err := ctx.Err(); err != nil {
			m.Unlock()
			return err
		}
		return nil
	}
}

// PreparedReload 保留一个已经复核、可以安装的配置候选。
type PreparedReload struct{ snapshot *Snapshot }

// PreviewStored 读取候选快照，不发布配置或写入迁移结果。
// 外部探活可使用候选，但应用前仍需以实际发布的快照为准。
func PreviewStored(force bool) (*Snapshot, error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	return readStoredCandidate(force, false)
}

// ReservePrepared 先复核候选，再保留切换权，不持锁等待正在处理的请求。
// 不匹配时返回最新候选，调用方可在旧代继续服务时重新准备。
func ReservePrepared(force bool, ready func(*Snapshot) bool) (*Snapshot, *PreparedReload, error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	if preparedReload != nil {
		return nil, nil, ErrReloadPending
	}
	snapshot, err := readStoredCandidate(force, true)
	if err != nil || snapshot == nil || !ready(snapshot) {
		return snapshot, nil, err
	}
	preparedReload = &PreparedReload{snapshot: snapshot}
	return snapshot, preparedReload, nil
}

// Recheck 在旧请求退出后复核候选，防止安装排空期间被外部替换的版本。
// 匹配时返回本次预约的候选；否则返回需重新准备的最新配置（也可能为空）。
func (p *PreparedReload) Recheck(force bool) (latest *Snapshot, matches bool, err error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	if preparedReload != p {
		return nil, false, ErrReloadPending
	}
	latest, err = readStoredCandidate(force, false)
	if err != nil || latest == nil || latest.Revision() != p.snapshot.Revision() {
		return latest, false, err
	}
	return p.snapshot, true, nil
}

// Publish 由装配方在旧请求结束后调用；保留权持续到安装完成。
func (p *PreparedReload) Publish() { Publish(p.snapshot) }

// Release 释放切换权。
func (p *PreparedReload) Release() {
	updateMu.Lock()
	defer updateMu.Unlock()
	if preparedReload == p {
		preparedReload = nil
	}
}

// Update 在配置副本上串行修改，持久化成功后发布新快照；可选回调用于同步运行态派生数据。
// ctx 约束锁等待及存储访问，请求取消时写入不会继续占用串行边界。
func Update(ctx context.Context, mutator func(*Snapshot) error, afterPublish ...func(*Snapshot)) error {
	if err := updateMu.LockContext(ctx); err != nil {
		return err
	}
	defer updateMu.Unlock()

	candidate, err := updateSnapshot(ctx, nil, mutator)
	if err != nil {
		return err
	}
	Publish(candidate)
	for _, apply := range afterPublish {
		if apply != nil {
			apply(candidate)
		}
	}
	return nil
}

// UpdateStored 更新持久化配置并返回提交版本，ctx 约束锁等待及存储访问。
// 非 nil 的 baseRevision 校验已保存版本，空字符串表示尚未保存。
func UpdateStored(ctx context.Context, baseRevision *string, mutator func(*Snapshot) error) (string, error) {
	if err := updateMu.LockContext(ctx); err != nil {
		return "", err
	}
	defer updateMu.Unlock()

	snapshot, err := updateSnapshot(ctx, baseRevision, mutator)
	if baseRevision != nil && errors.Is(err, cstore.ErrConflict) {
		return "", ErrRevisionConflict
	}
	if err != nil {
		return "", err
	}
	return snapshot.Revision(), nil
}

// StoredAndRunning 返回同一次读取的持久化和运行快照，不写入迁移结果或发布快照。
func StoredAndRunning(ctx context.Context) (stored, running *Snapshot, err error) {
	if err := updateMu.LockContext(ctx); err != nil {
		return nil, nil, err
	}
	defer updateMu.Unlock()
	stored, err = readSnapshot(ctx, false, "")
	return stored, Current(), err
}

// ─── 辅助函数 ───

// readStoredCandidate 读取待安装的已保存配置；未强制且与运行中配置一致时返回 nil。
func readStoredCandidate(force, saveMigration bool) (*Snapshot, error) {
	running := Current()
	snapshot, err := readSnapshot(context.Background(), saveMigration, running.Server.RootDirectory)
	if err != nil || snapshot == nil || !force && reflect.DeepEqual(snapshot, running) {
		return nil, err
	}
	return snapshot, nil
}

// updateSnapshot 在调用方持有 updateMu 时校验基线、构建并保存候选，不发布快照。
func updateSnapshot(ctx context.Context, baseRevision *string, mutator func(*Snapshot) error) (*Snapshot, error) {
	if preparedReload != nil {
		return nil, ErrReloadPending
	}
	runtimeSnapshot := Current()
	// 先比较草稿读取时的原始版本；冲突时不写入配置或迁移结果。
	base, err := readSnapshot(ctx, baseRevision == nil, "")
	if err != nil {
		return nil, err
	}
	if baseRevision != nil {
		savedRevision := ""
		if base != nil {
			savedRevision = base.Revision()
		}
		if *baseRevision != savedRevision {
			return nil, ErrRevisionConflict
		}
	}
	if base == nil {
		base = runtimeSnapshot
	} else {
		stored, running := *base, *runtimeSnapshot
		stored.revision, running.revision = "", ""
		if !reflect.DeepEqual(&stored, &running) {
			return nil, ErrReloadPending
		}
	}
	if mutator == nil {
		return nil, fmt.Errorf("配置更新函数不能为空")
	}
	candidate, err := cloneSnapshot(base)
	if err != nil {
		return nil, fmt.Errorf("复制配置快照失败: %w", err)
	}
	if err := mutator(candidate); err != nil {
		return nil, err
	}
	candidate, err = cloneSnapshot(candidate)
	if err != nil {
		return nil, fmt.Errorf("隔离配置候选失败: %w", err)
	}
	if err := normalizeSnapshot(candidate); err != nil {
		return nil, err
	}
	if err := validateSnapshot(candidate); err != nil {
		return nil, err
	}
	if err := persistSnapshot(ctx, candidate); err != nil {
		return nil, err
	}
	return candidate, nil
}
