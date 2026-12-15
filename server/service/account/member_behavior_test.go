package account

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rehiy/libgo/secure"

	"isrvd/server/config"
)

const accountSecrets = `  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`

func initAccountConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	hash, err := secure.BcryptHash("secret")
	if err != nil {
		t.Fatal(err)
	}
	content := fmt.Sprintf(`schema:
  version: 2
server:
  listenAddr: ":8080"
  rootDirectory: %q
%spassword:
  minLength: 6
members:
  - username: alice
    password: %q
    founder: true
    homeDirectory: alice
  - username: bob
    password: %q
    homeDirectory: bob
`, dir, accountSecrets, hash, hash)
	file := filepath.Join(dir, "config.yml")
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
		select {
		case <-config.ReloadCh:
		default:
		}
	})
	return dir
}

func TestMemberListInspectAndInfoBuild(t *testing.T) {
	dir := initAccountConfig(t)
	s := &Service{}
	list := s.MemberList()
	if len(list) != 2 || list[0].Username != "alice" || !list[0].Founder || list[1].Username != "bob" {
		t.Fatalf("MemberList = %+v", list)
	}
	if list[1].Permissions == nil || len(list[1].Permissions) != 0 {
		t.Fatal("permissions were not normalized")
	}
	if got := s.MemberInspect("alice"); got == nil || got.HomeDirectory != filepath.Join(dir, "alice") {
		t.Fatalf("MemberInspect = %+v", got)
	}
	if s.MemberInspect("missing") != nil {
		t.Fatal("unknown member returned info")
	}
	twoFactor := &config.MemberConfig{
		Username: "carol", TwoFactor: &config.TwoFactorConfig{TOTP: &config.TOTPConfig{Enabled: true, Secret: "SECRET"}},
	}
	info := s.memberInfoBuild(twoFactor)
	if info.TwoFactor == nil || info.TwoFactor.TOTP == nil || info.TwoFactor.TOTP.Secret != "SECRET" {
		t.Fatalf("memberInfoBuild = %+v", info)
	}
	if info.TwoFactor.TOTP == twoFactor.TwoFactor.TOTP {
		t.Fatal("TOTP config was not copied")
	}
	if got := s.memberInfoBuild(&config.MemberConfig{Username: "dave", TwoFactor: &config.TwoFactorConfig{}}); got.TwoFactor == nil || got.TwoFactor.TOTP != nil {
		t.Fatalf("empty two factor = %+v", got.TwoFactor)
	}
}

func TestHomeDirEnsureBranches(t *testing.T) {
	dir := initAccountConfig(t)
	s := &Service{}
	if home, created, err := s.homeDirEnsure("", "eve"); err != nil || !created || home != filepath.Join(dir, "eve") {
		t.Fatalf("default home = %q, %v, %v", home, created, err)
	}
	if home, created, err := s.homeDirEnsure("", "eve"); err != nil || created || home != filepath.Join(dir, "eve") {
		t.Fatalf("existing home = %q, %v, %v", home, created, err)
	}
	absolute := filepath.Join(t.TempDir(), "absolute")
	if home, created, err := s.homeDirEnsure(absolute, "eve"); err != nil || !created || home != absolute {
		t.Fatalf("absolute home = %q, %v, %v", home, created, err)
	}
	file := filepath.Join(dir, "file-home")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.homeDirEnsure(file, "eve"); err == nil || !strings.Contains(err.Error(), "不是目录") {
		t.Fatalf("file home = %v", err)
	}
	blocked := filepath.Join(file, "child")
	if _, _, err := s.homeDirEnsure(blocked, "eve"); err == nil {
		t.Fatal("home under a regular file was created")
	}
}

