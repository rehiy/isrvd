package app

import (
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/account"
)

// defineAccountRoutes 定义 Account 模块路由
func (app *App) defineAccountRoutes() []Route {
	return []Route{
		// 认证与登录
		{Method: "POST", Path: "/account/login", Handler: app.accountLogin, Module: "account", Label: "账号密码登录", Access: AccessAnon},
		// Passkey 登录（无需认证）
		{Method: "POST", Path: "/account/passkey/login/begin", Handler: app.accountPasskeyLoginBegin, Module: "account", Label: "开始 Passkey 登录", Access: AccessAnon},
		{Method: "POST", Path: "/account/passkey/login/finish", Handler: app.accountPasskeyLoginFinish, Module: "account", Label: "完成 Passkey 登录", Access: AccessAnon},
		// Passkey 注册/绑定（需要 account 模块对应路由权限，可按成员授权/撤销）
		{Method: "POST", Path: "/account/passkey/register/begin", Handler: app.accountPasskeyRegisterBegin, Module: "account", Label: "开始 Passkey 绑定"},
		{Method: "POST", Path: "/account/passkey/register/finish", Handler: app.accountPasskeyRegisterFinish, Module: "account", Label: "完成 Passkey 绑定"},
		{Method: "GET", Path: "/account/passkey/credentials", Handler: app.accountPasskeyCredentialList, Module: "account", Label: "查询 Passkey 凭证列表"},
		{Method: "PUT", Path: "/account/passkey/credential/:id", Handler: app.accountPasskeyCredentialNameUpdate, Module: "account", Label: "重命名 Passkey 凭证"},
		{Method: "DELETE", Path: "/account/passkey/credential/:id", Handler: app.accountPasskeyCredentialDelete, Module: "account", Label: "删除 Passkey 凭证"},
		// OIDC 登录
		{Method: "GET", Path: "/account/oidc/login", Handler: app.accountOIDCLogin, Module: "account", Label: "发起 OIDC 登录", Access: AccessAnon},
		{Method: "GET", Path: "/account/oidc/callback", Handler: app.accountOIDCCallback, Module: "account", Label: "处理 OIDC 回调", Access: AccessAnon},
		{Method: "POST", Path: "/account/oidc/exchange", Handler: app.accountOIDCExchange, Module: "account", Label: "交换 OIDC 登录码", Access: AccessAnon},
		// 凭证管理
		{Method: "POST", Path: "/account/token", Handler: app.accountTokenCreate, Module: "account", Label: "创建 API 令牌"},
		{Method: "PUT", Path: "/account/password", Handler: app.accountPasswordChange, Module: "account", Label: "修改当前用户密码", Access: AccessAuth},
		{Method: "GET", Path: "/account/2fa/status", Handler: app.accountTwoFactorStatus, Module: "account", Label: "查询二次验证状态"},
		{Method: "POST", Path: "/account/2fa/totp/begin", Handler: app.accountTOTPBegin, Module: "account", Label: "开始绑定 TOTP 二次验证"},
		{Method: "POST", Path: "/account/2fa/totp/enable", Handler: app.accountTOTPEnable, Module: "account", Label: "启用 TOTP 二次验证"},
		{Method: "POST", Path: "/account/2fa/totp/disable", Handler: app.accountTOTPDisable, Module: "account", Label: "禁用 TOTP 二次验证"},
		// 路由权限
		{Method: "GET", Path: "/account/routes", Handler: app.accountRouteList, Module: "account", Label: "查询路由权限列表", Access: AccessAuth},
		// 成员管理
		{Method: "GET", Path: "/account/members", Handler: app.accountMemberList, Module: "account", Label: "查询成员列表"},
		{Method: "POST", Path: "/account/member", Handler: app.accountMemberCreate, Module: "account", Label: "创建成员"},
		{Method: "PUT", Path: "/account/member/:username", Handler: app.accountMemberUpdate, Module: "account", Label: "更新成员"},
		{Method: "DELETE", Path: "/account/member/:username", Handler: app.accountMemberDelete, Module: "account", Label: "删除成员"},
	}
}

// accountLogin 校验用户名密码并签发 JWT Token
func (app *App) accountLogin(c *gin.Context) {
	var req account.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := app.accountSvc.Login(req)
	if err != nil {
		respondError(c, http.StatusUnauthorized, err.Error())
		return
	}
	respondSuccess(c, "登录成功", resp)
}

// accountPasskeyRegisterBegin 开始 Passkey 注册
func (app *App) accountPasskeyRegisterBegin(c *gin.Context) {
	var req struct {
		DisplayName string `json:"displayName"` // 凭证展示名称（可选）
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := app.accountSvc.PasskeyRegistrationBegin(c.GetString("username"), req.DisplayName)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "开始注册", resp)
}

