package config

import (
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/cstore"
)

// ReloadCh 配置变更通知通道，存储变更时触发服务重载
var ReloadCh = make(chan struct{}, 1)

var (
	store       cstore.Store
	storeKey    string
	document    *cstore.Document
	watchCancel context.CancelFunc
	watchWG     sync.WaitGroup
)

var (
	ErrReloadPending    = errors.New("配置正在重载，请稍后重试")
	ErrRevisionConflict = errors.New("配置版本已变化，请复制草稿后重载")
	preparedReload      *PreparedReload // 受 updateMu 保护
	rejectedRevision    string          // 只允许通过匹配版本的配置补丁纠正已拒绝的候选
)

func Init() error {
	if err := loadClusterEnv(); err != nil {
		return err
	}
	uri := envOrDefault("ISRVD_CONFIG", envOrDefault("CONFIG_PATH", "config.yml"))

	var err error
	// etcd 认证：ETCD_USERNAME / ETCD_PASSWORD 优先于 URI userinfo
	store, storeKey, err = cstore.OpenWithKey(uri, cstore.WithEtcdCredentials(
		envOrDefault("ETCD_USERNAME", ""),
		envOrDefault("ETCD_PASSWORD", ""),
	))
	if err != nil {
		return err
	}

	document = cstore.NewDocument(store, storeKey)

	logman.Info("load config")
	if _, err := PublishStored(true); err != nil {
		return err
	}

	watchCtx, cancel := context.WithCancel(context.Background())
	watchCancel = cancel
	watchConfigChanges(watchCtx)
	return nil
}

// Close 停止配置监听并释放底层存储资源。
func Close() error {
	if watchCancel != nil {
		watchCancel()
		watchWG.Wait()
	}
	if store != nil {
		return store.Close()
	}
	return nil
}

// OpenData 按当前数据目录派生业务数据存储，后端选择与迁移由 cstore 负责。
func OpenData[T any](file string) (*cstore.TypedStore[T], error) {
	return OpenDataAt[T](file, Current().Server.RootDirectory)
}

// OpenDataAt 使用调用方已选定的数据目录。
func OpenDataAt[T any](file, root string) (*cstore.TypedStore[T], error) {
	dataStore, err := cstore.OpenData(store, root)
	if err != nil {
		return nil, err
	}
	return cstore.NewTypedWith[T](dataStore, file), nil
}

// OpenDataWithIdentityAt 打开指定根目录的业务存储，并返回用于进程内协调的文档身份。
func OpenDataWithIdentityAt[T any](file, root string) (*cstore.TypedStore[T], string, error) {
	dataStore, err := cstore.OpenData(store, root)
	if err != nil {
		return nil, "", err
	}
	identity, err := cstore.DataIdentity(dataStore, file)
	if err != nil {
		return nil, "", err
	}
	return cstore.NewTypedWith[T](dataStore, file), identity, nil
}

// PreviewStored 读取候选快照，不发布配置或写入迁移结果。
// 外部探活可使用候选，但应用前仍需以实际发布的快照为准。
func PreviewStored(force bool) (*Snapshot, error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	return readStoredCandidate(force, false)
}

// PublishStored 读取并发布同一个持久化快照，避免覆盖并发 Update 的结果。
func PublishStored(force bool) (*Snapshot, error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	if preparedReload != nil {
		return nil, ErrReloadPending
	}
	snapshot, err := readStoredCandidate(force, true)
	rejectedRevision = ""
	Publish(snapshot)
	return snapshot, err
}

// PreparedReload 保留一个已经复核、可以安装的配置候选。
type PreparedReload struct{ snapshot *Snapshot }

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

// Release 释放切换权。安装失败时，允许持有该草稿版本的调用方修正配置。
func (p *PreparedReload) Release(installErr error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	if preparedReload == p {
		preparedReload = nil
		rejectedRevision = ""
		if installErr != nil {
			rejectedRevision = p.snapshot.Revision()
		}
	}
}

func readStoredCandidate(force, saveMigration bool) (*Snapshot, error) {
	snapshot, err := readSnapshot(saveMigration)
	if err != nil || snapshot == nil || !force && reflect.DeepEqual(snapshot, Current()) {
		return nil, err
	}
	return snapshot, nil
}

// Publish 发布已经完整校验的配置快照。
func Publish(snapshot *Snapshot) {
	if snapshot != nil {
		current.Store(snapshot)
	}
}

// Update 在配置副本上串行修改，持久化成功后发布新快照；可选回调用于同步运行态派生数据。
func Update(mutator func(*Snapshot) error, afterPublish ...func(*Snapshot)) error {
	updateMu.Lock()
	defer updateMu.Unlock()

	candidate, err := updateSnapshot(nil, mutator)
	if err != nil {
		return err
	}
	current.Store(candidate)
	for _, apply := range afterPublish {
		if apply != nil {
			apply(candidate)
		}
	}
	return nil
}

// UpdateStored 更新持久化配置并返回提交版本。非 nil 的 baseRevision 校验已保存版本，空字符串表示尚未保存。
func UpdateStored(baseRevision *string, mutator func(*Snapshot) error) (string, error) {
	updateMu.Lock()
	defer updateMu.Unlock()

	snapshot, err := updateSnapshot(baseRevision, mutator)
	if baseRevision != nil && errors.Is(err, cstore.ErrConflict) {
		return "", ErrRevisionConflict
	}
	if err != nil {
		return "", err
	}
	return snapshot.Revision(), nil
}

