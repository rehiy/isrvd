package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/docker/docker/client"

	"isrvd/pkgs/helper"
)

func configureExec(f *dockerDaemonFake, id, payload string, exitCode int, running bool) {
	f.reply(http.MethodPost, "/containers/"+id+"/exec", fakeReply{Body: `{"Id":"exec-1"}`})
	f.upgrade(stdcopyFrame(1, payload), 0)
	f.reply(http.MethodGet, "/exec/exec-1/json", fakeReply{Body: fmt.Sprintf(`{"Running":%t,"ExitCode":%d}`, running, exitCode)})
}

func TestContainerExecRunBranches(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	configureExec(f, "c1", "hello", 0, false)
	out, err := s.ContainerExecRun(ctx, "c1", "", "echo hello", 10)
	if err != nil || out != "hello" {
		t.Fatalf("ContainerExecRun = %q, %v", out, err)
	}
	body := f.last(http.MethodPost, "/containers/c1/exec").Body
	if !strings.Contains(body, "/bin/sh") || !strings.Contains(body, "echo hello") {
		t.Fatalf("exec create body = %q", body)
	}
	if len(f.requests(http.MethodPost, "/exec/exec-1/start")) == 0 {
		t.Fatal("exec start stream was not requested")
	}
	f.upgrade(stdcopyFrame(2, string([]byte{0xff, 'a'})), 0)
	if out, err := s.ContainerExecRun(ctx, "c1", "/bin/bash", "", 0); err != nil || out != "?a" {
		t.Fatalf("invalid UTF-8 output = %q, %v", out, err)
	}
	f.reply(http.MethodGet, "/exec/exec-1/json", fakeReply{Body: `{"Running":false,"ExitCode":7}`})
	if _, err := s.ContainerExecRun(ctx, "c1", "", "", 0); err == nil || err.Error() != "exit code 7" {
		t.Fatalf("nonzero exit = %v", err)
	}
	var exitErr commandExitError
	if _, _, err := s.containerExecRun(ctx, "c1", "", "", 0); !errors.As(err, &exitErr) || int(exitErr) != 7 {
		t.Fatalf("commandExitError = %v", err)
	}
	f.reply(http.MethodGet, "/exec/exec-1/json", fakeReply{Body: `{"Running":true,"ExitCode":0}`})
	if _, err := s.ContainerExecRun(ctx, "c1", "", "", 0); err == nil || !strings.Contains(err.Error(), "仍在运行") {
		t.Fatalf("running exec = %v", err)
	}
	f.errorReply(http.MethodPost, "/containers/c1/exec", "exec create failed")
	if _, err := s.ContainerExecRun(ctx, "c1", "", "", 0); err == nil {
		t.Fatal("exec create error ignored")
	}
	f.reply(http.MethodPost, "/containers/c1/exec", fakeReply{Body: `{"Id":"exec-1"}`})
	f.upgrade(nil, http.StatusInternalServerError)
	if _, err := s.ContainerExecRun(ctx, "c1", "", "", 0); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("execOutput non-101 = %v", err)
	}
	f.upgrade(stdcopyFrame(1, "ok"), 0)
	f.errorReply(http.MethodGet, "/exec/exec-1/json", "inspect failed")
	if _, err := s.ContainerExecRun(ctx, "c1", "", "", 0); err == nil || !strings.Contains(err.Error(), "inspect failed") {
		t.Fatalf("inspect error = %v", err)
	}
}