// accountPasskeyRegisterFinish 完成 Passkey 注册
// sessionId 通过 query param 传递，body 完整留给 go-webauthn 解析
func (app *App) accountPasskeyRegisterFinish(c *gin.Context) {
	sessionID := c.Query("sessionId")
	if sessionID == "" {
		respondError(c, http.StatusBadRequest, "缺少 sessionId")
		return
	}
	if err := app.accountSvc.PasskeyRegistrationFinish(c.Request, c.GetString("username"), sessionID); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "Passkey 注册成功", nil)
}

// accountPasskeyLoginBegin 开始 Passkey 登录
func (app *App) accountPasskeyLoginBegin(c *gin.Context) {
	var req struct {
		Username string `json:"username"` // 用户名（可选，为空时允许任意用户登录）
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := app.accountSvc.PasskeyLoginBegin(req.Username)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "开始登录", resp)
}

// accountPasskeyLoginFinish 完成 Passkey 登录
// sessionId 通过 query param 传递，body 完整留给 go-webauthn 解析
func (app *App) accountPasskeyLoginFinish(c *gin.Context) {
	sessionID := c.Query("sessionId")
	if sessionID == "" {
		respondError(c, http.StatusBadRequest, "缺少 sessionId")
		return
	}
	resp, err := app.accountSvc.PasskeyLoginFinish(c.Request, sessionID)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "登录成功", resp)
}

func oidcBrowserCookie(c *gin.Context) http.Cookie {
	cookie := http.Cookie{
		Name: "isrvd-oidc-browser", Path: "/", MaxAge: 12 * 60,
		HttpOnly: true, Secure: oidcCookieSecure(c), SameSite: http.SameSiteLaxMode,
	}
	if cookie.Secure {
		cookie.Name = "__Host-" + cookie.Name
	}
	value, _ := c.Cookie(cookie.Name)
	if decoded, err := base64.RawURLEncoding.DecodeString(value); err == nil && len(decoded) == 32 {
		cookie.Value = value
	}
	return cookie
}

func oidcCookieSecure(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	if oidcConfig := config.Current().OIDC; oidcConfig != nil {
		redirect, err := url.Parse(oidcConfig.RedirectURL)
		return err == nil && redirect.Scheme == "https"
	}
	return false
}

// accountOIDCLogin 跳转到 OIDC Provider 登录页
func (app *App) accountOIDCLogin(c *gin.Context) {
	cookie := oidcBrowserCookie(c)
	if cookie.Value == "" {
		var random [32]byte
		rand.Read(random[:])
		cookie.Value = base64.RawURLEncoding.EncodeToString(random[:])
	}
	loginURL, err := app.accountSvc.OIDCLoginURL(c.Request.Context(), cookie.Value)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	http.SetCookie(c.Writer, &cookie)
	c.Redirect(http.StatusFound, loginURL)
}