func TestMemberCreateUpdateDeleteAndPasswordChange(t *testing.T) {
	dir := initAccountConfig(t)
	s := &Service{}
	for _, tt := range []struct {
		req  MemberUpsertRequest
		want error
	}{
		{MemberUpsertRequest{Password: "abcdef"}, ErrInvalidRequest},
		{MemberUpsertRequest{Username: "alice", Password: "abcdef"}, ErrMemberExists},
		{MemberUpsertRequest{Username: "carol", Password: "short"}, nil},
	} {
		err := s.MemberCreate(context.Background(), tt.req)
		if tt.want != nil {
			if !errors.Is(err, tt.want) {
				t.Fatalf("MemberCreate(%+v) = %v, want %v", tt.req, err, tt.want)
			}
		} else if err == nil || !strings.Contains(err.Error(), "密码长度不能少于") {
			t.Fatalf("short password = %v", err)
		}
	}
	newHome := filepath.Join(dir, "carol-home")
	if err := s.MemberCreate(context.Background(), MemberUpsertRequest{
		Username: "carol", Password: "abcdef", HomeDirectory: newHome,
		Description: "demo", Permissions: []string{"GET /api/system/config"},
	}); err != nil {
		t.Fatalf("MemberCreate: %v", err)
	}
	if _, err := os.Stat(newHome); err != nil {
		t.Fatalf("home was not created: %v", err)
	}
	carol := config.Current().Members["carol"]
	if carol == nil || !secure.IsBcrypt(carol.Password) || carol.Description != "demo" || carol.HomeDirectory != newHome || len(carol.Permissions) != 1 {
		t.Fatalf("created member = %+v", carol)
	}
	if err := s.MemberCreate(context.Background(), MemberUpsertRequest{Username: "carol", Password: "abcdef"}); !errors.Is(err, ErrMemberExists) {
		t.Fatalf("duplicate = %v", err)
	}
	if err := s.MemberUpdate(context.Background(), "missing", MemberUpsertRequest{}); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing update = %v", err)
	}
	if err := s.MemberUpdate(context.Background(), "alice", MemberUpsertRequest{}); !errors.Is(err, ErrFounderProtected) {
		t.Fatalf("founder update = %v", err)
	}
	if err := s.MemberUpdate(context.Background(), "carol", MemberUpsertRequest{Password: "x"}); err == nil || !strings.Contains(err.Error(), "密码长度不能少于") {
		t.Fatalf("short update password = %v", err)
	}
	if err := s.MemberUpdate(context.Background(), "carol", MemberUpsertRequest{Description: "changed", Password: "ghijkl"}); err != nil {
		t.Fatalf("MemberUpdate: %v", err)
	}
	carol = config.Current().Members["carol"]
	if carol.Description != "changed" || !secure.BcryptVerify("ghijkl", carol.Password) || len(carol.Permissions) != 0 {
		t.Fatalf("updated member = %+v", carol)
	}
	if err := s.MemberUpdate(context.Background(), "carol", MemberUpsertRequest{Description: "kept"}); err != nil {
		t.Fatalf("update without password: %v", err)
	}
	if !secure.BcryptVerify("ghijkl", config.Current().Members["carol"].Password) {
		t.Fatal("password was dropped when omitted")
	}
	if err := s.PasswordChange(context.Background(), "missing", ChangePasswordRequest{}); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing password change = %v", err)
	}
	for _, tt := range []struct {
		req  ChangePasswordRequest
		want string
	}{
		{ChangePasswordRequest{NewPassword: "abcdef"}, "请输入原密码"},
		{ChangePasswordRequest{OldPassword: "wrong", NewPassword: "abcdef"}, "原密码错误"},
		{ChangePasswordRequest{OldPassword: "ghijkl", NewPassword: "x"}, "密码长度不能少于"},
	} {
		if err := s.PasswordChange(context.Background(), "carol", tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("PasswordChange(%+v) = %v, want %q", tt.req, err, tt.want)
		}
	}
	if err := s.PasswordChange(context.Background(), "carol", ChangePasswordRequest{OldPassword: "ghijkl", NewPassword: "mnopqr"}); err != nil {
		t.Fatalf("PasswordChange: %v", err)
	}
	if !secure.BcryptVerify("mnopqr", config.Current().Members["carol"].Password) {
		t.Fatal("new password was not persisted")
	}
	if err := s.MemberDelete(context.Background(), "missing"); err == nil || !errors.Is(err, ErrMemberNotFound) && !strings.Contains(err.Error(), ErrMemberNotFound.Error()) {
		t.Fatalf("missing delete = %v", err)
	}
	if err := s.MemberDelete(context.Background(), "alice"); err == nil || !strings.Contains(err.Error(), ErrFounderProtected.Error()) {
		t.Fatalf("founder delete = %v", err)
	}
	if err := s.MemberDelete(context.Background(), "carol"); err != nil {
		t.Fatalf("MemberDelete: %v", err)
	}
	if config.Current().Members["carol"] != nil {
		t.Fatal("member was not removed")
	}
}

