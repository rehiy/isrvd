package account

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"isrvd/server/config"
)

func rewriteStoredAccountConfig(t *testing.T, dir string, mutate func(string) string) {
	t.Helper()
	path := filepath.Join(dir, "config.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(mutate(string(data))), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMemberCreateDraftRejections(t *testing.T) {
	dir := initAccountConfig(t)
	s := &Service{}
	home := filepath.Join(dir, "erin-home")
	rewriteStoredAccountConfig(t, dir, func(content string) string {
		return strings.Replace(content, "minLength: 6", "minLength: 20", 1)
	})
	if err := s.MemberCreate(context.Background(), MemberUpsertRequest{Username: "erin", Password: "abcdef", HomeDirectory: home}); err == nil || !strings.Contains(err.Error(), "保存配置失败") {
		t.Fatalf("draft rejection = %v", err)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("home was not rolled back: %v", err)
	}
	if config.Current().Members["erin"] != nil {
		t.Fatal("member was created despite draft rejection")
	}
}

func TestMemberUpdateAndPasswordChangeDraftRejections(t *testing.T) {
	dir := initAccountConfig(t)
	s := &Service{}
	if err := s.MemberCreate(context.Background(), MemberUpsertRequest{Username: "carol", Password: "abcdef"}); err != nil {
		t.Fatal(err)
	}
	rewriteStoredAccountConfig(t, dir, func(content string) string {
		return strings.Replace(content, "minLength: 6", "minLength: 20", 1)
	})
	if err := s.MemberUpdate(context.Background(), "carol", MemberUpsertRequest{Password: "ghijkl"}); err == nil || !strings.Contains(err.Error(), "保存配置失败") {
		t.Fatalf("update draft rejection = %v", err)
	}
	if err := s.PasswordChange(context.Background(), "bob", ChangePasswordRequest{OldPassword: "secret", NewPassword: "abcdef"}); err == nil || !strings.Contains(err.Error(), "保存配置失败") {
		t.Fatalf("password draft rejection = %v", err)
	}
}