func TestExecSessionAndResize(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodPost, "/containers/c1/exec", fakeReply{Body: `{"Id":"exec-1"}`})
	f.upgrade([]byte("shell-ready"), 0)
	session, err := s.ContainerExecAttach(ctx, "c1", "")
	if err != nil || session == nil {
		t.Fatalf("ContainerExecAttach = %+v, %v", session, err)
	}
	buf := make([]byte, 32)
	n, err := session.Read(buf)
	if err != nil && err != io.EOF {
		t.Fatalf("ExecSession.Read: %v", err)
	}
	if string(buf[:n]) != "shell-ready" {
		t.Fatalf("ExecSession.Read = %q", buf[:n])
	}
	if _, err := session.Write([]byte("echo hi\n")); err != nil {
		t.Fatalf("ExecSession.Write: %v", err)
	}
	if err := session.Resize(120, 40); err != nil {
		t.Fatalf("ExecSession.Resize: %v", err)
	}
	if q := f.last(http.MethodPost, "/exec/exec-1/resize").Query; !strings.Contains(q, "w=120") || !strings.Contains(q, "h=40") {
		t.Fatalf("resize query = %q", q)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("ExecSession.Close: %v", err)
	}
	if err := (&ExecSession{client: s, execID: "", closer: func() {}}).Resize(1, 1); err != nil {
		t.Fatalf("Resize without exec id: %v", err)
	}
	if err := (&ExecSession{closer: func() {}}).Resize(1, 1); err != nil {
		t.Fatalf("Resize without client: %v", err)
	}
	f.errorReply(http.MethodPost, "/containers/c1/exec", "attach create failed")
	if _, err := s.ContainerExecAttach(ctx, "c1", "/bin/bash"); err == nil {
		t.Fatal("attach create error ignored")
	}
}

