package config

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/cstore"
	"isrvd/server/migrate"
)

// ReloadCh 配置变更通知通道，存储变更时触发服务重载
var ReloadCh = make(chan struct{}, 1)

var (
	// store 是当前配置存储。
	store cstore.Store
	// storeKey 是配置在存储中的键。
	storeKey string
	// document 是已加载的配置文档，用于检测并发修改。
	document *cstore.Document
	// watchCancel 停止监听配置变更。
	watchCancel context.CancelFunc
	// watchWG 等待监听协程退出。
	watchWG sync.WaitGroup
)

// Init 读取集群模式与配置存储地址，初始化配置源并启动变更监听。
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

	logman.Info("load config")
	var snapshot *Snapshot
	ctx := context.Background()
	document, err = migrate.Run(ctx, store, storeKey, func(data []byte, version int) (migrate.DataSettings, error) {
		var err error
		snapshot, err = decodeSnapshotVersion(data, version)
		if err != nil || snapshot == nil {
			return migrate.DataSettings{}, err
		}
		return migrate.DataSettings{
			RootDirectory: snapshot.Server.RootDirectory,
			ContainerRoot: snapshot.Docker.ContainerRoot,
			DataSecret:    snapshot.Server.DataSecret,
		}, nil
	})
	if err != nil {
		_ = store.Close()
		return err
	}
	Publish(snapshot)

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

// OpenData 按当前数据目录派生业务数据存储，后端选择由 cstore 负责。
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

// ─── 辅助函数 ───

// watchConfigChanges 监听配置存储变更并触发重载，存储不支持监听时不启动。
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
