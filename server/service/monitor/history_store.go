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
}

func newHistoryStore(dir, prefix string) *historyStore {
	return &historyStore{dir: dir, prefix: prefix, gate: make(chan struct{}, 1)}
}

func (s *historyStore) open() error {
	if s.closed {
		return ErrMonitorUnavailable
	}
	if s.store == nil {
		store, err := jsonl.New(s.dir, jsonl.Naming{Prefix: s.prefix, Sep: "_", Suffix: ".jsonl"},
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
		closeStore(s.store)
		s.store = nil
	} else {
		s.nextWrite = time.Time{}
	}
	return err
}

func (s *historyStore) scan(ctx context.Context, cutoff int64, handle jsonl.LineHandler) error {
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.open()
	if err == nil {
		var cursor jsonl.Cursor
		err = cursor.ScanSince(ctx, s.store, cutoff, "ts", nil, handle)
	}
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		s.healthMu.Lock()
		s.initialized, s.readFailed = true, err != nil
		s.healthMu.Unlock()
	}
	return err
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
	s.gate <- struct{}{}
	defer func() { <-s.gate }()
	if !s.closed {
		s.closed = true
		closeStore(s.store)
		s.store = nil
	}
}