func TestContainerFileHelpers(t *testing.T) {
	for _, tt := range []struct {
		parent, target, want string
	}{
		{"/etc", "", "/etc"},
		{"/etc", "/usr/lib", "/usr/lib"},
		{"/etc", "../usr", "/usr"},
		{"/etc", "ssl/certs", "/etc/ssl/certs"},
	} {
		if got := containerLinkTargetPath(tt.parent, tt.target); got != tt.want {
			t.Fatalf("containerLinkTargetPath(%q,%q) = %q, want %q", tt.parent, tt.target, got, tt.want)
		}
	}
	for _, tt := range []struct {
		in, want string
	}{
		{"", "/"},
		{"/", "/"},
		{".", "."},
		{"/etc/", "/etc/."},
		{"relative", "relative/."},
	} {
		if got := containerDirListPath(tt.in); got != tt.want {
			t.Fatalf("containerDirListPath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	record := func(kind, target, name, size, perm, mtime, link string) string {
		return strings.Join([]string{kind, target, name, size, perm, mtime, link}, "\x00") + "\x00"
	}
	valid := record("f", "f", "app.log", "12", "644", "1700000000.5", "") +
		record("d", "d", "sub", "4096", "755", "1700000000", "") +
		record("l", "d", "link", "7", "777", "1700000000", "/etc")
	result, err := parseDirectoryRecords("/data", valid)
	if err != nil || len(result.Files) != 3 || result.Path != "/data" {
		t.Fatalf("parseDirectoryRecords = %+v, %v", result, err)
	}
	if result.Files[0].Size != 12 || result.Files[0].Mode != "-rw-r--r--" || result.Files[0].ModTime != 1700000000 {
		t.Fatalf("file record = %+v", result.Files[0])
	}
	if !result.Files[1].IsDir || !strings.HasPrefix(result.Files[1].Mode, "d") {
		t.Fatalf("directory record = %+v", result.Files[1])
	}
	if !result.Files[2].IsLink || !result.Files[2].IsDir || result.Files[2].LinkTarget != "/etc" {
		t.Fatalf("link record = %+v", result.Files[2])
	}
	if empty, err := parseDirectoryRecords("/", ""); err != nil || len(empty.Files) != 0 || empty.Path != "/" {
		t.Fatalf("empty output = %+v, %v", empty, err)
	}
	for _, bad := range []string{
		string([]byte{0xff}) + "\x00",
		record("f", "f", "x", "nan", "644", "1", ""),
		record("f", "f", "x", "1", "999", "1", ""),
		record("f", "f", "x", "1", "644", "bad", ""),
		record("f", "f", "", "1", "644", "1", ""),
		record("f", "f", "..", "1", "644", "1", ""),
		record("f", "f", "a/b", "1", "644", "1", ""),
		"f\x00f\x00x",
	} {
		if _, err := parseDirectoryRecords("/", bad); err == nil {
			t.Fatalf("invalid record accepted: %q", bad)
		}
	}
}

func TestContainerFileListAndLinkTargets(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	record := strings.Join([]string{"l", "f", "link", "7", "777", "1", "/etc"}, "\x00") + "\x00"
	configureExec(f, "c1", record, 0, false)
	stat, err := json.Marshal(map[string]any{"name": "etc", "mode": os.ModeDir | 0755, "size": 4096})
	if err != nil {
		t.Fatal(err)
	}
	f.reply(http.MethodHead, "/containers/c1/archive", fakeReply{
		Header: map[string]string{"X-Docker-Container-Path-Stat": base64.StdEncoding.EncodeToString(stat)},
	})
	result, err := s.ContainerFileList(ctx, "c1", "")
	if err != nil || result == nil || len(result.Files) != 1 {
		t.Fatalf("ContainerFileList = %+v, %v", result, err)
	}
	if !result.Files[0].IsLink || !result.Files[0].IsDir || !strings.HasPrefix(result.Files[0].Mode, "d") {
		t.Fatalf("link target resolution = %+v", result.Files[0])
	}
	if q := f.last(http.MethodHead, "/containers/c1/archive").Query; !strings.Contains(q, "path=") {
		t.Fatalf("stat path query = %q", q)
	}
	f.reply(http.MethodHead, "/containers/c1/archive", fakeReply{Status: http.StatusNotFound, Body: `{"message":"missing"}`})
	if got, err := s.ContainerFileList(ctx, "c1", "/data"); err != nil || len(got.Files) != 1 || got.Files[0].IsDir {
		t.Fatalf("unresolvable link = %+v, %v", got, err)
	}
	// BusyBox find 不支持 -printf 时以非零退出码触发降级脚本。
	f.upgrade(stdcopyFrame(1, ""), 0)
	f.reply(http.MethodGet, "/exec/exec-1/json", fakeReply{Body: `{"Running":false,"ExitCode":1}`})
	if _, err := s.ContainerFileList(ctx, "c1", "/data"); err == nil || !strings.Contains(err.Error(), "列出目录失败") {
		t.Fatalf("fallback script error = %v", err)
	}
	if len(f.requests(http.MethodPost, "/containers/c1/exec")) < 2 {
		t.Fatal("BusyBox fallback script was not attempted")
	}
	f.upgrade(nil, http.StatusInternalServerError)
	if _, err := s.ContainerFileList(ctx, "c1", "/data"); err == nil {
		t.Fatal("exec stream error ignored")
	}
}

func containerStatHeader(t *testing.T) string {
	t.Helper()
	stat, err := json.Marshal(map[string]any{"name": "app.conf", "mode": 420, "size": 10})
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(stat)
}

func tarBytes(t *testing.T, name, content string, dir bool) string {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	hdr := &tar.Header{Name: name, Size: int64(len(content)), Mode: 0644}
	if dir {
		hdr.Typeflag = tar.TypeDir
		hdr.Size = 0
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestContainerFileOpenReadAndWrite(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	stat := map[string]string{"X-Docker-Container-Path-Stat": containerStatHeader(t)}
	f.reply(http.MethodGet, "/containers/c1/archive", fakeReply{Body: tarBytes(t, "app.conf", "key=value\n", false), Header: stat})
	reader, size, err := s.ContainerFileOpen(ctx, "c1", "/etc/app.conf")
	if err != nil || size != int64(len("key=value\n")) {
		t.Fatalf("ContainerFileOpen = %d, %v", size, err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != "key=value\n" {
		t.Fatalf("ContainerFileOpen content = %q, %v", data, err)
	}
	if q := f.last(http.MethodGet, "/containers/c1/archive").Query; !strings.Contains(q, "path=") {
		t.Fatalf("archive query = %q", q)
	}
	content, err := s.ContainerFileRead(ctx, "c1", "/etc/app.conf")
	if err != nil || content != "key=value\n" {
		t.Fatalf("ContainerFileRead = %q, %v", content, err)
	}
	f.reply(http.MethodGet, "/containers/c1/archive", fakeReply{Body: tarBytes(t, "binary", string([]byte{0, 1, 2}), false), Header: stat})
	if _, err := s.ContainerFileRead(ctx, "c1", "/etc/binary"); !errors.Is(err, helper.ErrBinary) {
		t.Fatalf("binary file = %v", err)
	}
	f.reply(http.MethodGet, "/containers/c1/archive", fakeReply{Body: tarBytes(t, "dir", "", true), Header: stat})
	if _, _, err := s.ContainerFileOpen(ctx, "c1", "/etc/dir"); err == nil {
		t.Fatal("tar directory entry accepted as a regular file")
	}
	if _, err := s.ContainerFileRead(ctx, "c1", "/etc/dir"); err == nil {
		t.Fatal("ContainerFileRead ignored open failure")
	}
	f.reply(http.MethodGet, "/containers/c1/archive", fakeReply{Body: "not-a-tar", Header: stat})
	if _, _, err := s.ContainerFileOpen(ctx, "c1", "/etc/x"); err == nil {
		t.Fatal("invalid tar accepted")
	}
	f.errorReply(http.MethodGet, "/containers/c1/archive", "download failed")
	if _, _, err := s.ContainerFileOpen(ctx, "c1", "/etc/x"); err == nil || !strings.Contains(err.Error(), "download failed") {
		t.Fatalf("download error = %v", err)
	}
	if err := s.ContainerFileWrite(ctx, "c1", "/etc/app.conf", "updated"); err != nil {
		t.Fatalf("ContainerFileWrite: %v", err)
	}
	upload := f.last(http.MethodPut, "/containers/c1/archive")
	if !strings.Contains(upload.Query, "path=") || !strings.Contains(upload.Body, "app.conf") || !strings.Contains(upload.Body, "updated") {
		t.Fatalf("upload = %q %q", upload.Query, upload.Body)
	}
	if err := s.ContainerFileUpload(ctx, "c1", "/etc", "nested/app.conf", strings.NewReader("x"), 1); err != nil {
		t.Fatalf("nested upload: %v", err)
	}
	if err := s.ContainerFileUpload(ctx, "c1", "/etc", "x", strings.NewReader(""), -1); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("negative size = %v", err)
	}
	f.errorReply(http.MethodPut, "/containers/c1/archive", "upload failed")
	if err := s.ContainerFileWrite(ctx, "c1", "/etc/app.conf", "updated"); err == nil || !strings.Contains(err.Error(), "上传失败") {
		t.Fatalf("upload error = %v", err)
	}
	if err := s.ContainerFileUpload(ctx, "c1", "/etc", "short", strings.NewReader(""), 5); err == nil {
		t.Fatal("short source content accepted")
	}
}

func TestContainerFileCommands(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	configureExec(f, "c1", "", 0, false)
	for name, call := range map[string]func() error{
		"delete":     func() error { return s.ContainerFileDelete(ctx, "c1", "/tmp/a", true) },
		"mkdir":      func() error { return s.ContainerFileMkdir(ctx, "c1", "/tmp/new") },
		"rename":     func() error { return s.ContainerFileRename(ctx, "c1", "/tmp/a", "/tmp/b") },
		"chmod":      func() error { return s.ContainerFileChmod(ctx, "c1", "/tmp/a", "0644") },
		"createOnly": func() error { return s.ContainerFileCreateOnly(ctx, "c1", "/tmp/a", "x") },
	} {
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(f.requests(http.MethodPost, "/containers/c1/exec")) < 5 {
		t.Fatal("file commands did not execute inside the container")
	}
	var cleanup, chmod bool
	for _, req := range f.requests(http.MethodPost, "/containers/c1/exec") {
		cleanup = cleanup || strings.Contains(req.Body, "rm -rf")
		chmod = chmod || strings.Contains(req.Body, "chmod")
	}
	if !cleanup || !chmod {
		t.Fatal("create-only cleanup or chmod command was not executed")
	}
	f.reply(http.MethodGet, "/exec/exec-1/json", fakeReply{Body: `{"Running":false,"ExitCode":1}`})
	for name, call := range map[string]func() error{
		"delete": func() error { return s.ContainerFileDelete(ctx, "c1", "/tmp/a", false) },
		"mkdir":  func() error { return s.ContainerFileMkdir(ctx, "c1", "/tmp/new") },
		"rename": func() error { return s.ContainerFileRename(ctx, "c1", "/tmp/a", "/tmp/b") },
		"chmod":  func() error { return s.ContainerFileChmod(ctx, "c1", "/tmp/a", "0644") },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "失败") {
			t.Fatalf("%s error = %v", name, err)
		}
	}
	f.queueExecInspects(
		fakeReply{Body: `{"Running":false,"ExitCode":0}`},
		fakeReply{Body: `{"Running":false,"ExitCode":73}`},
		fakeReply{Body: `{"Running":false,"ExitCode":0}`},
	)
	if err := s.ContainerFileCreateOnly(ctx, "c1", "/tmp/a", "x"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("conflicting create-only = %v", err)
	}
}

func TestContainerLogsAndStream(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/containers/c1/json", fakeReply{Body: `{"Id":"c1","Config":{"Tty":true}}`})
	f.reply(http.MethodGet, "/containers/c1/logs", fakeReply{Body: "hello\nworld\n"})
	logs, err := s.ContainerLogs(ctx, "c1", "20")
	if err != nil || len(logs) != 1 || logs[0] != "hello\nworld\n" {
		t.Fatalf("ContainerLogs tty = %q, %v", logs, err)
	}
	if q := f.last(http.MethodGet, "/containers/c1/logs").Query; !strings.Contains(q, "tail=20") || !strings.Contains(q, "timestamps=1") {
		t.Fatalf("logs query = %q", q)
	}
	f.reply(http.MethodGet, "/containers/c1/json", fakeReply{Body: `{"Id":"c1"}`})
	f.reply(http.MethodGet, "/containers/c1/logs", fakeReply{Body: string(stdcopyFrame(1, "out"))})
	if logs, err := s.ContainerLogs(ctx, "c1", ""); err != nil || len(logs) != 1 || logs[0] != "out" {
		t.Fatalf("ContainerLogs framed = %q, %v", logs, err)
	}
	if q := f.last(http.MethodGet, "/containers/c1/logs").Query; !strings.Contains(q, "tail=100") {
		t.Fatalf("default tail = %q", q)
	}
	f.errorReply(http.MethodGet, "/containers/c1/json", "inspect failed")
	if _, err := s.ContainerLogs(ctx, "c1", ""); err == nil {
		t.Fatal("inspect error ignored")
	}
	var buf bytes.Buffer
	s.ContainerLogsStream(ctx, &buf, "c1", "")
	if !strings.Contains(buf.String(), "获取容器信息失败") {
		t.Fatalf("stream inspect error = %q", buf.String())
	}
	f.reply(http.MethodGet, "/containers/c1/json", fakeReply{Body: `{"Id":"c1","Config":{"Tty":true}}`})
	f.errorReply(http.MethodGet, "/containers/c1/logs", "logs failed")
	buf.Reset()
	s.ContainerLogsStream(ctx, &buf, "c1", "")
	if !strings.Contains(buf.String(), "获取容器日志失败") {
		t.Fatalf("stream logs error = %q", buf.String())
	}
	f.reply(http.MethodGet, "/containers/c1/logs", fakeReply{Body: string(stdcopyFrame(1, "streamed"))})
	buf.Reset()
	s.ContainerLogsStream(ctx, &buf, "c1", "")
	if !strings.Contains(buf.String(), "streamed") {
		t.Fatalf("stream output = %q", buf.String())
	}
	cancelled, err := LogStream(ctx, &buf, io.NopCloser(strings.NewReader(string(stdcopyFrame(1, "x")))), false, "c1")
	if err != nil || cancelled {
		t.Fatalf("LogStream = %v, %v", cancelled, err)
	}
	if !strings.Contains(buf.String(), "x") {
		t.Fatalf("LogStream output = %q", buf.String())
	}
	ctxCancel, cancel := context.WithCancel(ctx)
	cancel()
	if cancelled, err := LogStream(ctxCancel, &buf, io.NopCloser(strings.NewReader("")), true, "c1"); err != nil || !cancelled {
		t.Fatalf("cancelled LogStream = %v, %v", cancelled, err)
	}
	eventWriter := &eventCapture{}
	LogErrorWrite(eventWriter, "boom")
	if eventWriter.event != "error" || eventWriter.data != "boom" {
		t.Fatalf("LogErrorWrite event = %+v", eventWriter)
	}
	buf.Reset()
	LogErrorWrite(&buf, "boom")
	if buf.String() != "[boom]\n" {
		t.Fatalf("LogErrorWrite text = %q", buf.String())
	}
}

type eventCapture struct {
	event, data string
}

func (w *eventCapture) Write(p []byte) (int, error) { return len(p), nil }
func (w *eventCapture) WriteEvent(event, data string) error {
	w.event, w.data = event, data
	return nil
}

func TestContainerRunScript(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/images/alpine/json", fakeReply{Body: `{"Id":"sha256:a"}`})
	f.reply(http.MethodPost, "/containers/create", fakeReply{Body: `{"Id":"cid"}`})
	f.reply(http.MethodGet, "/containers/cid/logs", fakeReply{Body: string(stdcopyFrame(1, "script output"))})
	f.reply(http.MethodPost, "/containers/cid/wait", fakeReply{Body: `{"StatusCode":0}`})
	out, err := s.ContainerRunScript(ctx, ScriptRunOptions{Image: "alpine", Script: "echo hi"})
	if err != nil || out != "script output" {
		t.Fatalf("ContainerRunScript = %q, %v", out, err)
	}
	create := f.last(http.MethodPost, "/containers/create")
	if !strings.Contains(create.Body, `"NetworkMode":"none"`) || !strings.Contains(create.Body, "/script.sh") {
		t.Fatalf("script container config = %q", create.Body)
	}
	if len(f.requests(http.MethodDelete, "/containers/cid")) == 0 {
		t.Fatal("temporary container was not removed")
	}
	if len(f.requests(http.MethodPut, "/containers/cid/archive")) == 0 {
		t.Fatal("script was not copied into the container")
	}
	f.reply(http.MethodPost, "/containers/cid/wait", fakeReply{Body: `{"StatusCode":3}`})
	if out, err := s.ContainerRunScript(ctx, ScriptRunOptions{Image: "alpine", Script: "exit 3", Shell: "/bin/bash", NamePrefix: "job", ScriptName: "job.sh", Timeout: 10}); err == nil || out != "script output" || !strings.Contains(err.Error(), "脚本退出码 3") {
		t.Fatalf("failing script = %q, %v", out, err)
	}
	f.errorReply(http.MethodGet, "/images/docker.io/library/missing/json", "no image")
	f.reply(http.MethodPost, "/images/create", fakeReply{Body: `{"error":"pull denied"}` + "\n"})
	f.fallback(fakeReply{Status: http.StatusInternalServerError, Body: `{"message":"no image"}`})
	if _, err := s.ContainerRunScript(ctx, ScriptRunOptions{Image: "missing"}); err == nil || !strings.Contains(err.Error(), "不可用") || !strings.Contains(err.Error(), "pull denied") {
		t.Fatalf("invalid image = %v", err)
	}
	f.fallback(fakeReply{Status: http.StatusOK, Body: "{}"})
	f.errorReply(http.MethodPost, "/containers/create", "create failed")
	if _, err := s.ContainerRunScript(ctx, ScriptRunOptions{Image: "alpine"}); err == nil || !strings.Contains(err.Error(), "create failed") {
		t.Fatalf("create failure = %v", err)
	}
}

func TestSelfContainerID(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	var localIP string
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if addrs, err := iface.Addrs(); err == nil {
				for _, addr := range addrs {
					if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.To4() != nil {
						localIP = ipNet.IP.String()
					}
				}
			}
		}
	}
	if localIP == "" {
		t.Skip("no IPv4 interface available")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.SelfContainerID(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled discovery = %v", err)
	}
	f.errorReply(http.MethodGet, "/containers/json", "temporary list error")
	if _, err := s.SelfContainerID(t.Context()); err == nil {
		t.Fatal("discovery failed without reporting an error")
	}
	f.reply(http.MethodGet, "/containers/json", fakeReply{Body: fmt.Sprintf(
		`[{"Id":"self-id","NetworkSettings":{"Networks":{"bridge":{"IPAddress":%q}}}}]`, localIP)})
	f.reply(http.MethodGet, "/containers/self-id/json", fakeReply{Body: `{"Id":"self-id","GraphDriver":{"Data":{}}}`})
	if id, err := s.SelfContainerID(t.Context()); id != "self-id" || err != nil {
		t.Fatalf("SelfContainerID = %q, %v; want self-id (local IP %s)", id, err, localIP)
	}
	f.reply(http.MethodGet, "/containers/json", fakeReply{Body: `[]`})
	if got, err := s.SelfContainerID(t.Context()); got != "self-id" || err != nil {
		t.Fatalf("cached discovery = %q, %v", got, err)
	}
	other, err := NewDockerService(&DockerConfig{Host: "tcp://" + strings.TrimPrefix(f.server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	f.reply(http.MethodGet, "/containers/json", fakeReply{Body: `[]`})
	if got, err := other.SelfContainerID(t.Context()); got != "" || err != nil {
		t.Fatalf("empty discovery = %q, %v", got, err)
	}
	f.errorReply(http.MethodGet, "/containers/json", "unexpected retry after empty discovery")
	if got, err := other.SelfContainerID(t.Context()); got != "" || err != nil {
		t.Fatalf("cached empty discovery = %q, %v", got, err)
	}
}

func TestSelfContainerScanNotFound(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := t.Context()
	mounts := map[string]bool{"/self/upper": true}
	f.reply(http.MethodGet, "/containers/gone/json", fakeReply{Status: http.StatusNotFound, Body: `{"message":"container gone"}`})
	f.reply(http.MethodGet, "/containers/json", fakeReply{Body: `[{"Id":"gone"},{"Id":"target"}]`})
	f.reply(http.MethodGet, "/containers/target/json", fakeReply{Body: `{"Id":"target"}`})
	s.config.ContainerGuard = func(ctx context.Context, s *DockerService, id, _ string) error {
		selfID, err := s.findSelfContainerID(ctx, mounts)
		if selfID != "" {
			t.Fatalf("unexpected self container %q while checking %q", selfID, id)
		}
		return err
	}

	if err := s.ContainerAction(ctx, "target", "remove"); err != nil || len(f.requests(http.MethodDelete, "/containers/target")) != 1 {
		t.Fatalf("unrelated container disappeared; target was not removed: %v", err)
	}

	f.errorReply(http.MethodGet, "/containers/gone/json", "inspect failed")
	if err := s.ContainerAction(ctx, "target", "remove"); err == nil || !strings.Contains(err.Error(), "inspect failed") {
		t.Fatalf("expected inspection failure, got %v", err)
	}

	f.reply(http.MethodGet, "/containers/json", fakeReply{Status: http.StatusNotFound, Body: `{"message":"list endpoint missing"}`})
	if err := s.ContainerAction(ctx, "target", "remove"); err == nil || client.IsErrNotFound(err) || !strings.Contains(err.Error(), "list endpoint missing") {
		t.Fatalf("list failure must not report the target as missing: %v", err)
	}
	if got := len(f.requests(http.MethodDelete, "/containers/target")); got != 1 {
		t.Fatalf("target remove request count = %d, want 1", got)
	}

	f.reply(http.MethodGet, "/containers/target/json", fakeReply{Status: http.StatusNotFound, Body: `{"message":"target gone"}`})
	if err := s.ContainerAction(ctx, "target", "remove"); !client.IsErrNotFound(err) {
		t.Fatalf("target not-found classification was lost: %v", err)
	}
}
