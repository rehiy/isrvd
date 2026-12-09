package account

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"isrvd/server/config"
)

type oidcFake struct {
	mu         sync.Mutex
	server     *httptest.Server
	key        *rsa.PrivateKey
	clientID   string
	subject    string
	nonce      string
	extraClaim string
	userInfo   map[string]any
	tokenCalls int
	failToken  bool
	failInfo   bool
	omitID     bool
}

func newOIDCFake(t *testing.T) *oidcFake {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &oidcFake{key: key, clientID: "client-id", subject: "bob", extraClaim: "sub"}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *oidcFake) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims(claims))
	token.Header["kid"] = "test-key"
	signed, err := token.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func (f *oidcFake) idToken(t *testing.T) string {
	t.Helper()
	return f.sign(t, map[string]any{
		"iss": f.server.URL, "sub": f.subject, "aud": f.clientID,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		"nonce": f.nonce, "email": "bob@example.invalid",
	})
}

func (f *oidcFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.server.URL, "authorization_endpoint": f.server.URL + "/authorize",
			"token_endpoint": f.server.URL + "/token", "jwks_uri": f.server.URL + "/jwks",
			"userinfo_endpoint":        f.server.URL + "/userinfo",
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	case "/jwks":
		n := base64.RawURLEncoding.EncodeToString(f.key.PublicKey.N.Bytes())
		e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(f.key.PublicKey.E)).Bytes())
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "test-key", "use": "sig", "alg": "RS256", "n": n, "e": e,
		}}})
	case "/token":
		f.tokenCalls++
		if f.failToken {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		body := map[string]any{"access_token": "access-token", "token_type": "Bearer", "expires_in": 3600}
		if !f.omitID {
			body["id_token"] = f.idTokenForServe()
		}
		_ = json.NewEncoder(w).Encode(body)
	case "/userinfo":
		if f.failInfo {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		claims := f.userInfo
		if claims == nil {
			claims = map[string]any{"sub": f.subject, "email": "bob@example.invalid", "nickname": "bobby"}
		}
		_ = json.NewEncoder(w).Encode(claims)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *oidcFake) idTokenForServe() string {
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": f.server.URL, "sub": f.subject, "aud": f.clientID,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "nonce": f.nonce,
	})
	token.Header["kid"] = "test-key"
	signed, _ := token.SignedString(f.key)
	return signed
}

func oidcService(f *oidcFake) *Service {
	return &Service{
		oidcStates:     map[string]oidcState{},
		oidcLoginCodes: map[string]oidcLoginCode{},
	}
}

func oidcSnapshot(f *oidcFake, base *config.Snapshot) *config.Snapshot {
	snapshot := *base
	oidcConf := *base.OIDC
	oidcConf.Enabled = true
	oidcConf.IssuerURL = f.server.URL
	oidcConf.ClientID = f.clientID
	oidcConf.ClientSecret = "client-secret"
	oidcConf.RedirectURL = "https://isrvd.example.invalid/api/account/oidc/callback"
	oidcConf.UsernameClaim = f.extraClaim
	snapshot.OIDC = &oidcConf
	return &snapshot
}

const fixtureOIDCBrowser = "fixture-browser-session"

