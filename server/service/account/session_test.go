package account

import (
	"crypto/sha256"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/rehiy/libgo/secure"

	"isrvd/server/config"
)

func TestPasskeySessionStoreConsumeOnce(t *testing.T) {
	store := newPasskeySessionStore()
	defer store.Stop()
	sess := &passkeySession{
		Data:     webauthn.SessionData{Challenge: "challenge"},
		Username: "alice", ExpiresAt: time.Now().Add(time.Minute),
	}
	if err := store.save("session-1", sess); err != nil {
		t.Fatal(err)
	}
	if got := store.pop("session-1"); got != sess || got.Data.Challenge != "challenge" {
		t.Fatalf("pop = %+v", got)
	}
	if got := store.pop("session-1"); got != nil {
		t.Fatalf("session was reusable: %+v", got)
	}
	if got := store.pop("missing"); got != nil {
		t.Fatalf("missing session = %+v", got)
	}
}

func TestPasskeySessionStoreExpiryAndLimits(t *testing.T) {
	store := newPasskeySessionStore()
	defer store.Stop()
	expired := &passkeySession{Username: "old", ExpiresAt: time.Now().Add(-time.Minute)}
	if err := store.save("expired", expired); err != nil {
		t.Fatal(err)
	}
	if got := store.pop("expired"); got != nil {
		t.Fatalf("expired session = %+v", got)
	}
	for i := range passkeySessionMaxPerUser {
		if err := store.save(string(rune('a'+i)), &passkeySession{Username: "alice", ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	if err := store.save("overflow", &passkeySession{Username: "alice", ExpiresAt: time.Now().Add(time.Minute)}); err == nil || !strings.Contains(err.Error(), "会话过多") {
		t.Fatalf("per-user limit error = %v", err)
	}
	if err := store.save("other", &passkeySession{ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatalf("anonymous session rejected: %v", err)
	}

	bulk := newPasskeySessionStore()
	defer bulk.Stop()
	for i := range passkeySessionMaxSize + 1 {
		id := "id-" + string(rune(i/100)) + string(rune(i%100))
		if err := bulk.save(id, &passkeySession{ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
			if i < passkeySessionMaxSize || !strings.Contains(err.Error(), "会话过多") {
				t.Fatalf("save %d: %v", i, err)
			}
		}
	}
}

func TestNewSessionIDAndRandomToken(t *testing.T) {
	first, second := newSessionID(), newSessionID()
	if len(first) != 32 || first == second {
		t.Fatalf("session ids = %q / %q", first, second)
	}
	token, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		t.Fatalf("randomToken = %q (%v), decoded %d bytes", token, err, len(decoded))
	}
	other, _ := randomToken()
	if token == other {
		t.Fatal("randomToken reused a value")
	}
}

func TestOIDCStateAndLoginCodeLifecycle(t *testing.T) {
	s := &Service{
		oidcStates:     make(map[string]oidcState),
		oidcLoginCodes: make(map[string]oidcLoginCode),
	}
	future, past := time.Now().Add(time.Minute), time.Now().Add(-time.Minute)
	s.oidcStates["valid"] = oidcState{Nonce: "nonce", Browser: sha256.Sum256([]byte(fixtureOIDCBrowser)), ExpiresAt: future}
	s.oidcStates["expired"] = oidcState{Nonce: "stale", ExpiresAt: past}
	s.oidcLoginCodes["valid"] = oidcLoginCode{Username: "alice", Browser: sha256.Sum256([]byte(fixtureOIDCBrowser)), ExpiresAt: future}
	s.oidcLoginCodes["expired"] = oidcLoginCode{Username: "bob", ExpiresAt: past}

	binding := sha256.Sum256([]byte(fixtureOIDCBrowser))
	if _, ok := s.consumeOIDCState("valid", sha256.Sum256([]byte("unrelated-browser"))); ok {
		t.Fatal("state must be bound to the original browser")
	}
	if nonce, ok := s.consumeOIDCState("valid", binding); !ok || nonce != "nonce" {
		t.Fatalf("consumeOIDCState = %q, %v", nonce, ok)
	}
	for _, state := range []string{"valid", "", "missing", "expired"} {
		if _, ok := s.consumeOIDCState(state, binding); ok {
			t.Fatalf("invalid or already consumed state accepted: %q", state)
		}
	}
	if _, ok := s.oidcStates["expired"]; ok {
		t.Fatal("expired state was not deleted")
	}

	if username, ok := s.consumeOIDCLoginCode("valid", fixtureOIDCBrowser); !ok || username != "alice" {
		t.Fatalf("consumeOIDCLoginCode = %q, %v", username, ok)
	}
	if _, ok := s.consumeOIDCLoginCode("valid", fixtureOIDCBrowser); ok {
		t.Fatal("login code was reusable")
	}
	if _, ok := s.consumeOIDCLoginCode("", fixtureOIDCBrowser); ok {
		t.Fatal("empty login code accepted")
	}
	if _, ok := s.consumeOIDCLoginCode("expired", fixtureOIDCBrowser); ok {
		t.Fatal("expired login code accepted")
	}
	if _, ok := s.oidcLoginCodes["expired"]; ok {
		t.Fatal("expired login code was not deleted")
	}
}

func TestOIDCScopes(t *testing.T) {
	for _, tt := range []struct {
		in   []string
		want []string
	}{
		{nil, []string{"openid"}},
		{[]string{" openid ", "profile", "", "  "}, []string{"openid", "profile"}},
		{[]string{"email", "profile"}, []string{"openid", "email", "profile"}},
	} {
		if got := oidcScopes(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("oidcScopes(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func publishAccountSnapshot(t *testing.T, snapshot *config.Snapshot) {
	t.Helper()
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	config.Publish(snapshot)
}

func accountSnapshot(t *testing.T) *config.Snapshot {
	t.Helper()
	hash, err := secure.BcryptHash("secret")
	if err != nil {
		t.Fatal(err)
	}
	return &config.Snapshot{
		Server:   &config.ServerConfig{JWTSecret: "jwt-secret", JWTExpiration: 3600},
		Password: &config.PasswordConfig{MinLength: 6},
		Passkey:  &config.PasskeyConfig{},
		OIDC:     &config.OIDCConfig{},
		THA:      &config.THAConfig{HeaderName: "X-Forwarded-User", TrustedCIDRs: []string{"127.0.0.1/32"}},
		Members: map[string]*config.MemberConfig{
			"alice": {Username: "alice", Password: hash, Founder: true},
			"bob":   {Username: "bob", Permissions: []string{"GET /api/docker/containers"}},
		},
	}
}

func TestPermCheck(t *testing.T) {
	publishAccountSnapshot(t, accountSnapshot(t))
	s := &Service{}
	if err := s.PermCheck("alice", "", "GET", "/api/system/config"); err != nil {
		t.Fatalf("founder rejected: %v", err)
	}
	if err := s.PermCheck("bob", "", "GET", "/api/docker/containers"); err != nil {
		t.Fatalf("explicit permission rejected: %v", err)
	}
	if err := s.PermCheck("bob", "容器列表", "GET", "/api/system/config"); err == nil || !strings.Contains(err.Error(), "无 容器列表 访问权限") {
		t.Fatalf("custom label error = %v", err)
	}
	if err := s.PermCheck("bob", "", "GET", "/api/system/config"); err == nil || !strings.Contains(err.Error(), "GET /api/system/config") {
		t.Fatalf("default label error = %v", err)
	}
	if err := s.PermCheck("nobody", "", "GET", "/api/docker/containers"); err == nil || !strings.Contains(err.Error(), "用户不存在") {
		t.Fatalf("unknown member error = %v", err)
	}
}

func TestNewServiceLifecycle(t *testing.T) {
	s := NewService()
	if s.passkeyStore == nil || s.oidcStates == nil || s.credIndex == nil {
		t.Fatalf("service = %+v", s)
	}
	s.Close()
}
