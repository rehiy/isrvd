package cron

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/robfig/cron/v3"

	"isrvd/server/config"
)

func TestRunJobSchedulingBranches(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	t.Setenv("ISRVD_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: t.TempDir()}}
	s := NewService(ctx, cfg, nil, NewRuntime())
	t.Cleanup(func() { awaitClose(t, s.Close()) })

	job := &Job{ID: "scheduled", Name: "scheduled", Schedule: "0 0 * * *", Type: "SHELL", Content: "echo scheduled-ok"}
	if err := s.JobCreate(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	// A missing job is silently ignored by the scheduler entry point.
	s.runJob("missing", nil)
	// A normal scheduled run executes and stores a log entry.
	s.runJob(job.ID, nil)
	waitJobLogs := func(id string) []*JobLog {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if got := s.JobLogs(id, 10); len(got) > 0 {
				return got
			}
			time.Sleep(20 * time.Millisecond)
		}
		return s.JobLogs(id, 10)
	}
	logs := waitJobLogs(job.ID)
	if len(logs) != 1 || !logs[0].Success {
		t.Fatalf("job logs = %+v", logs)
	}

	// An active run makes the next scheduled run skip itself.
	active, err := s.prepareRun(job.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.runJob(job.ID, nil)
	time.Sleep(50 * time.Millisecond)
	if got := waitJobLogs(job.ID); len(got) != 1 {
		t.Fatalf("skipped run wrote a log: %+v", got)
	}
	active.finish()

	// A failing script still writes a failure log.
	failing := &Job{ID: "failing", Name: "failing", Schedule: "0 0 * * *", Type: "SHELL", Content: "exit 3"}
	if err := s.JobCreate(context.Background(), failing); err != nil {
		t.Fatal(err)
	}
	s.runJob(failing.ID, nil)
	logs = waitJobLogs(failing.ID)
	if len(logs) != 1 || logs[0].Success || logs[0].Error == "" {
		t.Fatalf("failure log = %+v", logs)
	}

	// A stale scheduler entry is rejected by prepareRun.
	stale := cron.EntryID(9999)
	s.runJob(job.ID, &stale)
	time.Sleep(50 * time.Millisecond)
	if got := waitJobLogs(job.ID); len(got) != 1 {
		t.Fatalf("stale entry executed: %+v", got)
	}
}
