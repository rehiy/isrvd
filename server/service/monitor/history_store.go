package monitor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"
)

// historyRetryInterval 是写入失败后的重试间隔。
const historyRetryInterval = 30 * time.Second

// ErrUnavailable 表示采集器或历史存储不可用。
var ErrUnavailable = errors.New("监控采集器未启动")

// HistoryStore 独占一个文件前缀。写入在调用方的后台任务中执行，
// 不再经过第二层异步队列，以免掩盖文件系统错误。
type HistoryStore struct {
	dir, prefix string
	gate        chan struct{}
	store       *jsonl.Store
	closed      bool
	nextWrite   time.Time
	writeErr    error
	healthMu    sync.RWMutex
	initialized bool
	readFailed  bool
	offsets     historyOffsets
}

// NewHistoryStore 创建绑定指定目录与文件前缀的历史存储，不立即打开底层文件。
func NewHistoryStore(dir, prefix string) *HistoryStore {
	return &HistoryStore{dir: dir, prefix: prefix, gate: make(chan struct{}, 1)}
}

// open 按需打开底层存储，已关闭时返回 ErrUnavailable；调用方须持有 gate。
func (s *HistoryStore) open() error {
	if s.closed {
		return ErrUnavailable
	}
	if s.store == nil {
		store, err := jsonl.New(s.dir, historyNaming(s.prefix),
			jsonl.WithBufferSize(0), jsonl.WithFlushInterval(0))
		if err != nil {
			return err
		}
		s.store = store
	}
	return nil
}

// Append 串行写入一条监控历史记录，写入失败时记录健康状态并节流重试。
func (s *HistoryStore) Append(ctx context.Context, record any) error {
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.closed {
		return ErrUnavailable
	}
	if time.Now().Before(s.nextWrite) {
		return s.writeErr
	}
	err := s.open()
	if err == nil {
		err = s.store.Append(record)
	}
	s.healthMu.Lock()
	s.initialized, s.writeErr = true, err
	s.healthMu.Unlock()
	if err != nil {
		s.nextWrite = time.Now().Add(historyRetryInterval)
		logman.Warn("monitor: history write failed", "prefix", s.prefix, "error", err)
		s.closeStore()
	} else {
		s.nextWrite = time.Time{}
	}
	return err
}

// read 仅在获取存储时持有 gate。JSONL 读取方自行打开
// 文件描述符，且只读取文件快照中的完整行。
func (s *HistoryStore) read(ctx context.Context, read func(*jsonl.Store) error) error {
	if s == nil {
		return ErrUnavailable
	}
	store, err := s.reader(ctx)
	if err == nil {
		err = read(store)
	}
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrUnavailable) {
		s.healthMu.Lock()
		s.initialized, s.readFailed = true, err != nil
		s.healthMu.Unlock()
	}
	return err
}

// ReadLatest 跨保留日期读取最后一条符合条件的记录。
func ReadLatest[T any](ctx context.Context, s *HistoryStore, filter jsonl.Filter) (*T, error) {
	var latest *T
	err := s.read(ctx, func(store *jsonl.Store) error {
		records, err := store.DecodeTailDays[T](RetainDays, 1, filter)
		if len(records) != 0 {
			latest = &records[0]
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return latest, ctx.Err()
}

// reader 返回可读取的底层存储，等待期间响应取消。
func (s *HistoryStore) reader(ctx context.Context) (*jsonl.Store, error) {
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.open(); err != nil {
		return nil, err
	}
	return s.store, nil
}

// Scan 按时间下界扫描历史记录，利用日期偏移索引跳过无关文件。
func (s *HistoryStore) Scan(ctx context.Context, cutoff int64, filter jsonl.Filter, handle jsonl.LineHandler) error {
	return s.read(ctx, func(store *jsonl.Store) error {
		return s.offsets.scan(ctx, store, cutoff, filter, handle)
	})
}

// ScanIncremental 基于游标增量扫描新写入的历史行，用于轮询更新。
func (s *HistoryStore) ScanIncremental(ctx context.Context, cursor *jsonl.Cursor, cutoff int64, filter jsonl.Filter, handle jsonl.LineHandler) error {
	return s.read(ctx, func(store *jsonl.Store) error {
		return cursor.ScanSince(ctx, store, cutoff, "ts", filter, handle)
	})
}

// State 返回存储健康状态：waiting（未就绪）、ready 或 failed。
func (s *HistoryStore) State() string {
	if s == nil {
		return "waiting"
	}
	s.healthMu.RLock()
	defer s.healthMu.RUnlock()
	if s.writeErr != nil || s.readFailed {
		return "failed"
	}
	if s.initialized {
		return "ready"
	}
	return "waiting"
}

// Close 停止写入并释放底层存储；对 nil 或已关闭的存储安全返回。
func (s *HistoryStore) Close() {
	if s == nil {
		return
	}
	s.gate <- struct{}{}
	defer func() { <-s.gate }()
	if !s.closed {
		s.closed = true
		s.closeStore()
	}
}

// closeStore 关闭底层存储，调用方须持有 gate。
func (s *HistoryStore) closeStore() {
	if s.store == nil {
		return
	}
	if err := s.store.Close(); err != nil {
		logman.Warn("monitor: close history store failed", "prefix", s.prefix, "error", err)
	}
	s.store = nil
}

// ─── 辅助函数 ───

// historyNaming 返回历史文件的命名规则。
func historyNaming(prefix string) jsonl.Naming {
	return jsonl.Naming{Prefix: prefix, Sep: "_", Suffix: ".jsonl"}
}