// Stored 读取持久化配置供配置页编辑，不写入迁移结果或发布运行时快照。
func Stored() (*Snapshot, error) {
	stored, _, err := StoredAndRunning()
	return stored, err
}

// StoredAndRunning 返回同一次配置读取时的持久化和运行快照。
func StoredAndRunning() (stored, running *Snapshot, err error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	stored, err = readSnapshot(false)
	return stored, Current(), err
}

// ─── 辅助函数 ───

func readSnapshot(saveMigration bool) (*Snapshot, error) {
	var conf *Config
	raw, err := document.Read(func(data []byte) error {
		conf = &Config{}
		if data == nil {
			return nil
		}
		return yaml.Unmarshal(data, conf)
	})
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	if raw == nil {
		logman.Warn("未找到配置文件", "key", storeKey)
		return nil, nil
	}

	legacyJWT := conf.Server != nil && len(strings.TrimSpace(conf.Server.JWTSecret)) >= 32
	migrated := migrate(conf, raw)
	// 旧配置首次升级时沿用旧密钥材料，使已加密的业务数据无需重写。
	if conf.Server != nil && conf.Server.DataSecret == "" && legacyJWT {
		conf.Server.DataSecret = conf.Server.JWTSecret
		migrated = true
	}
	snapshot, err := buildSnapshot(conf)
	if err != nil {
		return nil, fmt.Errorf("构建配置快照失败: %w", err)
	}
	if !saveMigration {
		snapshot.revision = configRevision(raw)
		return snapshot, nil
	}
	if conf.Server == nil || conf.Server.JWTSecret != snapshot.Server.JWTSecret {
		if conf.Server == nil {
			conf.Server = &ServerConfig{}
		}
		conf.Server.JWTSecret = snapshot.Server.JWTSecret
		migrated = true
	}
	if conf.Server.DataSecret != snapshot.Server.DataSecret {
		conf.Server.DataSecret = snapshot.Server.DataSecret
		migrated = true
	}
	if migrated {
		data, marshalErr := yaml.Marshal(conf)
		if marshalErr != nil {
			return nil, fmt.Errorf("配置迁移序列化失败: %w", marshalErr)
		}
		if err := document.Set(data); err != nil {
			return nil, fmt.Errorf("配置迁移保存失败: %w", err)
		}
		raw = data
		logman.Info("配置已自动更新（配置迁移）")
	}
	snapshot.revision = configRevision(raw)
	return snapshot, nil
}

// 版本仅可在同一次进程运行中比较，不能用来推测配置中的密钥。
var revisionKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = crand.Read(key) // 当前 Go 版本在系统随机源失败时终止进程。
	return key
})

func configRevision(data []byte) string {
	mac := hmac.New(sha256.New, revisionKey())
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

// updateSnapshot 在调用方持有 updateMu 时校验基线、构建并保存候选，不发布快照。
func updateSnapshot(baseRevision *string, mutator func(*Snapshot) error) (*Snapshot, error) {
	if preparedReload != nil {
		return nil, ErrReloadPending
	}
	runtimeSnapshot := Current()
	// 先比较草稿读取时的原始版本；冲突时不写入配置或迁移结果。
	base, err := readSnapshot(baseRevision == nil)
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
		canCorrect := baseRevision != nil && rejectedRevision != "" && *baseRevision == rejectedRevision
		if !reflect.DeepEqual(&stored, &running) && !canCorrect {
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
	if err := persistSnapshot(candidate); err != nil {
		return nil, err
	}
	return candidate, nil
}

func persistSnapshot(snapshot *Snapshot) error {
	root := snapshot.Server.RootDirectory
	// 仅复制需要还原路径的值，运行时快照保留绝对路径。
	docker := snapshot.Docker
	if docker != nil {
		storedDocker := *docker
		storedDocker.ContainerRoot = PathToRel(docker.ContainerRoot, root)
		docker = &storedDocker
	}
	members := make([]*MemberConfig, 0, len(snapshot.Members))
	for _, member := range snapshot.Members {
		if member != nil {
			storedMember := *member
			storedMember.HomeDirectory = PathToRel(member.HomeDirectory, root)
			members = append(members, &storedMember)
		}
	}
	slices.SortFunc(members, func(a, b *MemberConfig) int {
		return strings.Compare(a.Username, b.Username)
	})

	conf := &Config{
		Schema:      schema,
		Server:      snapshot.Server,
		Password:    snapshot.Password,
		Passkey:     snapshot.Passkey,
		OIDC:        snapshot.OIDC,
		THA:         snapshot.THA,
		Copilot:     snapshot.Copilot,
		Notify:      snapshot.Notify,
		Apisix:      snapshot.Apisix,
		Caddy:       snapshot.Caddy,
		Docker:      docker,
		Monitor:     snapshot.Monitor,
		Metrics:     snapshot.Metrics,
		Marketplace: snapshot.Marketplace,
		Links:       snapshot.Links,
		Members:     members,
	}

	data, err := yaml.Marshal(conf)
	if err != nil {
		return err
	}
	if err := document.Set(data); err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	snapshot.revision = configRevision(data)
	return nil
}

func watchConfigChanges(ctx context.Context) {
	ch := store.Watch(ctx, storeKey)
	if ch == nil {
		return
	}
	watchWG.Go(func() {
		for ev := range ch {
			switch ev.Type {
			case cstore.EventPut:
				select {
				case ReloadCh <- struct{}{}:
				default:
				}
			case cstore.EventDelete:
				logman.Warn("Config deleted", "key", ev.Key)
			}
		}
	})
}

// envOrDefault 返回去除首尾空白的环境变量值，未设置或去除空白后为空时返回 fallback。
func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
