package account

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func newPasskeyService() *Service {
	return &Service{
		passkeyStore: newPasskeySessionStore(),
		credIndex:    map[string]string{},
		signCounts:   map[string]uint32{},
	}
}

func initPasskeyConfig(t *testing.T) *Service {
	t.Helper()
	initAccountConfig(t)
	if err := config.Update(context.Background(), func(draft *config.Snapshot) error {
		draft.Passkey.Enabled = true
		draft.Passkey.RPName = "iSrvd"
		draft.Passkey.RPID = "localhost"
		draft.Passkey.RPOrigins = []string{"https://localhost"}
		draft.Passkey.Timeout = 60000
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s := newPasskeyService()
	t.Cleanup(s.passkeyStore.Stop)
	s.initPasskey()
	if !s.PasskeyEnabled() {
		t.Fatal("initPasskey did not create a WebAuthn instance")
	}
	return s
}

func TestInitPasskeyBranches(t *testing.T) {
	publishAccountSnapshot(t, accountSnapshot(t))
	disabled := newPasskeyService()
	t.Cleanup(disabled.passkeyStore.Stop)
	disabled.initPasskey()
	if disabled.PasskeyEnabled() {
		t.Fatal("disabled Passkey produced a WebAuthn instance")
	}
	snapshot := accountSnapshot(t)
	conf := *snapshot.Passkey
	conf.Enabled, conf.RPName, conf.RPID = true, "iSrvd", "localhost"
	conf.RPOrigins = []string{"https://localhost"}
	snapshotWith := *snapshot
	snapshotWith.Passkey = &conf
	publishAccountSnapshot(t, &snapshotWith)
	s := newPasskeyService()
	t.Cleanup(s.passkeyStore.Stop)
	s.initPasskey()
	if !s.PasskeyEnabled() {
		t.Fatal("default timeout config was rejected")
	}
	badConf := conf
	badConf.RPOrigins = nil
	badSnapshot := snapshotWith
	badSnapshot.Passkey = &badConf
	publishAccountSnapshot(t, &badSnapshot)
	s2 := newPasskeyService()
	t.Cleanup(s2.passkeyStore.Stop)
	s2.initPasskey()
	if s2.PasskeyEnabled() {
		t.Fatal("invalid RP origins were accepted")
	}
}

func TestPasskeyRegistrationAndLoginBegin(t *testing.T) {
	s := initPasskeyConfig(t)
	if err := config.Update(context.Background(), func(draft *config.Snapshot) error {
		draft.Members["bob"].Passkeys = []*config.PasskeyCredential{{
			IDBase64:        base64.RawURLEncoding.EncodeToString([]byte("credential-id")),
			PublicKeyBase64: base64.RawURLEncoding.EncodeToString([]byte("public-key")),
			SignCount:       1,
		}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PasskeyRegistrationBegin("missing", ""); err == nil || !strings.Contains(err.Error(), "用户不存在") {
		t.Fatalf("unknown user = %v", err)
	}
	begin, err := s.PasskeyRegistrationBegin("bob", "My Key")
	if err != nil || begin == nil || begin.SessionID == "" || begin.Options == nil {
		t.Fatalf("PasskeyRegistrationBegin = %+v, %v", begin, err)
	}
	if session := s.passkeyStore.pop(begin.SessionID); session == nil || session.Username != "bob" || session.DisplayName != "My Key" {
		t.Fatalf("session = %+v", session)
	}
	if _, err := s.PasskeyLoginBegin("missing"); err == nil || !strings.Contains(err.Error(), "用户验证失败") {
		t.Fatalf("unknown login user = %v", err)
	}
	named, err := s.PasskeyLoginBegin("bob")
	if err != nil || named == nil || named.SessionID == "" || named.Options == nil {
		t.Fatalf("PasskeyLoginBegin(named) = %+v, %v", named, err)
	}
	discoverable, err := s.PasskeyLoginBegin("")
	if err != nil || discoverable == nil || discoverable.Options == nil {
		t.Fatalf("PasskeyLoginBegin(discoverable) = %+v, %v", discoverable, err)
	}
	disabled := newPasskeyService()
	t.Cleanup(disabled.passkeyStore.Stop)
	if _, err := disabled.PasskeyRegistrationBegin("bob", ""); err == nil || !strings.Contains(err.Error(), "Passkey 未启用") {
		t.Fatalf("disabled registration = %v", err)
	}
	if _, err := disabled.PasskeyLoginBegin("bob"); err == nil || !strings.Contains(err.Error(), "Passkey 未启用") {
		t.Fatalf("disabled login = %v", err)
	}
}

func TestPasskeyFinishErrorPaths(t *testing.T) {
	s := initPasskeyConfig(t)
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
	if err := s.PasskeyRegistrationFinish(r, "bob", "missing"); err == nil || !strings.Contains(err.Error(), "注册会话不存在") {
		t.Fatalf("missing registration session = %v", err)
	}
	if _, err := s.PasskeyLoginFinish(r, "missing"); err == nil || !strings.Contains(err.Error(), "登录会话不存在") {
		t.Fatalf("missing login session = %v", err)
	}
	_ = s.passkeyStore.save("registration", &passkeySession{Username: "bob", ExpiresAt: time.Now().Add(time.Hour)})
	if err := s.PasskeyRegistrationFinish(r, "alice", "registration"); err == nil || !strings.Contains(err.Error(), "不匹配") {
		t.Fatalf("session user mismatch = %v", err)
	}
	_ = s.passkeyStore.save("registration", &passkeySession{Username: "bob", ExpiresAt: time.Now().Add(time.Hour)})
	if err := s.PasskeyRegistrationFinish(r, "bob", "registration"); err == nil || !strings.Contains(err.Error(), "完成注册失败") {
		t.Fatalf("invalid attestation = %v", err)
	}
	_ = s.passkeyStore.save("login", &passkeySession{Username: "bob", ExpiresAt: time.Now().Add(time.Hour)})
	if _, err := s.PasskeyLoginFinish(r, "login"); err == nil || !strings.Contains(err.Error(), "验证失败") {
		t.Fatalf("invalid assertion = %v", err)
	}
	_ = s.passkeyStore.save("discoverable", &passkeySession{ExpiresAt: time.Now().Add(time.Hour)})
	if _, err := s.PasskeyLoginFinish(r, "discoverable"); err == nil || !strings.Contains(err.Error(), "验证失败") {
		t.Fatalf("invalid discoverable assertion = %v", err)
	}
	_ = s.passkeyStore.save("stranger-registration", &passkeySession{Username: "stranger", ExpiresAt: time.Now().Add(time.Hour)})
	if err := s.PasskeyRegistrationFinish(r, "stranger", "stranger-registration"); err == nil || !strings.Contains(err.Error(), "用户不存在") {
		t.Fatalf("removed registration user = %v", err)
	}
	_ = s.passkeyStore.save("gone-user", &passkeySession{Username: "stranger", ExpiresAt: time.Now().Add(time.Hour)})
	if _, err := s.PasskeyLoginFinish(r, "gone-user"); err == nil || !strings.Contains(err.Error(), "用户不存在") {
		t.Fatalf("removed user login = %v", err)
	}
}

func TestPasskeyCredentialManagement(t *testing.T) {
	s := initPasskeyConfig(t)
	const credID = "Y3JlZC1pZA"
	if _, err := s.PasskeyCredentialList("missing"); err == nil {
		t.Fatal("unknown member listed")
	}
	if list, err := s.PasskeyCredentialList("bob"); err != nil || len(list) != 0 {
		t.Fatalf("empty credentials = %+v, %v", list, err)
	}
	if err := s.PasskeyCredentialNameUpdate(context.Background(), "bob", credID, "name"); err == nil {
		t.Fatal("unknown credential renamed")
	}
	if err := s.PasskeyCredentialDelete(context.Background(), "bob", credID); err == nil {
		t.Fatal("unknown credential deleted")
	}
	if err := s.PasskeyCredentialDelete(context.Background(), "missing", credID); err == nil {
		t.Fatal("unknown member delete accepted")
	}
	if err := config.Update(context.Background(), func(draft *config.Snapshot) error {
		draft.Members["bob"].Passkeys = []*config.PasskeyCredential{
			nil,
			{IDBase64: credID, PublicKeyBase64: base64.RawURLEncoding.EncodeToString([]byte("public-key")), AAGUIDBase64: base64.RawURLEncoding.EncodeToString([]byte("aaguid")), SignCount: 2, BackupEligible: true, DisplayName: "Key"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	list, err := s.PasskeyCredentialList("bob")
	if err != nil || len(list) != 1 || list[0].DisplayName != "Key" || list[0].IDBase64 != credID {
		t.Fatalf("PasskeyCredentialList = %+v, %v", list, err)
	}
	list[0].DisplayName = "mutated"
	if again, err := s.PasskeyCredentialList("bob"); err != nil || again[0].DisplayName != "Key" {
		t.Fatal("credential list did not return copies")
	}
	if err := s.PasskeyCredentialNameUpdate(context.Background(), "bob", credID, "Renamed"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got := config.Current().Members["bob"].Passkeys[0].DisplayName; got != "Renamed" {
		t.Fatalf("renamed = %q", got)
	}
	if err := s.PasskeyCredentialNameUpdate(context.Background(), "missing", credID, "x"); err == nil {
		t.Fatal("unknown member rename accepted")
	}
	s.credIndex[credID] = "bob"
	s.signCounts[credID] = 2
	if err := s.PasskeyCredentialDelete(context.Background(), "bob", credID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := s.credIndex[credID]; ok {
		t.Fatal("credential index was not cleaned")
	}
	if len(config.Current().Members["bob"].Passkeys) != 0 {
		t.Fatal("credential was not removed")
	}
}

func TestPasskeyCredentialStateAndUser(t *testing.T) {
	s := initPasskeyConfig(t)
	const credID = "c3RhdGUtY3JlZA"
	if err := config.Update(context.Background(), func(draft *config.Snapshot) error {
		draft.Members["bob"].Passkeys = []*config.PasskeyCredential{{IDBase64: credID, SignCount: 3}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.signCounts[credID] = 3
	if err := s.verifyAndUpdateCredentialState(context.Background(), "bob", credID, 2, false); err == nil || !strings.Contains(err.Error(), "可能被克隆") {
		t.Fatalf("cloned credential = %v", err)
	}
	if err := s.verifyAndUpdateCredentialState(context.Background(), "bob", credID, 4, false); err != nil {
		t.Fatalf("state update: %v", err)
	}
	if s.signCounts[credID] != 4 {
		t.Fatalf("signCounts = %d", s.signCounts[credID])
	}
	if err := s.verifyAndUpdateCredentialState(context.Background(), "bob", credID, 0, false); err != nil {
		t.Fatalf("idempotent state update = %v", err)
	}
	if err := s.verifyAndUpdateCredentialState(context.Background(), "missing", credID, 5, true); err == nil {
		t.Fatal("missing member accepted")
	}
	if err := s.verifyAndUpdateCredentialState(context.Background(), "bob", "unknown", 5, true); err == nil {
		t.Fatal("missing credential accepted")
	}
	if err := s.updateCredentialState(context.Background(), "missing", credID, 6, false); !errors.Is(err, ErrMemberNotFound) {
		t.Fatalf("missing member state = %v", err)
	}
	if err := s.updateCredentialState(context.Background(), "bob", "unknown", 6, false); !errors.Is(err, ErrPasskeyNotFound) {
		t.Fatalf("missing credential state = %v", err)
	}
	if err := s.updateCredentialState(context.Background(), "bob", credID, 6, false); err != nil {
		t.Fatalf("unchanged state = %v", err)
	}
	if err := s.updateCredentialState(context.Background(), "bob", credID, 7, true); err != nil {
		t.Fatalf("changed state = %v", err)
	}
	credential := config.Current().Members["bob"].Passkeys[0]
	if credential.SignCount != 7 || !credential.BackupState {
		t.Fatalf("credential state = %+v", credential)
	}
	s.signCounts["override"] = 11
	user := s.buildPasskeyUser("bob", &config.MemberConfig{
		Username: "bob", Passkeys: []*config.PasskeyCredential{
			{IDBase64: "invalid-base64!!", PublicKeyBase64: "!!!", AAGUIDBase64: "###"},
			{IDBase64: "override", SignCount: 1, BackupEligible: true, BackupState: true},
		},
	})
	if len(user.WebAuthnCredentials()) != 2 || string(user.WebAuthnID()) != "bob" || user.WebAuthnName() != "bob" || user.WebAuthnDisplayName() != "bob" {
		t.Fatalf("passkeyUser = %+v", user)
	}
	if user.credentials[1].Authenticator.SignCount != 11 || !user.credentials[1].Flags.BackupEligible || !user.credentials[1].Flags.BackupState {
		t.Fatalf("credential conversion = %+v", user.credentials[1])
	}
	if safePrefix("short") != "short" || safePrefix("0123456789") != "01234567" {
		t.Fatal("safePrefix mismatch")
	}
}
