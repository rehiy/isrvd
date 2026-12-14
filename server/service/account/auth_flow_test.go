package account

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"isrvd/server/config"
)

func requestWithToken(token, remote string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/docker/containers", nil)
	r.RemoteAddr = remote
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func TestCreateJWTAndJWTCheck(t *testing.T) {
	snapshot := accountSnapshot(t)
	publishAccountSnapshot(t, snapshot)
	s := &Service{}
	token, err := s.createJWT(snapshot, "alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if username, errMsg := s.checkJWT(snapshot, requestWithToken(token, "127.0.0.1:1234"), false); username != "alice" || errMsg != "" {
		t.Fatalf("checkJWT = %q, %q", username, errMsg)
	}
	if username, errMsg := s.checkJWT(snapshot, requestWithToken("", "127.0.0.1:1234"), false); username != "" || errMsg != "未提供认证令牌" {
		t.Fatalf("missing token = %q, %q", username, errMsg)
	}
	if _, errMsg := s.checkJWT(snapshot, requestWithToken("not-a-jwt", "127.0.0.1:1234"), false); errMsg != "认证令牌无效" {
		t.Fatalf("malformed token message = %q", errMsg)
	}
	wrongSecret := *snapshot
	wrong := *snapshot.Server
	wrong.JWTSecret = "another-secret"
	wrongSecret.Server = &wrong
	if _, errMsg := s.checkJWT(&wrongSecret, requestWithToken(token, "127.0.0.1:1234"), false); errMsg != "认证令牌无效" {
		t.Fatalf("wrong secret message = %q", errMsg)
	}
	changed := *snapshot
	changed.Members = map[string]*config.MemberConfig{"alice": {Username: "alice", Password: "new-password-hash"}}
	if _, errMsg := s.checkJWT(&changed, requestWithToken(token, "127.0.0.1:1234"), false); errMsg != "认证令牌无效" {
		t.Fatalf("password rotation should invalidate token, got %q", errMsg)
	}
	removed := *snapshot
	removed.Members = map[string]*config.MemberConfig{}
	if _, errMsg := s.checkJWT(&removed, requestWithToken(token, "127.0.0.1:1234"), false); errMsg != "认证令牌无效" {
		t.Fatalf("removed member should invalidate token, got %q", errMsg)
	}
	if _, err := s.createJWT(snapshot, "nobody", nil); err == nil {
		t.Fatal("unknown member token issued")
	}
	withExtra, err := s.createJWT(snapshot, "alice", jwt.MapClaims{"type": "api"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jwt.Parse(withExtra, func(*jwt.Token) (any, error) { return []byte(snapshot.Server.JWTSecret), nil })
	if err != nil || !parsed.Valid || parsed.Claims.(jwt.MapClaims)["type"] != "api" {
		t.Fatalf("extra claims = %v (%v)", parsed.Claims, err)
	}
}

func TestLoginAndTokenCreation(t *testing.T) {
	snapshot := accountSnapshot(t)
	publishAccountSnapshot(t, snapshot)
	s := &Service{}
	resp, err := s.Login(LoginRequest{Username: "alice", Password: "secret"})
	if err != nil || resp.Username != "alice" || resp.Token == "" || resp.TwoFactorRequired {
		t.Fatalf("login = %+v (%v)", resp, err)
	}
	if user, errMsg := s.checkJWT(snapshot, requestWithToken(resp.Token, "127.0.0.1:1234"), false); user != "alice" || errMsg != "" {
		t.Fatalf("login token = %q, %q", user, errMsg)
	}
	if _, err := s.Login(LoginRequest{Username: "alice", Password: "wrong"}); err == nil {
		t.Fatal("wrong password accepted")
	}
	if _, err := s.Login(LoginRequest{Username: "ghost", Password: "secret"}); err == nil {
		t.Fatal("unknown member accepted")
	}
	withoutPassword := *snapshot
	withoutPassword.Members = map[string]*config.MemberConfig{"admin": {Username: "admin", Founder: true}}
	config.Publish(&withoutPassword)
	if _, err := s.Login(LoginRequest{Username: "admin"}); err == nil {
		t.Fatal("an unset password must not permit password login")
	}
	disabled := *snapshot
	pwd := *snapshot.Password
	pwd.Disabled = true
	disabled.Password = &pwd
	config.Publish(&disabled)
	if _, err := s.Login(LoginRequest{Username: "alice", Password: "secret"}); err == nil || !strings.Contains(err.Error(), "密码登录已禁用") {
		t.Fatalf("disabled login = %v", err)
	}
	config.Publish(snapshot)

	apiToken, err := s.APITokenCreate("alice", CreateApiTokenRequest{Name: "ci", ExpiresIn: 60})
	if err != nil || apiToken.Name != "ci" || apiToken.Token == "" {
		t.Fatalf("api token = %+v (%v)", apiToken, err)
	}
	claims, err := jwt.Parse(apiToken.Token, func(*jwt.Token) (any, error) { return []byte(snapshot.Server.JWTSecret), nil })
	if err != nil || claims.Claims.(jwt.MapClaims)["exp"] == nil {
		t.Fatalf("api token claims = %v (%v)", claims.Claims, err)
	}
	serviceToken, err := ServiceToken()
	if err != nil || serviceToken == "" {
		t.Fatalf("ServiceToken = %q (%v)", serviceToken, err)
	}
	noFounder := *snapshot
	noFounder.Members = map[string]*config.MemberConfig{"bob": snapshot.Members["bob"]}
	config.Publish(&noFounder)
	if _, err := ServiceToken(); err == nil || !strings.Contains(err.Error(), "没有创始人成员") {
		t.Fatalf("no founder error = %v", err)
	}
}

func TestAuthModesAndAuthInfo(t *testing.T) {
	snapshot := accountSnapshot(t)
	publishAccountSnapshot(t, snapshot)
	s := &Service{}
	token, err := s.createJWT(snapshot, "alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if user, errMsg := s.Auth(requestWithToken(token, "127.0.0.1:1234"), false); user != "alice" || errMsg != "" {
		t.Fatalf("jwt auth = %q, %q", user, errMsg)
	}
	info := s.AuthInfo("alice")
	if info.Mode != "jwt" || info.Username != "alice" || info.Member == nil || info.OIDCEnabled || info.PasskeyEnabled || info.PasswordDisabled || info.PasswordMinLength != 6 {
		t.Fatalf("auth info = %+v", info)
	}

	tha := *snapshot
	thaCfg := *snapshot.THA
	thaCfg.Enabled = true
	tha.THA = &thaCfg
	config.Publish(&tha)
	trusted := requestWithToken("", "127.0.0.1:1234")
	trusted.Header.Set(snapshot.THA.HeaderName, "alice")
	if user, errMsg := HeaderAuth(&tha, trusted); user != "alice" || errMsg != "" {
		t.Fatalf("header auth = %q, %q", user, errMsg)
	}
	if user, errMsg := s.Auth(trusted, false); user != "alice" || errMsg != "" {
		t.Fatalf("Auth with THA = %q, %q", user, errMsg)
	}
	untrusted := requestWithToken("", "198.51.100.10:1234")
	untrusted.Header.Set(snapshot.THA.HeaderName, "alice")
	if _, errMsg := HeaderAuth(&tha, untrusted); errMsg != "代理 Header 来源不可信" {
		t.Fatalf("untrusted source = %q", errMsg)
	}
	if _, errMsg := headerUsername(&tha, ""); errMsg != "代理 Header 缺失" {
		t.Fatalf("missing header = %q", errMsg)
	}
	if _, errMsg := headerUsername(&tha, "ghost"); errMsg != "用户不存在" {
		t.Fatalf("unknown header member = %q", errMsg)
	}
	if headerSourceTrusted(&tha, requestWithToken("", "127.0.0.2:1234")) {
		t.Fatal("127.0.0.2 should not match 127.0.0.1/32")
	}
	if headerSourceTrusted(&tha, requestWithToken("", "not-an-ip:1234")) {
		t.Fatal("unparseable remote address was trusted")
	}

	oidc := *snapshot.OIDC
	oidc.Enabled, oidc.IssuerURL, oidc.ClientID, oidc.LoginLabel = true, "https://idp.example.invalid", "client", "SSO"
	tha.OIDC = &oidc
	password := *snapshot.Password
	password.Disabled = true
	tha.Password = &password
	config.Publish(&tha)
	headerInfo := s.AuthInfo("bob")
	if headerInfo.Mode != "header" || headerInfo.OIDCEnabled || headerInfo.PasswordDisabled || headerInfo.OIDCBtnLabel != "" {
		t.Fatalf("header mode info = %+v", headerInfo)
	}
	oidcSnapshot := *snapshot
	oidcSnapshot.OIDC = &oidc
	oidcSnapshot.Password = &password
	config.Publish(&oidcSnapshot)
	jwtInfo := s.AuthInfo("bob")
	if !jwtInfo.OIDCEnabled || jwtInfo.OIDCBtnLabel != "SSO" || !jwtInfo.PasswordDisabled || jwtInfo.Mode != "jwt" {
		t.Fatalf("jwt mode info = %+v", jwtInfo)
	}
	if jwtInfo.Member == nil || jwtInfo.Member.Username != "bob" {
		t.Fatalf("member inspect = %+v", jwtInfo.Member)
	}
}

func TestGatewayIdentity(t *testing.T) {
	snapshot := accountSnapshot(t)
	publishAccountSnapshot(t, snapshot)
	tha := *snapshot
	thaCfg := *snapshot.THA
	thaCfg.Enabled = true
	tha.THA = &thaCfg
	config.Publish(&tha)
	s := &Service{}

	r := requestWithToken("dummy", "127.0.0.1:1234")
	r.Header.Set(GatewayUserHeader, "forged")
	r.Header.Set(snapshot.THA.HeaderName, "alice")
	TrustGatewayIdentity(r)
	if r.Header.Get(GatewayUserHeader) != "alice" || r.Header.Get(snapshot.THA.HeaderName) != "" {
		t.Fatalf("gateway headers = %v", r.Header)
	}
	if got := s.GatewayUser(r, false); got != "alice" {
		t.Fatalf("GatewayUser = %q", got)
	}
	spoofed := requestWithToken("dummy", "198.51.100.10:1234")
	spoofed.Header.Set(GatewayUserHeader, "forged")
	TrustGatewayIdentity(spoofed)
	if spoofed.Header.Get(GatewayUserHeader) != "" || s.GatewayUser(spoofed, false) != "" {
		t.Fatal("external identity header was trusted")
	}
	headers := GatewayCredentialHeaders()
	if len(headers) != 4 || headers[3] != snapshot.THA.HeaderName {
		t.Fatalf("credential headers = %v", headers)
	}
	if !isLoopback(requestWithToken("", "127.0.0.1:1234")) || isLoopback(requestWithToken("", "198.51.100.10:1234")) || isLoopback(requestWithToken("", "bad:1234")) {
		t.Fatal("isLoopback mismatch")
	}

	config.Publish(snapshot)
	token, err := s.createJWT(snapshot, "alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	jwtRequest := requestWithToken(token, "127.0.0.1:1234")
	jwtRequest.Header.Set(GatewayUserHeader, "forged")
	if got := s.GatewayUser(jwtRequest, false); got != "alice" {
		t.Fatalf("jwt GatewayUser = %q", got)
	}
	if got := s.GatewayUser(requestWithToken("bad", "127.0.0.1:1234"), false); got != "" {
		t.Fatalf("invalid jwt GatewayUser = %q", got)
	}
}
