package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"isrvd/server/config"
)

func newWebsshService(t *testing.T) (*Service, string, string) {
	t.Helper()
	workDir := t.TempDir()
	s := &Service{
		hostStore:       newTestStore(t, "hosts.yml", "sftp-material", hostPrepare),
		credentialStore: newTestStore(t, "credentials.yml", "sftp-material", credentialPrepare),
	}
	addr := startSSHFake(t, workDir)
	host, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "local", Addr: addr, User: "tester", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return s, host.ID, workDir
}

func TestSFTPConnectionBranches(t *testing.T) {
	s, hostID, _ := newWebsshService(t)
	ctx := context.Background()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.withSFTP(cancelled, hostID, func(*sftp.Client) error { return nil }); err == nil {
		t.Fatal("canceled context accepted")
	}
	if err := s.withSFTP(ctx, "missing", func(*sftp.Client) error { return nil }); err == nil {
		t.Fatal("unknown host accepted")
	}
	if err := s.withSFTP(ctx, hostID, func(*sftp.Client) error { return errors.New("inner error") }); err == nil || err.Error() != "inner error" {
		t.Fatalf("inner error = %v", err)
	}
	if _, err := s.hostOption("missing"); err == nil {
		t.Fatal("unknown host option accepted")
	}
	if _, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "bad", Addr: "127.0.0.1:1"}); err != nil {
		t.Fatal(err)
	}
	bad := s.HostList()[1].ID
	if _, _, err := s.sftpConnect(ctx, bad); err == nil {
		t.Fatal("host without credentials accepted")
	}
	keyHost, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "key", Addr: "127.0.0.1:1", User: "tester", PrivateKey: "not-a-key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.sftpConnect(ctx, keyHost.ID); err == nil {
		t.Fatal("invalid private key accepted")
	}
	wrong, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "wrong", Addr: s.HostInspect(hostID).Addr, User: "tester", Password: "wrong"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.sftpConnect(ctx, wrong.ID); err == nil {
		t.Fatal("wrong password accepted")
	}
	noPort, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "no-port", Addr: "127.0.0.1", User: "tester", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.sftpConnect(ctx, noPort.ID); err == nil {
		t.Fatal("unreachable default port accepted")
	}
	credential, err := s.CredentialCreate(context.Background(), &CredentialUpsertRequest{Name: "main", User: "tester", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	withCred, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "credential", Addr: s.HostInspect(hostID).Addr, CredentialID: credential.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.sftpConnect(ctx, withCred.ID); err != nil {
		t.Fatalf("credential-based connection = %v", err)
	}
	if got := s.HostList(); len(got) != 6 || got[0].CredentialName != "" {
		t.Fatalf("HostList = %d entries", len(got))
	}
	if _, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "missing-cred", Addr: "127.0.0.1:22", CredentialID: "missing"}); err == nil {
		t.Fatal("unknown credential accepted")
	}
}

