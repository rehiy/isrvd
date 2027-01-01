package cron

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func TestRunIdentityAcrossGenerations(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	t.Setenv("ISRVD_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	runtime := NewRuntime()
	cfgA := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: t.TempDir()}}
	cfgB := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: t.TempDir()}}
	newService := func(cfg *config.Snapshot, r *Runtime) *Service {
		t.Helper()
		s := NewService(ctx, cfg, nil, r)
		t.Cleanup(func() { awaitClose(t, s.Close()) })
		return s
	}
	job := &Job{ID: "shared-id", Name: "initial", Schedule: "0 0 * * *", Type: "EXEC", Content: "not executed"}
	a1 := newService(cfgA, runtime)
	if err := a1.JobCreate(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	accept := func(s *Service) *jobRun {
		t.Helper()
		run, err := s.prepareRun(job.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(run.finish)
		return run
	}
	old := accept(a1)
	a1Done := a1.Close()
	select {
	case <-a1Done:
		t.Fatal("closed scheduler before its accepted job was finished")
	default:
	}
	if err := old.ctx.Err(); err != nil {
		t.Fatalf("closing scheduler canceled a process-lifetime job: %v", err)
	}
	if _, err := a1.prepareRun(job.ID, nil); err == nil {
		t.Fatal("closed scheduler accepted a job")
	}

	a2 := newService(cfgA, runtime)
	work := cloneJob(job)
	work.Name = "updated"
	if err := a2.JobUpdate(context.Background(), work); err != nil {
		t.Fatal(err)
	}
	if old.executor != a1 || old.job.Name != "initial" {
		t.Fatal("old job changed its executor or task definition after reload")
	}
	if err := a2.JobRun(job.ID); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("same database and ID should be blocked, got %v", err)
	}
	if a2.store.logStore != a1.store.logStore {
		t.Fatal("same directory has competing JSONL writers")
	}

	b := newService(cfgB, runtime)
	if err := b.JobCreate(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	otherDatabase := accept(b)
	independent := newService(cfgA, NewRuntime())
	isolatedAssembly := accept(independent)
	isolatedAssembly.finish()
	awaitClose(t, independent.Close())

	oldOutput := strings.Repeat("l", 12<<10)
	a1.store.AppendJobLog(&JobLog{RunID: "old", JobID: job.ID, Output: oldOutput})
	old.finish()
	awaitClose(t, a1Done)
	if err := b.JobRun(job.ID); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("finishing old run released another database's task: %v", err)
	}
	current := accept(a2)
	old.finish()
	if err := a2.JobRun(job.ID); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("stale completion released a newer run: %v", err)
	}
	if current.executor != a2 || current.job.Name != "updated" {
		t.Fatal("new execution did not capture the updated job and executor")
	}
	a2.store.AppendJobLog(&JobLog{RunID: "new", JobID: job.ID, Output: "new output"})
	b.store.AppendJobLog(&JobLog{RunID: "other", JobID: job.ID, Output: "other database"})
	cancel()
	if current.ctx.Err() != context.Canceled || otherDatabase.ctx.Err() != context.Canceled {
		t.Fatal("canceling the application did not cancel accepted jobs")
	}
	current.finish()
	otherDatabase.finish()
	awaitClose(t, a2.Close())
	awaitClose(t, b.Close())
	logs := a2.JobLogs(job.ID, 10)
	if len(logs) != 2 || logs[0].RunID != "new" || logs[1].RunID != "old" || logs[1].Output != oldOutput {
		t.Fatalf("log records differ after crossing generations: %d entries", len(logs))
	}
	if logs := b.JobLogs(job.ID, 10); len(logs) != 1 || logs[0].RunID != "other" {
		t.Fatalf("log records crossed task databases: %d entries", len(logs))
	}
	if len(runtime.logs) != 0 {
		t.Fatal("log writers outlived all generations")
	}
}

