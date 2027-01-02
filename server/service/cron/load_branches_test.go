package cron

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

func TestNewServiceLoadsStoredJobs(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	t.Setenv("ISRVD_CONFIG", t.TempDir()+"/config.yml")
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	root := t.TempDir()
	cfg := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: root}}
	store := newStore(root, NewRuntime())
	enabled := &Job{ID: "enabled", Name: "enabled", Schedule: "0 0 * * *", Type: "SHELL", Content: "echo hi", Enabled: true}
	jobs := []*Job{
		enabled,
		{ID: "legacy", Name: "legacy", Schedule: "0 0 * * *", Type: "DOCKER", Content: "echo hi", Container: "ctr"},
		{ID: "legacy-image", Name: "legacy-image", Schedule: "0 0 * * *", Type: "DOCKER", Content: "echo hi", Image: "alpine"},
		{ID: "invalid", Name: "", Schedule: "bad", Type: "SHELL", Content: "echo hi"},
		{ID: "enabled", Name: "duplicate", Schedule: "0 0 * * *", Type: "SHELL", Content: "echo hi"},
		{ID: "disabled", Name: "disabled", Schedule: "0 0 * * *", Type: "SHELL", Content: "echo hi"},
	}
	if _, err := store.JobLoad(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := store.JobSave(context.Background(), jobs); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, taskFile), filepath.Join(root, "cron.yml")); err != nil {
		t.Fatal(err)
	}
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "config.yml")
	if err := os.WriteFile(file, []byte(fmt.Sprintf("server:\n  rootDirectory: %q\n", root)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ISRVD_CONFIG", file)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	runtime := NewRuntime()
	s := NewService(ctx, cfg, &docker.DockerService{}, runtime)
	t.Cleanup(func() { awaitClose(t, s.Close()) })
	if _, ok := s.entries["enabled"]; !ok {
		t.Fatal("enabled stored job was not registered")
	}
	if _, ok := s.entries["disabled"]; ok {
		t.Fatal("disabled stored job was registered")
	}
	if len(s.skipped) != 1 || s.skipped[0].ID != "invalid" {
		t.Fatalf("skipped jobs = %v", s.skipped)
	}
	list := s.JobList()
	if len(list) != 4 {
		t.Fatalf("loaded jobs = %d", len(list))
	}
	for _, job := range list {
		switch job.ID {
		case "legacy":
			if job.Type != "DOCKER_CTR" {
				t.Fatalf("legacy container job type = %s", job.Type)
			}
		case "legacy-image":
			if job.Type != "DOCKER_TMP" {
				t.Fatalf("legacy image job type = %s", job.Type)
			}
		}
	}
	reread, err := newStore(root, runtime).JobLoad(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(reread) != len(jobs) {
		t.Fatalf("migrated jobs were not saved: %d", len(reread))
	}
}
