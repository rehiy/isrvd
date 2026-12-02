package monitor

import (
	"context"
	"testing"
	"time"
)

func TestHistoryCancellationIsNotStorageFailure(t *testing.T) {
	s := NewHistoryStore(t.TempDir(), "caddy")
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Scan(ctx, 0, nil, func([]byte) bool { return true }); err != context.Canceled {
		t.Fatal(err)
	}
	if s.State() != "waiting" {
		t.Fatal("cancelled request changed storage health")
	}
}

func TestHistoryCancellationWhileIOBusy(t *testing.T) {
	for _, operation := range []string{"scan", "append"} {
		t.Run(operation, func(t *testing.T) {
			s := NewHistoryStore(t.TempDir(), "caddy")
			s.gate <- struct{}{}
			defer func() {
				<-s.gate
				s.Close()
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if operation == "scan" {
					done <- s.Scan(ctx, 0, nil, func([]byte) bool { return true })
				} else {
					done <- s.Append(ctx, struct{}{})
				}
			}()
			select {
			case err := <-done:
				if err != context.DeadlineExceeded {
					t.Fatalf("waiting IO ignored deadline: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("cancelled request remained blocked by another IO")
			}
			if s.State() != "waiting" || s.store != nil {
				t.Fatal("cancelled wait performed IO or changed storage health")
			}
		})
	}
}

func TestHistoryScanDoesNotBlockAppend(t *testing.T) {
	store := NewHistoryStore(t.TempDir(), "host")
	defer store.Close()
	now := time.Now().Unix()
	record := testHistoryRecord{Ts: now, Data: []byte("{}")}
	if err := store.Append(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		done <- store.Scan(t.Context(), now-60, nil, func([]byte) bool {
			close(started)
			<-release
			return true
		})
	}()
	defer func() {
		close(release)
		<-exited
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("scan did not reach the persisted record: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("scan did not start")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := store.Append(ctx, record); err != nil {
		t.Fatalf("scan blocked append: %v", err)
	}
}