func TestMemberCreateHomeRollback(t *testing.T) {
	dir := initAccountConfig(t)
	s := &Service{}
	// home 路径不是目录时，创建流程在写配置前失败，不留下成员记录
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.MemberCreate(context.Background(), MemberUpsertRequest{Username: "dana", Password: "abcdef", HomeDirectory: file}); err == nil || !strings.Contains(err.Error(), "创建 home 目录失败") {
		t.Fatalf("invalid home = %v", err)
	}
	if config.Current().Members["dana"] != nil {
		t.Fatal("failed create left a member behind")
	}
}

func TestTOTPStatusEnableAndDisable(t *testing.T) {
	initAccountConfig(t)
	s := &Service{}
	if s.TOTPEnabled(nil) || s.TOTPEnabled(&config.MemberConfig{}) || s.TOTPEnabled(&config.MemberConfig{TwoFactor: &config.TwoFactorConfig{}}) {
		t.Fatal("nil TOTP config reported enabled")
	}
	if _, err := s.TwoFactorStatus("missing"); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing status = %v", err)
	}
	if status, err := s.TwoFactorStatus("bob"); err != nil || status.Enabled {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if _, err := s.TOTPBegin("missing"); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing begin = %v", err)
	}
	begin, err := s.TOTPBegin("bob")
	if err != nil || begin.Secret == "" || !strings.HasPrefix(begin.URI, "otpauth://totp/") || !strings.Contains(begin.URI, "secret="+begin.Secret) {
		t.Fatalf("TOTPBegin = %+v, %v", begin, err)
	}
	valid := func(secret string) string { return secure.TOTPCode(secret, time.Now().Unix()/30) }
	for _, tt := range []struct {
		req  TOTPVerifyRequest
		want string
	}{
		{TOTPVerifyRequest{Code: "000000"}, "缺少 TOTP 密钥"},
		{TOTPVerifyRequest{Secret: "  ", Code: "000000"}, "缺少 TOTP 密钥"},
		{TOTPVerifyRequest{Secret: begin.Secret, Code: "000000"}, "验证码无效"},
	} {
		if err := s.TOTPEnable(context.Background(), "bob", tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("TOTPEnable(%+v) = %v, want %q", tt.req, err, tt.want)
		}
	}
	if err := s.TOTPEnable(context.Background(), "missing", TOTPVerifyRequest{Secret: begin.Secret, Code: valid(begin.Secret)}); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing enable = %v", err)
	}
	if err := s.TOTPEnable(context.Background(), "bob", TOTPVerifyRequest{Secret: begin.Secret, Code: valid(begin.Secret)}); err != nil {
		t.Fatalf("TOTPEnable: %v", err)
	}
	if status, err := s.TwoFactorStatus("bob"); err != nil || !status.Enabled {
		t.Fatalf("status after enable = %+v, %v", status, err)
	}
	if !s.TOTPEnabled(config.Current().Members["bob"]) {
		t.Fatal("TOTPEnabled mismatch")
	}
	if _, err := s.TOTPBegin("bob"); err == nil || !strings.Contains(err.Error(), "已启用") {
		t.Fatalf("begin while enabled = %v", err)
	}
	if err := s.TOTPEnable(context.Background(), "bob", TOTPVerifyRequest{Secret: begin.Secret, Code: valid(begin.Secret)}); err == nil || !strings.Contains(err.Error(), "已启用") {
		t.Fatalf("duplicate enable = %v", err)
	}
	if err := s.TOTPDisable(context.Background(), "missing", TOTPVerifyRequest{}); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing disable = %v", err)
	}
	if err := s.TOTPDisable(context.Background(), "alice", TOTPVerifyRequest{}); err == nil || !strings.Contains(err.Error(), "未启用") {
		t.Fatalf("disable without TOTP = %v", err)
	}
	if err := s.TOTPDisable(context.Background(), "bob", TOTPVerifyRequest{Code: "000000"}); err == nil || !strings.Contains(err.Error(), "验证码无效") {
		t.Fatalf("invalid disable code = %v", err)
	}
	if err := s.TOTPDisable(context.Background(), "bob", TOTPVerifyRequest{Code: valid(begin.Secret)}); err != nil {
		t.Fatalf("TOTPDisable: %v", err)
	}
	if status, err := s.TwoFactorStatus("bob"); err != nil || status.Enabled {
		t.Fatalf("status after disable = %+v, %v", status, err)
	}
}
