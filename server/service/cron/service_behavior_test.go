package cron

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

func newCronService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	content := fmt.Sprintf(`schema:
  version: 2
server:
  listenAddr: ":8080"
  rootDirectory: %q
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`, dir)
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	t.Setenv("ISRVD_CONFIG", "file://"+file)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	snapshot := &config.Snapshot{
		Server: &config.ServerConfig{RootDirectory: t.TempDir()},
		Notify: &config.NotifyConfig{},
	}
	s := NewService(context.Background(), snapshot, nil, NewRuntime())
	t.Cleanup(func() {
		select {
		case <-s.Close():
		case <-time.After(5 * time.Second):
			t.Error("cron service did not close")
		}
		_ = config.Close()
		config.Publish(previous)
	})
	return s
}

func TestCronJobLifecycle(t *testing.T) {
	s := newCronService(t)
	if got := s.JobList(); len(got) != 0 {
		t.Fatalf("initial jobs = %+v", got)
	}
	types := s.AvailableTypes()
	if len(types) != 2 || types[0].Value != "SHELL" && runtime.GOOS != "windows" {
		t.Fatalf("AvailableTypes = %+v", types)
	}
	for _, job := range []*Job{
		nil,
		{},
		{ID: "a"},
		{ID: "a", Name: "n"},
		{ID: "a", Name: "n", Schedule: "bad"},
		{ID: "a", Name: "n", Schedule: "0 3 * * *", Type: "DOCKER_TMP"},
		{ID: "a", Name: "n", Schedule: "0 3 * * *", Type: "SHELL"},
	} {
		if err := s.validateJob(job); err == nil {
			t.Fatalf("validateJob(%+v) accepted", job)
		}
	}
	if cloneJob(nil) != nil {
		t.Fatal("cloneJob(nil) != nil")
	}
	req := JobUpsertRequest{
		Name: "echo", Schedule: "0 3 * * *", Type: "SHELL", Content: "echo cron-ok",
		WorkDir: "work", Description: "demo", Enabled: true, Timeout: 5,
	}
	created, err := s.JobCreateFromRequest(context.Background(), req)
	if err != nil || created == nil || created.ID == "" || !filepath.IsAbs(created.WorkDir) {
		t.Fatalf("JobCreateFromRequest = %+v, %v", created, err)
	}
	list := s.JobList()
	if len(list) != 1 || !list[0].Registered || list[0].RuntimeStatus != "scheduled" || list[0].EntryID == 0 || list[0].NextRun == nil {
		t.Fatalf("JobList = %+v", list[0])
	}
	if err := s.JobCreate(context.Background(), &Job{ID: created.ID, Name: "dup", Schedule: "0 3 * * *", Type: "SHELL", Content: "x"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate create = %v", err)
	}
	if _, err := s.JobUpdateFromRequest(context.Background(), "", req); err == nil {
		t.Fatal("empty update ID accepted")
	}
	req.Name, req.Description, req.Enabled = "renamed", "changed", false
	updated, err := s.JobUpdateFromRequest(context.Background(), created.ID, req)
	if err != nil || updated.Name != "renamed" || updated.Enabled {
		t.Fatalf("JobUpdateFromRequest = %+v, %v", updated, err)
	}
	if list := s.JobList(); len(list) != 1 || list[0].Registered || list[0].RuntimeStatus != "disabled" {
		t.Fatalf("JobList after disable = %+v", list[0])
	}
	if _, err := s.JobUpdateFromRequest(context.Background(), "missing", req); err == nil {
		t.Fatal("missing update accepted")
	}
	if err := s.JobStatusPatch(context.Background(), "missing", true); err == nil {
		t.Fatal("missing status patch accepted")
	}
	if err := s.JobStatusPatch(context.Background(), created.ID, false); err != nil {
		t.Fatalf("noop status patch: %v", err)
	}
	if err := s.JobStatusPatch(context.Background(), created.ID, true); err != nil {
		t.Fatalf("status patch: %v", err)
	}
	if list := s.JobList(); !list[0].Registered || list[0].RuntimeStatus != "scheduled" {
		t.Fatalf("JobList after enable = %+v", list[0])
	}
	if err := os.MkdirAll(created.WorkDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := s.JobRun(created.ID); err != nil {
		t.Fatalf("JobRun: %v", err)
	}
	// 同一任务运行期间再次触发会被跨代防重逻辑拒绝或排队
	_ = s.JobRun(created.ID)
	deadline := time.Now().Add(5 * time.Second)
	for len(s.JobLogs(created.ID, 0)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	logs := s.JobLogs(created.ID, 1000)
	if len(logs) == 0 || !strings.Contains(logs[0].Output, "cron-ok") || !logs[0].Success {
		t.Fatalf("JobLogs = %+v", logs)
	}
	if got := s.JobLogs("", 10); len(got) != 0 {
		t.Fatal("empty job id returned logs")
	}
	if err := s.JobStatusPatch(context.Background(), created.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.JobDelete(context.Background(), created.ID); err != nil {
		t.Fatalf("JobDelete: %v", err)
	}
	if err := s.JobDelete(context.Background(), created.ID); err == nil {
		t.Fatal("duplicate delete accepted")
	}
	if len(s.JobList()) != 0 {
		t.Fatal("job was not deleted")
	}
	if err := s.JobUpdate(context.Background(), &Job{ID: "missing", Name: "x", Schedule: "0 3 * * *", Type: "SHELL", Content: "x"}); err == nil {
		t.Fatal("missing job update accepted")
	}
	if err := s.JobCreate(context.Background(), &Job{ID: "bad", Name: "x", Schedule: "bad", Type: "SHELL", Content: "x"}); err == nil {
		t.Fatal("invalid schedule accepted")
	}
}

func TestCronExecutorHelpers(t *testing.T) {
	buf := &jobOutputBuffer{}
	if n, err := buf.Write([]byte("small")); err != nil || n != 5 || buf.String() != "small" {
		t.Fatalf("jobOutputBuffer = %d, %v, %q", n, err, buf.String())
	}
	if _, err := buf.Write(make([]byte, maxStoredJobOutputBytes)); err != nil {
		t.Fatal(err)
	}
	if !buf.truncated || !strings.Contains(buf.String(), jobOutputTruncatedMark) {
		t.Fatal("large output was not truncated")
	}
	if got := normalizeScriptContent("a\r\nb\rc\n"); got != "a\nb\nc\n" && runtime.GOOS != "windows" {
		t.Fatalf("normalizeScriptContent = %q", got)
	}
	if got := truncateJobOutput(strings.Repeat("中", maxStoredJobOutputBytes)); len([]rune(got)) > maxStoredJobOutputBytes || !strings.Contains(got, jobOutputTruncatedMark) {
		t.Fatal("truncateJobOutput did not respect UTF-8 boundaries")
	}
	if got := truncateJobOutput(string([]byte{0xff}) + "abc"); !strings.Contains(got, "?") {
		t.Fatal("invalid UTF-8 was not replaced")
	}
	vols := parseVolumeLines("\n /host:/data \n /other:/app:ro \n invalid \n /x:/y:rw \n")
	if len(vols) != 3 || !vols[1].ReadOnly || vols[0].Source != "/host" || vols[2].ReadOnly {
		t.Fatalf("parseVolumeLines = %+v", vols)
	}
	path, err := writeTempScript("isrvd-cron-test-*", "line1\r\nline2")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "line1") {
		t.Fatalf("writeTempScript = %q, %v", data, err)
	}
	_ = os.Remove(path)
	for _, job := range []*Job{
		{Type: "SHELL", Content: "echo local-ok"},
		{Type: "EXEC", Content: "echo exec-ok"},
		{Type: "SHELL", Content: "#!/bin/sh\necho shebang-ok"},
		{Type: "EXEC", Content: "  "},
		{Type: "UNKNOWN", Content: "x"},
		{Type: "EXEC", Content: "sleep 5", Timeout: 1},
	} {
		out, err := runLocalJob(context.Background(), job)
		switch job.Type {
		case "EXEC":
			if job.Content == "  " && (err == nil || !strings.Contains(err.Error(), "不能为空")) {
				t.Fatalf("empty exec = %v", err)
			}
			if job.Timeout > 0 && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timeout exec = %v", err)
			}
		case "UNKNOWN":
			if err == nil || !strings.Contains(err.Error(), "unsupported") {
				t.Fatalf("unknown type = %v", err)
			}
		default:
			if err != nil || (!strings.Contains(out, "ok")) {
				t.Fatalf("runLocalJob(%s) = %q, %v", job.Type, out, err)
			}
		}
	}
	s := &Service{}
	if _, err := s.runDockerJob(context.Background(), &Job{Type: "DOCKER_TMP", Image: "alpine"}); err == nil || !strings.Contains(err.Error(), "Docker 服务未启用") {
		t.Fatalf("runDockerJob without docker = %v", err)
	}
	if _, err := (&Service{docker: &docker.DockerService{}}).runDockerJob(context.Background(), &Job{Type: "DOCKER_OTHER"}); err == nil || !strings.Contains(err.Error(), "未知的 Docker 任务类型") {
		t.Fatalf("unknown docker job type = %v", err)
	}
	if next := nextCronCleanTime(); next.Hour() != 0 || next.Minute() != 5 || !next.After(time.Now()) {
		t.Fatalf("nextCronCleanTime = %v", next)
	}
}

func TestCronStoreAndRunPreparation(t *testing.T) {
	s := newCronService(t)
	if jobs, err := s.store.JobLoad(context.Background()); err != nil || len(jobs) != 0 {
		t.Fatalf("JobLoad = %+v, %v", jobs, err)
	}
	if err := s.store.JobSave(context.Background(), []*Job{nil, {ID: "persisted", Name: "p", Schedule: "0 3 * * *", Type: "SHELL", Content: "true"}}); err != nil {
		t.Fatalf("JobSave: %v", err)
	}
	loaded, err := s.store.JobLoad(context.Background())
	if err != nil || len(loaded) != 1 || loaded[0].ID != "persisted" {
		t.Fatalf("JobLoad = %+v, %v", loaded, err)
	}
	s.store.AppendJobLog(nil)
	s.store.AppendJobLog(&JobLog{})
	s.store.AppendJobLog(&JobLog{JobID: "persisted", JobName: "p", Output: strings.Repeat("x", maxStoredJobOutputBytes+10), Success: true})
	s.store.CleanOld()
	if got := s.store.JobLogLoad("", 10); got != nil {
		t.Fatal("empty id returned logs")
	}
	if got := s.store.JobLogLoad("persisted", 0); got != nil {
		t.Fatal("zero limit returned logs")
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(s.store.JobLogLoad("persisted", 10)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := s.store.JobLogLoad("persisted", 10); len(got) != 1 || len(got[0].Output) > maxStoredJobOutputBytes+len(jobOutputTruncatedMark) {
		t.Fatalf("JobLogLoad = %+v", got)
	}
	run, err := s.prepareRun("missing", nil)
	if err == nil || run != nil {
		t.Fatalf("missing run = %+v, %v", run, err)
	}
	run, err = s.prepareRun("persisted", nil)
	if err == nil || run != nil {
		t.Fatal("job not registered in generation accepted")
	}
	// 关闭后所有运行准备与写入都应被拒绝
	select {
	case <-s.Close():
	case <-time.After(5 * time.Second):
		t.Fatal("Close timed out")
	}
	if _, err := s.prepareRun("persisted", nil); err == nil {
		t.Fatal("closed service accepted a run")
	}
	if err := s.JobCreate(context.Background(), &Job{ID: "x", Name: "x", Schedule: "0 3 * * *", Type: "SHELL", Content: "x"}); err == nil {
		t.Fatal("closed service accepted a create")
	}
	if err := s.JobDelete(context.Background(), "persisted"); err == nil {
		t.Fatal("closed service accepted a delete")
	}
	if err := s.JobStatusPatch(context.Background(), "persisted", true); err == nil {
		t.Fatal("closed service accepted a status patch")
	}
	if err := s.JobUpdate(context.Background(), &Job{ID: "persisted", Name: "x", Schedule: "0 3 * * *", Type: "SHELL", Content: "x"}); err == nil {
		t.Fatal("closed service accepted an update")
	}
	select {
	case <-s.Close():
	default:
		t.Fatal("Close is not idempotent")
	}
}
