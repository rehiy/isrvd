package cron

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func initCronStorageConfig(t *testing.T) {
	t.Helper()
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	t.Setenv("ISRVD_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
}

func TestCronStoreInitFailures(t *testing.T) {
	initCronStorageConfig(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := newStore(file, NewRuntime())
	if _, err := broken.JobLoad(context.Background()); err == nil || !strings.Contains(err.Error(), "配置存储未初始化") {
		t.Fatalf("broken JobLoad = %v", err)
	}
	if err := broken.JobSave(context.Background(), []*Job{{ID: "a"}}); err == nil || !strings.Contains(err.Error(), "配置存储未初始化") {
		t.Fatalf("broken JobSave = %v", err)
	}
	broken.AppendJobLog(nil)
	broken.AppendJobLog(&JobLog{})
	broken.AppendJobLog(&JobLog{JobID: "a"})
	if got := broken.JobLogLoad("", 10); got != nil {
		t.Fatalf("empty id logs = %+v", got)
	}
	if got := broken.JobLogLoad("a", 0); got != nil {
		t.Fatalf("zero limit logs = %+v", got)
	}
	if got := broken.JobLogLoad("a", 10); got != nil {
		t.Fatalf("nil log store = %+v", got)
	}
	broken.CleanOld()
	if err := broken.Close(); err != nil {
		t.Fatalf("broken Close = %v", err)
	}

	// A file in place of the log directory prevents the jsonl store from initializing.
	logConflict := filepath.Join(dir, "cron")
	if err := os.WriteFile(logConflict, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	conflicted := newStore(dir, NewRuntime())
	defer conflicted.Close()
	if conflicted.logStore != nil {
		t.Fatal("log store should not be initialized on a file path")
	}
}

func TestCronStoreSharedLogs(t *testing.T) {
	runtime := NewRuntime()
	dir := t.TempDir()
	first, err := runtime.acquireLogs(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := runtime.acquireLogs(dir)
	if err != nil || second != first {
		t.Fatalf("shared log store = %v", err)
	}
	if err := runtime.releaseLogs(dir); err != nil {
		t.Fatal(err)
	}
	if shared := runtime.logs[dir]; shared == nil || shared.refs != 1 {
		t.Fatalf("refs after release = %+v", shared)
	}
	// Simulate a closing holder: acquireLogs must wait and then create a new store.
	runtime.logsMu.Lock()
	runtime.logs[dir].closing = make(chan struct{})
	closing := runtime.logs[dir].closing
	runtime.logsMu.Unlock()
	go func() {
		time.Sleep(20 * time.Millisecond)
		runtime.logsMu.Lock()
		delete(runtime.logs, dir)
		close(closing)
		runtime.logsMu.Unlock()
	}()
	reopened, err := runtime.acquireLogs(dir)
	if err != nil || reopened == nil {
		t.Fatalf("reopened log store = %v", err)
	}
	if err := runtime.releaseLogs(dir); err != nil {
		t.Fatal(err)
	}
}

func TestCronStoreLoadSaveAndLogBranches(t *testing.T) {
	initCronStorageConfig(t)
	dir := t.TempDir()
	store := newStore(dir, NewRuntime())
	defer store.Close()
	if _, err := store.JobLoad(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := store.JobSave(context.Background(), []*Job{nil, {ID: "job", Name: "job", WorkDir: dir}}); err != nil {
		t.Fatal(err)
	}
	jobs, err := store.JobLoad(context.Background())
	if err != nil || len(jobs) != 1 || jobs[0].ID != "job" {
		t.Fatalf("loaded jobs = %+v (%v)", jobs, err)
	}

	store.AppendJobLog(&JobLog{JobID: "job", Output: strings.Repeat("x", 5<<20) + "\xff"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if logs := store.JobLogLoad("job", 10); len(logs) > 0 {
			if !strings.Contains(logs[0].Output, "[output truncated]") || strings.Contains(logs[0].Output, "\xff") {
				t.Fatalf("unexpected stored output length = %d", len(logs[0].Output))
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Corrupt today's log file so DecodeTailDays reports an error.
	today := time.Now().Format("2006-01-02") + ".jsonl"
	if err := os.WriteFile(filepath.Join(dir, "cron", today), []byte("not-json\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = store.JobLogLoad("job", 10)
	store.CleanOld()
	if err := os.RemoveAll(filepath.Join(dir, "cron")); err != nil {
		t.Fatal(err)
	}
	store.CleanOld()
}
