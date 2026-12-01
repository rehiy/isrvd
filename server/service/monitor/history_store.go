package monitor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"
)

const historyRetryInterval = 30 * time.Second

// historyStore owns one file prefix. Writes run on the caller's background task,
// without a second asynchronous queue hiding filesystem failures.
type historyStore struct {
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

func newHistoryStore(dir, prefix string) *historyStore {
	return &historyStore{dir: dir, prefix: prefix, gate: make(chan struct{}, 1)}
}

func (s *historyStore) open() error {
	if s.closed {
		return ErrMonitorUnavailable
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

func (s *historyStore) append(ctx context.Context, record any) error {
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
		return ErrMonitorUnavailable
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

// read only holds the gate while obtaining the store. JSONL readers open their
// own file descriptors and only consume complete lines from a file snapshot.
func (s *historyStore) read(ctx context.Context, read func(*jsonl.Store) error) error {
	if s == nil {
		return ErrMonitorUnavailable
	}
	store, err := s.reader(ctx)
	if err == nil {
		err = read(store)
	}
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrMonitorUnavailable) {
		s.healthMu.Lock()
		s.initialized, s.readFailed = true, err != nil
		s.healthMu.Unlock()
	}
	return err
}

func (s *historyStore) reader(ctx context.Context) (*jsonl.Store, error) {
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

func (s *historyStore) scan(ctx context.Context, cutoff int64, filter jsonl.Filter, handle jsonl.LineHandler) error {
	return s.read(ctx, func(store *jsonl.Store) error {
		return s.offsets.scan(ctx, store, cutoff, filter, handle)
	})
}

func (s *historyStore) scanIncremental(ctx context.Context, cursor *jsonl.Cursor, cutoff int64, filter jsonl.Filter, handle jsonl.LineHandler) error {
	return s.read(ctx, func(store *jsonl.Store) error {
		return cursor.ScanSince(ctx, store, cutoff, "ts", filter, handle)
	})
}

func (s *historyStore) state() string {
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

func (s *historyStore) close() {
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

func (s *historyStore) closeStore() {
	if s.store == nil {
		return
	}
	if err := s.store.Close(); err != nil {
		logman.Warn("monitor: close history store failed", "prefix", s.prefix, "error", err)
	}
	s.store = nil
}

func historyNaming(prefix string) jsonl.Naming {
	return jsonl.Naming{Prefix: prefix, Sep: "_", Suffix: ".jsonl"}
}