func TestSFTPFileOperations(t *testing.T) {
	s, hostID, dir := newWebsshService(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello world"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "nested.txt"), []byte("nested"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("hello.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	list, err := s.SFTPList(ctx, hostID, "")
	if err != nil || list == nil || len(list.Files) != 3 {
		t.Fatalf("SFTPList = %+v, %v", list, err)
	}
	var link bool
	for _, file := range list.Files {
		if file.IsLink && file.Name == "link.txt" && file.LinkTarget != "" {
			link = true
		}
	}
	if !link {
		t.Fatalf("symlink info missing: %+v", list.Files)
	}
	if _, err := s.SFTPList(ctx, hostID, "missing-dir"); err == nil || !strings.Contains(err.Error(), "读取目录失败") {
		t.Fatalf("SFTPList error = %v", err)
	}
	if _, err := s.SFTPList(cancelledContext(), hostID, ""); err == nil {
		t.Fatal("canceled SFTPList accepted")
	}
	file, size, err := s.SFTPOpen(ctx, hostID, filepath.Join(dir, "hello.txt"))
	if err != nil || size != 11 {
		t.Fatalf("SFTPOpen = %v, %d, %v", file, size, err)
	}
	stream, ok := file.(io.WriterTo)
	if !ok {
		t.Fatal("SFTPOpen lost concurrent WriteTo support")
	}
	var body strings.Builder
	if n, err := stream.WriteTo(&body); err != nil || n != size || body.String() != "hello world" {
		t.Fatalf("SFTPOpen content = %q, %d, %v", body.String(), n, err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SFTPOpen(ctx, hostID, filepath.Join(dir, "sub")); err == nil {
		t.Fatal("directory opened as a file")
	}
	if _, _, err := s.SFTPOpen(ctx, hostID, filepath.Join(dir, "missing")); err == nil || !strings.Contains(err.Error(), "打开文件失败") {
		t.Fatalf("SFTPOpen error = %v", err)
	}
	if text, err := s.SFTPRead(ctx, hostID, filepath.Join(dir, "hello.txt")); err != nil || text != "hello world" {
		t.Fatalf("SFTPRead = %q, %v", text, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "binary.bin"), []byte{0, 1, 2}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SFTPRead(ctx, hostID, filepath.Join(dir, "binary.bin")); err == nil {
		t.Fatal("binary file read as text")
	}
	newFile := filepath.Join(dir, "new.txt")
	if err := s.SFTPCreateOnly(ctx, hostID, newFile, "created"); err != nil {
		t.Fatalf("SFTPCreateOnly: %v", err)
	}
	if text, err := s.SFTPRead(ctx, hostID, newFile); err != nil || text != "created" {
		t.Fatalf("created content = %q, %v", text, err)
	}
	if err := s.SFTPCreateOnly(ctx, hostID, newFile, "duplicate"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate create = %v", err)
	}
	if err := s.SFTPWrite(ctx, hostID, newFile, "overwrite"); err != nil {
		t.Fatalf("SFTPWrite: %v", err)
	}
	if text, err := s.SFTPRead(ctx, hostID, newFile); err != nil || text != "overwrite" {
		t.Fatalf("overwritten content = %q, %v", text, err)
	}
	if err := s.SFTPUpload(ctx, hostID, dir, strings.NewReader("uploaded"), "upload/deep/file.txt", 8); err != nil {
		t.Fatalf("SFTPUpload: %v", err)
	}
	if text, err := s.SFTPRead(ctx, hostID, filepath.Join(dir, "upload", "deep", "file.txt")); err != nil || text != "uploaded" {
		t.Fatalf("uploaded content = %q, %v", text, err)
	}
	if err := s.SFTPUpload(ctx, hostID, dir, strings.NewReader("short"), "short.txt", 100); err == nil || !strings.Contains(err.Error(), "写入文件失败") {
		t.Fatalf("size mismatch = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "short.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged file was not cleaned: %v", err)
	}
	if err := s.SFTPUpload(ctx, hostID, dir, strings.NewReader(strings.Repeat("x", 40<<10)), "large.bin", 40<<10); err != nil {
		t.Fatalf("large upload = %v", err)
	}
	if err := s.SFTPChmod(ctx, hostID, newFile, 0600); err != nil {
		t.Fatalf("SFTPChmod: %v", err)
	}
	if err := s.SFTPChmod(ctx, hostID, filepath.Join(dir, "missing"), 0600); err == nil {
		t.Fatal("chmod on missing file accepted")
	}
	if err := s.SFTPChown(ctx, hostID, newFile, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("SFTPChown: %v", err)
	}
	if err := s.SFTPMkdir(ctx, hostID, filepath.Join(dir, "a/b/c")); err != nil {
		t.Fatalf("SFTPMkdir: %v", err)
	}
	if err := s.SFTPRename(ctx, hostID, newFile, filepath.Join(dir, "renamed.txt")); err != nil {
		t.Fatalf("SFTPRename: %v", err)
	}
	if err := s.SFTPRename(ctx, hostID, filepath.Join(dir, "missing"), filepath.Join(dir, "x")); err == nil {
		t.Fatal("rename of missing file accepted")
	}
	if err := s.SFTPDelete(ctx, hostID, filepath.Join(dir, "renamed.txt"), false); err != nil {
		t.Fatalf("SFTPDelete: %v", err)
	}
	if err := s.SFTPDelete(ctx, hostID, filepath.Join(dir, "a"), true); err != nil {
		t.Fatalf("recursive SFTPDelete: %v", err)
	}
	if err := s.SFTPDelete(ctx, hostID, filepath.Join(dir, "missing"), false); err == nil {
		t.Fatal("delete of missing file accepted")
	}
	sizeTotal, err := s.SFTPDirSize(ctx, hostID, dir)
	if err != nil || sizeTotal < 11+6+8+40<<10 {
		t.Fatalf("SFTPDirSize = %d, %v", sizeTotal, err)
	}
	if size, err := s.SFTPDirSize(ctx, hostID, filepath.Join(dir, "missing")); err != nil && size != 0 {
		t.Fatalf("SFTPDirSize on missing dir = %d, %v", size, err)
	}
}

func cancelledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestSFTPTransportIdleAndDeadlines(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	transport := &sftpTransport{Conn: a, idleTimeout: 20 * time.Millisecond}
	if err := transport.startIdleTimeout(); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = b.Write([]byte("ok")) }()
	buf := make([]byte, 2)
	if _, err := io.ReadFull(transport, buf); err != nil || string(buf) != "ok" {
		t.Fatalf("transport read = %q, %v", buf, err)
	}
	go func() { _, _ = transport.Write([]byte("out")) }()
	if _, err := io.ReadFull(b, make([]byte, 3)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	_ = transport.SetDeadline(time.Now().Add(-time.Second))
	_ = transport.SetReadDeadline(time.Time{})
	_ = transport.SetWriteDeadline(time.Time{})
	closed := &sftpTransport{Conn: a}
	if err := closed.startIdleTimeout(); err != nil {
		t.Fatal(err)
	}
	if !closed.ready.Load() {
		t.Fatal("idle timeout did not mark the transport as ready")
	}
}

func TestSSHFakeRejectsUnsupportedChannel(t *testing.T) {
	s, hostID, _ := newWebsshService(t)
	addr := s.HostInspect(hostID).Addr
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client, _, reqs, err := ssh.NewClientConn(conn, addr, &ssh.ClientConfig{
		User: "tester", Auth: []ssh.AuthMethod{ssh.Password("secret")}, HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	go ssh.DiscardRequests(reqs)
	if _, _, err := client.OpenChannel("tcpip-forward", nil); err == nil {
		t.Fatal("unsupported channel accepted")
	}
	channel, requests, err := client.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := channel.SendRequest("exec", true, ssh.Marshal(struct{ Command string }{"echo hi"})); err != nil || ok {
		t.Fatalf("exec request = %v, %v", ok, err)
	}
	go ssh.DiscardRequests(requests)
	_ = channel.Close()
}

func TestNewServiceMigratesEncryptedStore(t *testing.T) {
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
	t.Cleanup(func() {
		_ = config.Close()
		config.Publish(previous)
	})
	service, err := NewService()
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := service.CredentialCreate(context.Background(), &CredentialUpsertRequest{Name: "main", User: "tester", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.HostCreate(context.Background(), &HostUpsertRequest{Name: "local", Addr: "127.0.0.1:22", User: "tester", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"host.yml", "cred.yml"} {
		if err := os.Rename(filepath.Join(dir, "remote-"+name), filepath.Join(dir, "webssh-"+name)); err != nil {
			t.Fatal(err)
		}
	}
	// 运行期重新构造服务不触发迁移。
	if before, err := NewService(); err != nil || len(before.HostList()) != 0 || len(before.CredentialList()) != 0 {
		t.Fatal("运行期迁移了旧数据")
	}
	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	// 恢复旧版配置，模拟从仍使用 webssh 文件的版本升级。
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewService()
	if err != nil {
		t.Fatalf("NewService(reload): %v", err)
	}
	if len(reloaded.HostList()) != 1 || len(reloaded.CredentialList()) != 1 {
		t.Fatal("encrypted entries were not reloaded")
	}
	if opt, err := reloaded.hostOption(reloaded.HostList()[0].ID); err != nil || opt.Password != "secret" {
		t.Fatalf("decrypted password = %+v, %v", opt, err)
	}
	if cred := reloaded.CredentialInspect(reloaded.CredentialList()[0].ID); cred == nil || cred.Password != "secret" {
		t.Fatal("migrated credential failed to decrypt")
	}
	for _, name := range []string{"host.yml", "cred.yml"} {
		old, err := os.ReadFile(filepath.Join(dir, "webssh-"+name))
		if err != nil {
			t.Fatal(err)
		}
		current, err := os.ReadFile(filepath.Join(dir, "remote-"+name))
		if err != nil || string(old) != string(current) {
			t.Fatalf("encrypted %s was changed: %v", name, err)
		}
	}
}

func TestRemoveSFTPTempBranches(t *testing.T) {
	s, hostID, dir := newWebsshService(t)
	ctx := context.Background()
	conn, closeConn, err := s.sftpConnect(ctx, hostID)
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn()
	s.removeSFTPTemp(ctx, hostID, conn, filepath.Join(dir, "missing-staged"))
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	s.removeSFTPTemp(cancelled, hostID, conn, filepath.Join(dir, "missing-staged"))
	staged := filepath.Join(dir, "staged.tmp")
	if err := os.WriteFile(staged, []byte("staged"), 0600); err != nil {
		t.Fatal(err)
	}
	s.removeSFTPTemp(ctx, hostID, conn, staged)
	if _, err := os.Stat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged file was not removed: %v", err)
	}
}
