package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/secure"

	"isrvd/server/config"
	"isrvd/server/service/account"
)

func newAccountHandlerApp(t *testing.T) *App {
	t.Helper()
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	initAppConfig(t)
	hash, err := secure.BcryptHash("secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Update(context.Background(), func(draft *config.Snapshot) error {
		draft.Password.Disabled = false
		draft.Members = map[string]*config.MemberConfig{
			"member": {Username: "member", Password: hash, Founder: true},
			"guest":  {Username: "guest", Password: hash},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return &App{serviceGeneration: &serviceGeneration{accountSvc: account.NewService()}}
}

func TestAccountLoginAndPasswordHandlers(t *testing.T) {
	app := newAccountHandlerApp(t)
	callBehaviorHandler(t, app.accountLogin, http.MethodPost, "/api/account/login", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.accountLogin, http.MethodPost, "/api/account/login", `{"username":"member","password":"wrong"}`, nil, http.StatusUnauthorized, "用户名或密码错误")
	callBehaviorHandler(t, app.accountLogin, http.MethodPost, "/api/account/login", `{"username":"member","password":"secret"}`, nil, http.StatusOK, "登录成功")

	callBehaviorHandler(t, app.accountPasswordChange, http.MethodPut, "/api/account/password", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.accountPasswordChange, http.MethodPut, "/api/account/password", `{"oldPassword":"wrong","newPassword":"fresh1"}`, nil, http.StatusBadRequest, "原密码错误")
	callBehaviorHandler(t, app.accountPasswordChange, http.MethodPut, "/api/account/password", `{"oldPassword":"secret","newPassword":"fresh1"}`, nil, http.StatusOK, "密码修改成功")
	callBehaviorHandler(t, app.accountLogin, http.MethodPost, "/api/account/login", `{"username":"member","password":"fresh1"}`, nil, http.StatusOK, "登录成功")
}

func TestAccountTOTPHandlerFlow(t *testing.T) {
	app := newAccountHandlerApp(t)
	callBehaviorHandler(t, app.accountTwoFactorStatus, http.MethodGet, "/api/account/2fa/status", nil, nil, http.StatusOK, "enabled")

	c, w := caddyJSONContext(t, http.MethodPost, "/api/account/2fa/totp/begin", nil)
	app.accountTOTPBegin(c)
	filerStatus(t, w, http.StatusOK, "开始绑定")
	secret := ""
	if idx := strings.Index(w.Body.String(), `"secret":"`); idx >= 0 {
		rest := w.Body.String()[idx+len(`"secret":"`):]
		if end := strings.Index(rest, `"`); end >= 0 {
			secret = rest[:end]
		}
	}
	if secret == "" {
		t.Fatalf("missing TOTP secret in %s", w.Body.String())
	}
	code := secure.TOTPCode(secret, time.Now().Unix()/30)

	callBehaviorHandler(t, app.accountTOTPEnable, http.MethodPost, "/api/account/2fa/totp/enable", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.accountTOTPEnable, http.MethodPost, "/api/account/2fa/totp/enable", `{"secret":"`+secret+`","code":"000000"}`, nil, http.StatusBadRequest, "验证码无效")
	callBehaviorHandler(t, app.accountTOTPEnable, http.MethodPost, "/api/account/2fa/totp/enable", `{"secret":"`+secret+`","code":"`+code+`"}`, nil, http.StatusOK, "TOTP 二次验证已启用")
	callBehaviorHandler(t, app.accountTwoFactorStatus, http.MethodGet, "/api/account/2fa/status", nil, nil, http.StatusOK, `"enabled":true`)
	callBehaviorHandler(t, app.accountLogin, http.MethodPost, "/api/account/login", `{"username":"member","password":"secret"}`, nil, http.StatusOK, "twoFactorRequired")
	callBehaviorHandler(t, app.accountLogin, http.MethodPost, "/api/account/login", `{"username":"member","password":"secret","totpCode":"`+code+`"}`, nil, http.StatusOK, "登录成功")

	callBehaviorHandler(t, app.accountTOTPDisable, http.MethodPost, "/api/account/2fa/totp/disable", `{}`, nil, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.accountTOTPDisable, http.MethodPost, "/api/account/2fa/totp/disable", `{"code":"000000"}`, nil, http.StatusBadRequest, "验证码无效")
	callBehaviorHandler(t, app.accountTOTPDisable, http.MethodPost, "/api/account/2fa/totp/disable", `{"code":"`+code+`"}`, nil, http.StatusOK, "TOTP 二次验证已禁用")
}

func TestAccountMemberHandlerSuccessPaths(t *testing.T) {
	app := newAccountHandlerApp(t)
	callBehaviorHandler(t, app.accountMemberCreate, http.MethodPost, "/api/account/member", `{"username":"newbie","password":"password1"}`, nil, http.StatusOK, "成员添加成功")
	callBehaviorHandler(t, app.accountMemberCreate, http.MethodPost, "/api/account/member", `{"username":"newbie","password":"password1"}`, nil, http.StatusBadRequest, "")
	params := gin.Params{{Key: "username", Value: "newbie"}}
	callBehaviorHandler(t, app.accountMemberUpdate, http.MethodPut, "/api/account/member/newbie", `{"description":"updated"}`, params, http.StatusOK, "成员更新成功")
	callBehaviorHandler(t, app.accountMemberUpdate, http.MethodPut, "/api/account/member/missing", `{"description":"updated"}`, gin.Params{{Key: "username", Value: "missing"}}, http.StatusNotFound, "")
	callBehaviorHandler(t, app.accountMemberDelete, http.MethodDelete, "/api/account/member/newbie", nil, params, http.StatusOK, "成员删除成功")
	callBehaviorHandler(t, app.accountMemberDelete, http.MethodDelete, "/api/account/member/newbie", nil, params, http.StatusNotFound, "")
}

func TestAccountPasskeyCredentialHandlerSuccessPaths(t *testing.T) {
	app := newAccountHandlerApp(t)
	credentialID := "credential-1"
	if err := config.Update(context.Background(), func(draft *config.Snapshot) error {
		draft.Members["member"].Passkeys = []*config.PasskeyCredential{{IDBase64: credentialID, DisplayName: "old"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	params := gin.Params{{Key: "id", Value: credentialID}}
	callBehaviorHandler(t, app.accountPasskeyList, http.MethodGet, "/api/account/passkey/credentials", nil, nil, http.StatusOK, credentialID)
	callBehaviorHandler(t, app.accountPasskeyRename, http.MethodPut, "/api/account/passkey/credential/"+credentialID, `{}`, params, http.StatusBadRequest, "")
	callBehaviorHandler(t, app.accountPasskeyRename, http.MethodPut, "/api/account/passkey/credential/"+credentialID, `{"displayName":"renamed"}`, params, http.StatusOK, "凭证重命名成功")
	callBehaviorHandler(t, app.accountPasskeyRename, http.MethodPut, "/api/account/passkey/credential/missing", `{"displayName":"x"}`, gin.Params{{Key: "id", Value: "missing"}}, http.StatusNotFound, "")
	callBehaviorHandler(t, app.accountPasskeyDelete, http.MethodDelete, "/api/account/passkey/credential/"+credentialID, nil, params, http.StatusOK, "凭证删除成功")
	callBehaviorHandler(t, app.accountPasskeyDelete, http.MethodDelete, "/api/account/passkey/credential/"+credentialID, nil, params, http.StatusNotFound, "")
}

func TestAccountPasskeyHandlerErrorPaths(t *testing.T) {
	app := newAccountHandlerApp(t)
	for _, tt := range []struct {
		name    string
		handler gin.HandlerFunc
		method  string
		target  string
		body    any
		status  int
		message string
	}{
		{name: "register begin bind", handler: app.accountPasskeyRegisterBegin, method: http.MethodPost, target: "/api/account/passkey/register/begin", body: `[1]`, status: http.StatusBadRequest},
		{name: "register begin empty", handler: app.accountPasskeyRegisterBegin, method: http.MethodPost, target: "/api/account/passkey/register/begin", body: `{"displayName":"a"}`, status: http.StatusBadRequest},
		{name: "register finish missing session", handler: app.accountPasskeyRegisterFinish, method: http.MethodPost, target: "/api/account/passkey/register/finish", body: `{}`, status: http.StatusBadRequest, message: "缺少 sessionId"},
		{name: "register finish", handler: app.accountPasskeyRegisterFinish, method: http.MethodPost, target: "/api/account/passkey/register/finish?sessionId=missing", body: `{}`, status: http.StatusBadRequest},
		{name: "login begin bind", handler: app.accountPasskeyLoginBegin, method: http.MethodPost, target: "/api/account/passkey/login/begin", body: `[1]`, status: http.StatusBadRequest},
		{name: "login begin", handler: app.accountPasskeyLoginBegin, method: http.MethodPost, target: "/api/account/passkey/login/begin", body: `{}`, status: http.StatusBadRequest},
		{name: "login finish missing session", handler: app.accountPasskeyLoginFinish, method: http.MethodPost, target: "/api/account/passkey/login/finish", body: `{}`, status: http.StatusBadRequest, message: "缺少 sessionId"},
		{name: "login finish", handler: app.accountPasskeyLoginFinish, method: http.MethodPost, target: "/api/account/passkey/login/finish?sessionId=missing", body: `{}`, status: http.StatusBadRequest},
		{name: "oidc login", handler: app.accountOIDCLogin, method: http.MethodGet, target: "/api/account/oidc/login", status: http.StatusBadRequest},
		{name: "oidc exchange bind", handler: app.accountOIDCExchange, method: http.MethodPost, target: "/api/account/oidc/exchange", body: `[1]`, status: http.StatusBadRequest},
		{name: "oidc exchange", handler: app.accountOIDCExchange, method: http.MethodPost, target: "/api/account/oidc/exchange", body: `{"code":"invalid"}`, status: http.StatusBadRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			callBehaviorHandler(t, tt.handler, tt.method, tt.target, tt.body, nil, tt.status, tt.message)
		})
	}
}

func TestAccountOIDCCallbackReturnsToDeploymentPath(t *testing.T) {
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	svc := account.NewService()
	t.Cleanup(svc.Close)
	app := &App{serviceGeneration: &serviceGeneration{accountSvc: svc}}
	for _, tt := range []struct {
		name, redirectURL, want string
	}{
		{"unconfigured", "", "/"},
		{"root", "https://console.example.test/api/account/oidc/callback", "/"},
		{"subpath", "https://console.example.test/ops/isrvd/api/account/oidc/callback", "/ops/isrvd/"},
		{"encoded subpath", "https://console.example.test/my%20panel/api/account/oidc/callback?config=ignored", "/my%20panel/"},
		{"custom callback", "https://console.example.test/oidc-return", "/"},
		{"noncanonical path", "https://console.example.test/ops/../isrvd/api/account/oidc/callback", "/"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snapshot := *baseline
			snapshot.OIDC = nil
			if tt.redirectURL != "" {
				snapshot.OIDC = &config.OIDCConfig{RedirectURL: tt.redirectURL}
			}
			config.Publish(&snapshot)
			c, w := caddyJSONContext(t, http.MethodGet, "/api/account/oidc/callback?ignored=1", nil)
			c.Request.Header.Set("X-Forwarded-Prefix", "/other")
			app.accountOIDCCallback(c)
			location, err := w.Result().Location()
			if w.Code != http.StatusFound || err != nil || location.Host != "" || location.Scheme != "" || location.EscapedPath() != tt.want {
				t.Fatalf("callback status = %d, Location = %q, error = %v", w.Code, w.Header().Get("Location"), err)
			}
			if query := location.Query(); len(query) != 1 || query.Get("oidc_error") != "login_failed" {
				t.Fatalf("unexpected callback query: %v", query)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("callback lost cache or referrer protection")
			}
		})
	}
}