func TestOIDCLoginCallbackAndExchange(t *testing.T) {
	f := newOIDCFake(t)
	snapshot := oidcSnapshot(f, accountSnapshot(t))
	publishAccountSnapshot(t, snapshot)
	s := oidcService(f)
	ctx := context.Background()
	startLogin := func(t *testing.T) url.Values {
		t.Helper()
		loginURL, err := s.OIDCLoginURL(ctx, fixtureOIDCBrowser)
		if err != nil {
			t.Fatalf("OIDCLoginURL: %v", err)
		}
		parsed, err := url.Parse(loginURL)
		if err != nil || parsed.Path != "/authorize" {
			t.Fatalf("login URL = %q, %v", loginURL, err)
		}
		params := parsed.Query()
		state, nonce := params.Get("state"), params.Get("nonce")
		if state == "" || nonce == "" || params.Get("client_id") != f.clientID || !strings.Contains(params.Get("scope"), "openid") {
			t.Fatalf("unexpected authorization params: %v", params)
		}
		f.mu.Lock()
		f.nonce, f.subject, f.failToken, f.omitID = nonce, "bob", false, false
		f.mu.Unlock()
		return url.Values{"code": {"auth-code"}, "state": {state}}
	}
	for _, tt := range []struct {
		name       string
		prepare    func(url.Values)
		wantsToken bool
		want       string
	}{
		{"IdP error", func(q url.Values) { q.Set("error", "access_denied") }, false, "OIDC 登录失败"},
		{"missing code", func(q url.Values) { q.Del("code") }, false, "OIDC 登录失败"},
		{"unknown state", func(q url.Values) { q.Set("state", "unknown") }, false, "OIDC 登录失败"},
		{"exchange failure", func(url.Values) { f.failToken = true }, true, "OIDC 登录失败"},
		{"missing id_token", func(url.Values) { f.omitID = true }, true, "OIDC 登录失败"},
		{"bad nonce", func(url.Values) { f.nonce = "wrong" }, true, "OIDC 登录失败"},
		{"unknown member", func(url.Values) { f.subject = "stranger" }, true, "用户未配置"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			query := startLogin(t)
			f.mu.Lock()
			tt.prepare(query)
			before := f.tokenCalls
			f.mu.Unlock()
			if _, err := s.OIDCCallback(ctx, query, fixtureOIDCBrowser); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("OIDCCallback = %v, want %q", err, tt.want)
			}
			f.mu.Lock()
			after := f.tokenCalls
			f.mu.Unlock()
			if (after > before) != tt.wantsToken {
				t.Fatalf("token endpoint calls = %d, want called: %v", after-before, tt.wantsToken)
			}
			if tt.wantsToken {
				if _, err := s.OIDCCallback(ctx, query, fixtureOIDCBrowser); err == nil {
					t.Fatal("callback reused state after a failed login")
				}
				f.mu.Lock()
				calls := f.tokenCalls
				f.mu.Unlock()
				if calls != after {
					t.Fatal("callback contacted the token endpoint again")
				}
			}
		})
	}
	query := startLogin(t)
	for _, otherBrowser := range []string{"", "unrelated-browser"} {
		if _, err := s.OIDCCallback(ctx, query, otherBrowser); err == nil {
			t.Fatal("callback must require the original browser binding")
		}
	}
	code, err := s.OIDCCallback(ctx, query, fixtureOIDCBrowser)
	if err != nil || code == "" {
		t.Fatalf("OIDCCallback = %q, %v", code, err)
	}
	if _, err := s.OIDCCallback(ctx, query, fixtureOIDCBrowser); err == nil {
		t.Fatal("replayed state accepted")
	}
	for _, otherBrowser := range []string{"", "unrelated-browser"} {
		if result, err := s.OIDCExchange(code, otherBrowser); err == nil || result != nil {
			t.Fatal("exchange must require the original browser binding")
		}
	}
	response, err := s.OIDCExchange(code, fixtureOIDCBrowser)
	if err != nil || response == nil || response.Token == "" {
		t.Fatalf("OIDCExchange = %+v, %v", response, err)
	}
	if _, err := s.OIDCExchange(code, fixtureOIDCBrowser); err == nil || !strings.Contains(err.Error(), "登录码无效") {
		t.Fatalf("replayed login code = %v", err)
	}
	if _, err := s.OIDCExchange("", fixtureOIDCBrowser); err == nil {
		t.Fatal("empty login code accepted")
	}
}

func TestOIDCStateAndCodeLimits(t *testing.T) {
	f := newOIDCFake(t)
	publishAccountSnapshot(t, oidcSnapshot(f, accountSnapshot(t)))
	s := oidcService(f)
	ctx := context.Background()
	if _, err := s.OIDCLoginURL(ctx, fixtureOIDCBrowser); err != nil {
		t.Fatal(err)
	}
	s.oidcStates["expired"] = oidcState{Nonce: "x", ExpiresAt: time.Now().Add(-time.Hour)}
	for i := 0; i < oidcStateMaxSize-2; i++ {
		s.oidcStates[fmt.Sprintf("state-%d", i)] = oidcState{Nonce: "n", ExpiresAt: time.Now().Add(time.Hour)}
	}
	if _, err := s.OIDCLoginURL(ctx, fixtureOIDCBrowser); err != nil {
		t.Fatalf("expired state should free up capacity: %v", err)
	}
	if _, ok := s.oidcStates["expired"]; ok {
		t.Fatal("expired state was not cleaned")
	}
	if _, err := s.OIDCLoginURL(ctx, fixtureOIDCBrowser); err == nil || !strings.Contains(err.Error(), "登录请求过多") {
		t.Fatalf("state limit = %v", err)
	}

	f.mu.Lock()
	f.nonce = "nonce-for-limit"
	f.mu.Unlock()
	for _, tt := range []struct {
		name, username string
		count          int
	}{
		{"global limit", "alice", oidcLoginCodeMaxSize},
		{"member limit", "bob", oidcLoginCodeMaxPerMember},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := oidcService(f)
			expires := time.Now().Add(time.Hour)
			s.oidcStates["limit-state"] = oidcState{Nonce: "nonce-for-limit", Browser: sha256.Sum256([]byte(fixtureOIDCBrowser)), ExpiresAt: expires}
			for i := range tt.count {
				s.oidcLoginCodes[fmt.Sprint(i)] = oidcLoginCode{Username: tt.username, ExpiresAt: expires}
			}
			query := url.Values{"code": {"auth-code"}, "state": {"limit-state"}}
			if _, err := s.OIDCCallback(ctx, query, fixtureOIDCBrowser); err == nil || !strings.Contains(err.Error(), "登录请求过多") {
				t.Fatalf("login code limit = %v", err)
			}
		})
	}
}