func oidcReturnPath(conf *config.OIDCConfig) string {
	if conf == nil {
		return "/"
	}
	redirect, err := url.Parse(conf.RedirectURL)
	if err != nil {
		return "/"
	}
	prefix, ok := strings.CutSuffix(redirect.Path, "/api/account/oidc/callback")
	if !ok || prefix == "/" || !strings.HasPrefix(prefix, "/") || path.Clean(prefix) != prefix || strings.Contains(prefix, `\`) {
		return "/"
	}
	return (&url.URL{Path: prefix + "/"}).EscapedPath()
}

// accountOIDCCallback 处理 OIDC Provider 回调
func (app *App) accountOIDCCallback(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	returnPath := oidcReturnPath(config.Current().OIDC)
	code, err := app.accountSvc.OIDCCallback(c.Request.Context(), c.Request.URL.Query(), oidcBrowserCookie(c).Value)
	if err != nil {
		c.Redirect(http.StatusFound, returnPath+"?oidc_error="+url.QueryEscape(err.Error()))
		return
	}
	c.Redirect(http.StatusFound, returnPath+"?oidc_code="+url.QueryEscape(code))
}

// accountOIDCExchange 使用一次性登录码换取 JWT Token
func (app *App) accountOIDCExchange(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req account.OIDCExchangeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := app.accountSvc.OIDCExchange(req.Code, oidcBrowserCookie(c).Value)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "登录成功", resp)
}

// accountTokenCreate 创建长效 API Token
func (app *App) accountTokenCreate(c *gin.Context) {
	var req account.CreateApiTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	username := c.GetString("username")
	resp, err := app.accountSvc.APITokenCreate(username, req)
	respondResultMsg(c, "令牌创建成功", resp, err)
}

// accountPasswordChange 修改当前用户密码
func (app *App) accountPasswordChange(c *gin.Context) {
	var req account.ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	username := c.GetString("username")
	if err := app.accountSvc.PasswordChange(username, req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "密码修改成功", nil)
}

// accountTwoFactorStatus 查询当前用户二次验证状态
func (app *App) accountTwoFactorStatus(c *gin.Context) {
	username := c.GetString("username")
	resp, err := app.accountSvc.TwoFactorStatus(username)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "查询成功", resp)
}

// accountTOTPBegin 开始绑定 TOTP 二次验证
func (app *App) accountTOTPBegin(c *gin.Context) {
	username := c.GetString("username")
	resp, err := app.accountSvc.TOTPBegin(username)
	if err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "开始绑定", resp)
}

// accountTOTPEnable 启用 TOTP 二次验证
func (app *App) accountTOTPEnable(c *gin.Context) {
	var req account.TOTPVerifyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	username := c.GetString("username")
	if err := app.accountSvc.TOTPEnable(username, req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "TOTP 二次验证已启用", nil)
}

// accountTOTPDisable 禁用 TOTP 二次验证
func (app *App) accountTOTPDisable(c *gin.Context) {
	var req account.TOTPVerifyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	username := c.GetString("username")
	if err := app.accountSvc.TOTPDisable(username, req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	respondSuccess(c, "TOTP 二次验证已禁用", nil)
}

// accountRouteList 返回本机及装配层额外提供的路由权限元信息。
func (app *App) accountRouteList(c *gin.Context) {
	routes := slices.Collect(maps.Values(app.routeIndex))
	routes = append(routes, app.options.PermissionRoutes...)
	slices.SortFunc(routes, func(a, b Route) int {
		return cmp.Or(cmp.Compare(a.Module, b.Module), cmp.Compare(a.Key, b.Key))
	})
	respondSuccess(c, "ok", routes)
}

// accountMemberList 列出所有成员
func (app *App) accountMemberList(c *gin.Context) {
	respondSuccess(c, "ok", app.accountSvc.MemberList())
}

// accountMemberCreate 新建成员
func (app *App) accountMemberCreate(c *gin.Context) {
	var req account.MemberUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.accountSvc.MemberCreate(req); err != nil {
		switch {
		case errors.Is(err, account.ErrInvalidRequest), errors.Is(err, account.ErrMemberExists):
			respondError(c, http.StatusBadRequest, err.Error())
		default:
			respondError(c, http.StatusInternalServerError, err.Error())
		}
		return
	}
	respondSuccess(c, "成员添加成功", nil)
}

// accountMemberUpdate 更新成员
func (app *App) accountMemberUpdate(c *gin.Context) {
	username := c.Param("username")
	var req account.MemberUpsertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.accountSvc.MemberUpdate(username, req); err != nil {
		if errors.Is(err, account.ErrMemberNotFound) {
			respondError(c, http.StatusNotFound, err.Error())
		} else {
			respondError(c, http.StatusInternalServerError, err.Error())
		}
		return
	}
	respondSuccess(c, "成员更新成功", nil)
}

// accountMemberDelete 删除成员
func (app *App) accountMemberDelete(c *gin.Context) {
	username := c.Param("username")
	if err := app.accountSvc.MemberDelete(username); err != nil {
		switch {
		case errors.Is(err, account.ErrMemberNotFound):
			respondError(c, http.StatusNotFound, err.Error())
		default:
			respondError(c, http.StatusInternalServerError, err.Error())
		}
		return
	}
	respondSuccess(c, "成员删除成功", nil)
}

// accountPasskeyCredentialList 查询当前用户的 Passkey 凭证列表
func (app *App) accountPasskeyCredentialList(c *gin.Context) {
	username := c.GetString("username")
	credentials, err := app.accountSvc.PasskeyCredentialList(username)
	respondResultMsg(c, "查询成功", credentials, err)
}

// accountPasskeyCredentialNameUpdate 重命名当前用户的指定 Passkey 凭证
func (app *App) accountPasskeyCredentialNameUpdate(c *gin.Context) {
	username := c.GetString("username")
	credentialID := c.Param("id")
	var req struct {
		DisplayName string `json:"displayName" binding:"required"` // 新的凭证展示名称
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := app.accountSvc.PasskeyCredentialNameUpdate(username, credentialID, req.DisplayName); err != nil {
		switch {
		case errors.Is(err, account.ErrPasskeyNotFound):
			respondError(c, http.StatusNotFound, err.Error())
		default:
			respondError(c, http.StatusInternalServerError, err.Error())
		}
		return
	}
	respondSuccess(c, "凭证重命名成功", nil)
}

// accountPasskeyCredentialDelete 删除当前用户的指定 Passkey 凭证
func (app *App) accountPasskeyCredentialDelete(c *gin.Context) {
	username := c.GetString("username")
	credentialID := c.Param("id")
	if err := app.accountSvc.PasskeyCredentialDelete(username, credentialID); err != nil {
		switch {
		case errors.Is(err, account.ErrPasskeyNotFound):
			respondError(c, http.StatusNotFound, err.Error())
		default:
			respondError(c, http.StatusInternalServerError, err.Error())
		}
		return
	}
	respondSuccess(c, "凭证删除成功", nil)
}