func TestDirectoryAliasesShareActiveRunsAndLogWriter(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		if errors.Is(err, os.ErrPermission) {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		t.Fatal(err)
	}
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	t.Setenv("ISRVD_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })

	runtime := NewRuntime()
	newService := func(root string) *Service {
		t.Helper()
		s := NewService(t.Context(), &config.Snapshot{Server: &config.ServerConfig{RootDirectory: root}}, nil, runtime)
		t.Cleanup(func() { awaitClose(t, s.Close()) })
		return s
	}
	old := newService(alias)
	job := &Job{ID: "same", Name: "test", Schedule: "0 0 * * *", Type: "EXEC", Content: "unused"}
	if err := old.JobCreate(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	active, err := old.prepareRun(job.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer active.finish()
	oldDone := old.Close()
	current := newService(root)
	if err := current.JobRun(job.ID); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("directory alias must not allow a duplicate run: %v", err)
	}
	if old.store.logStore == nil || old.store.logStore != current.store.logStore {
		t.Fatal("directory alias must share the log writer")
	}

	otherRoot := t.TempDir()
	if err := os.Symlink(filepath.Join(root, "cron"), filepath.Join(otherRoot, "cron")); err != nil {
		t.Fatal(err)
	}
	other := newService(otherRoot)
	if other.store.database == current.store.database || other.store.logStore != current.store.logStore {
		t.Fatal("a log-directory alias must share the writer even when the task databases differ")
	}
	awaitClose(t, other.Close())

	fileAliasRoot := t.TempDir()
	if err := os.Symlink(filepath.Join(root, taskFile), filepath.Join(fileAliasRoot, taskFile)); err != nil {
		t.Fatal(err)
	}
	fileAlias := newService(fileAliasRoot)
	if err := fileAlias.JobRun(job.ID); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("task file alias must not allow a duplicate run: %v", err)
	}
	if fileAlias.store.logStore == current.store.logStore {
		t.Fatal("task file alias must not share independent log directories")
	}
	awaitClose(t, fileAlias.Close())

	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), alias); err != nil {
		t.Fatal(err)
	}
	old.store.AppendJobLog(&JobLog{RunID: "old", JobID: job.ID})
	active.finish()
	awaitClose(t, oldDone)
	current.store.AppendJobLog(&JobLog{RunID: "current", JobID: job.ID})
	awaitClose(t, current.Close())
	if logs := current.JobLogs(job.ID, 10); len(logs) != 2 || logs[0].RunID != "current" || logs[1].RunID != "old" {
		t.Fatalf("retargeting a root alias moved or lost logs: %+v", logs)
	}
	if len(runtime.logs) != 0 {
		t.Fatal("log writers outlived all generations")
	}
}

func TestEtcdTaskIdentityIgnoresLocalRoot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/watch":
			_, _ = w.Write([]byte("{\"result\":{\"created\":true}}\n"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/v3/kv/range":
			var req struct{ Key []byte }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if string(req.Key) != "/cron-test/cron-list.yml" {
				_, _ = w.Write([]byte(`{}`))
				return
			}
			task := []byte("- {id: same, name: test, schedule: '0 0 * * *', type: EXEC, content: unused}")
			_ = json.NewEncoder(w).Encode(map[string]any{"kvs": []map[string]string{{"value": base64.StdEncoding.EncodeToString(task)}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	t.Setenv("ETCD_USERNAME", "")
	t.Setenv("ETCD_PASSWORD", "")
	t.Setenv("ISRVD_CONFIG", strings.Replace(srv.URL, "http://", "etcd://", 1)+"/cron-test?timeout=1s")
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
	runtime := NewRuntime()
	old := NewService(t.Context(), &config.Snapshot{Server: &config.ServerConfig{RootDirectory: t.TempDir()}}, nil, runtime)
	t.Cleanup(func() { awaitClose(t, old.Close()) })
	active, err := old.prepareRun("same", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(active.finish)
	oldDone := old.Close()
	current := NewService(t.Context(), &config.Snapshot{Server: &config.ServerConfig{RootDirectory: t.TempDir()}}, nil, runtime)
	t.Cleanup(func() { awaitClose(t, current.Close()) })
	if current.store.database != old.store.database || current.store.logStore == old.store.logStore {
		t.Fatal("etcd task identity must be shared while local logs must remain separate")
	}
	if err := current.JobRun("same"); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("changing etcd fallback root should not release a task: %v", err)
	}
	old.store.AppendJobLog(&JobLog{RunID: "old", JobID: "same"})
	active.finish()
	awaitClose(t, oldDone)
	next, err := current.prepareRun("same", nil)
	if err != nil {
		t.Fatal(err)
	}
	next.finish()
	if logs := current.JobLogs("same", 10); len(logs) != 0 {
		t.Fatal("a run started before changing the etcd fallback root wrote to the new logs")
	}
	if logs := old.JobLogs("same", 10); len(logs) != 1 || logs[0].RunID != "old" {
		t.Fatal("the old run log was not stored in its original root")
	}
}

func awaitClose(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for cron scheduler close")
	}
}