func TestOIDCConfigProviderAndScopes(t *testing.T) {
	f := newOIDCFake(t)
	s := oidcService(f)
	ctx := context.Background()
	for _, conf := range []*config.OIDCConfig{
		nil, {}, {Enabled: true}, {Enabled: true, IssuerURL: f.server.URL},
	} {
		if _, _, err := s.newOAuthConfig(ctx, conf); err == nil || !strings.Contains(err.Error(), "OIDC 未启用") {
			t.Fatalf("incomplete config = %v", err)
		}
	}
	conf := &config.OIDCConfig{Enabled: true, IssuerURL: f.server.URL, ClientID: f.clientID}
	provider, oauth, err := s.newOAuthConfig(ctx, conf)
	if err != nil || provider == nil || oauth.Endpoint.AuthURL != f.server.URL+"/authorize" || oauth.Scopes[0] != "openid" {
		t.Fatalf("newOAuthConfig = %+v, %+v, %v", provider, oauth, err)
	}
	cached, err := s.oidcProvider.get(ctx, f.server.URL)
	if err != nil || cached == nil {
		t.Fatalf("provider cache = %v, %v", cached, err)
	}
	if _, err := s.oidcProvider.get(ctx, "https://127.0.0.1:1/invalid"); err == nil || !strings.Contains(err.Error(), "OIDC Provider 初始化失败") {
		t.Fatalf("invalid provider = %v", err)
	}
	if got := oidcScopes([]string{" ", "profile", "openid", "email", ""}); len(got) != 3 || got[0] != "profile" || got[1] != "openid" || got[2] != "email" {
		t.Fatalf("oidcScopes = %+v", got)
	}
	if got := oidcScopes([]string{"profile"}); len(got) != 2 || got[0] != "openid" {
		t.Fatalf("scopes without openid = %+v", got)
	}
	if got := oidcScopes(nil); len(got) != 1 || got[0] != "openid" {
		t.Fatalf("default scopes = %+v", got)
	}
}

func TestOIDCUsernameExtraction(t *testing.T) {
	f := newOIDCFake(t)
	s := oidcService(f)
	ctx := context.Background()
	provider, _, err := s.newOAuthConfig(ctx, &config.OIDCConfig{Enabled: true, IssuerURL: f.server.URL, ClientID: f.clientID})
	if err != nil {
		t.Fatal(err)
	}
	verify := func(raw string) *oidc.IDToken {
		t.Helper()
		token, err := provider.Verifier(&oidc.Config{ClientID: f.clientID}).Verify(ctx, raw)
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		return token
	}
	claims := map[string]any{
		"iss": f.server.URL, "sub": "bob", "aud": f.clientID,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(), "email": "  bob@example.invalid  ",
	}
	idToken := verify(f.sign(t, claims))
	source := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "access-token", TokenType: "Bearer"})
	if got, err := oidcUsername(ctx, provider, source, idToken, ""); err != nil || got != "bob" {
		t.Fatalf("sub claim = %q, %v", got, err)
	}
	if got, err := oidcUsername(ctx, provider, source, idToken, "sub"); err != nil || got != "bob" {
		t.Fatalf("explicit sub = %q, %v", got, err)
	}
	if got, err := oidcUsername(ctx, provider, source, idToken, " email "); err != nil || got != "bob@example.invalid" {
		t.Fatalf("id token claim = %q, %v", got, err)
	}
	if got, err := oidcUsername(ctx, provider, source, idToken, "nickname"); err != nil || got != "bobby" {
		t.Fatalf("userinfo fallback = %q, %v", got, err)
	}
	f.mu.Lock()
	f.failInfo = true
	f.mu.Unlock()
	if _, err := oidcUsername(ctx, provider, source, idToken, "nickname"); err == nil || !strings.Contains(err.Error(), "获取 UserInfo 失败") {
		t.Fatalf("userinfo error = %v", err)
	}
	f.mu.Lock()
	f.failInfo = false
	f.userInfo = map[string]any{"sub": "bob"}
	f.mu.Unlock()
	if _, err := oidcUsername(ctx, provider, source, idToken, "nickname"); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("missing claim = %v", err)
	}
	for _, subject := range []string{"", "alice"} {
		f.mu.Lock()
		f.userInfo = map[string]any{"sub": subject, "nickname": "fixture"}
		f.mu.Unlock()
		if got, err := oidcUsername(ctx, provider, source, idToken, "nickname"); err == nil || got != "" {
			t.Fatalf("unexpected UserInfo subject accepted: %q", subject)
		}
	}
}
