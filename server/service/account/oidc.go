package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rehiy/libgo/logman"
	"golang.org/x/oauth2"

	"isrvd/server/config"
)

const (
	// oidcStateTTL 是登录请求从发起到回调的有效期。
	oidcStateTTL = 10 * time.Minute
	// oidcLoginCodeTTL 是一次性登录码的有效期。
	oidcLoginCodeTTL = 2 * time.Minute
	// oidcProviderTTL 是提供者元数据的缓存时间。
	oidcProviderTTL = 10 * time.Minute
	// oidcStateMaxSize 是待回调登录请求的数量上限。
	oidcStateMaxSize = 1000
	// oidcLoginCodeMaxSize 是未使用登录码的数量上限。
	oidcLoginCodeMaxSize = 1000
	// oidcLoginCodeMaxPerUser 是单个成员未使用登录码的数量上限。
	oidcLoginCodeMaxPerUser = 10
)

// ─── 公开业务方法 ──────────

// oidcState 保存授权请求的临时状态（state → nonce 映射）
type oidcState struct {
	Nonce     string
	Browser   [sha256.Size]byte
	ExpiresAt time.Time
}

// OIDCLoginURL 生成 OIDC 授权跳转地址
func (s *Service) OIDCLoginURL(ctx context.Context, browser string) (string, error) {
	if browser == "" {
		return "", errors.New("OIDC 登录失败，请重试")
	}
	_, oauthConfig, err := s.newOAuthConfig(ctx, config.Current().OIDC)
	if err != nil {
		return "", err
	}

	state, err := randomToken()
	if err != nil {
		return "", fmt.Errorf("生成 state 失败: %w", err)
	}
	nonce, err := randomToken()
	if err != nil {
		return "", fmt.Errorf("生成 nonce 失败: %w", err)
	}

	s.oidcMu.Lock()
	now := time.Now()
	for key, value := range s.oidcStates {
		if value.ExpiresAt.Before(now) {
			delete(s.oidcStates, key)
		}
	}
	if len(s.oidcStates) >= oidcStateMaxSize {
		s.oidcMu.Unlock()
		return "", fmt.Errorf("OIDC 登录请求过多，请稍后重试")
	}
	s.oidcStates[state] = oidcState{Nonce: nonce, Browser: sha256.Sum256([]byte(browser)), ExpiresAt: now.Add(oidcStateTTL)}
	s.oidcMu.Unlock()

	return oauthConfig.AuthCodeURL(state, oidc.Nonce(nonce)), nil
}

// oidcLoginCode 保存验证通过后的一次性登录码（loginCode → username 映射）
type oidcLoginCode struct {
	Username  string
	Browser   [sha256.Size]byte
	ExpiresAt time.Time
}

// OIDCCallback 校验 OIDC 回调，成功时返回一次性登录码
func (s *Service) OIDCCallback(ctx context.Context, query url.Values, browser string) (string, error) {
	snapshot := config.Current()
	if errText := query.Get("error"); errText != "" {
		logman.Warn("OIDC callback error from IdP", "error", errText,
			"error_description", query.Get("error_description"))
		return "", fmt.Errorf("OIDC 登录失败，请重试")
	}

	code := query.Get("code")
	if code == "" || browser == "" {
		return "", errors.New("OIDC 登录失败，请重试")
	}

	binding := sha256.Sum256([]byte(browser))
	nonce, ok := s.consumeOIDCState(query.Get("state"), binding)
	if !ok {
		return "", errors.New("OIDC 登录失败，请重试")
	}

	provider, oauthConfig, err := s.newOAuthConfig(ctx, snapshot.OIDC)
	if err != nil {
		return "", err
	}

	// 使用授权码换取 token
	token, err := oauthConfig.Exchange(ctx, code)
	if err != nil {
		logman.Warn("OIDC code exchange failed", "error", err)
		return "", fmt.Errorf("OIDC 登录失败，请重试")
	}

	// 从授权码中提取 ID Token
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return "", fmt.Errorf("OIDC 登录失败，请重试")
	}

	// 验证 id_token 签名和 claims
	idToken, err := provider.Verifier(&oidc.Config{ClientID: snapshot.OIDC.ClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		logman.Warn("OIDC id_token verify failed", "error", err)
		return "", fmt.Errorf("OIDC 登录失败，请重试")
	}

	// nonce 统一返回相同错误消息，避免 oracle 攻击
	if idToken.Nonce != nonce {
		logman.Warn("OIDC nonce mismatch")
		return "", fmt.Errorf("OIDC 登录失败，请重试")
	}

	// 提取用户名：优先从 id_token claims 读，回落到 UserInfo endpoint
	username, err := oidcUsername(ctx, provider, oauthConfig.TokenSource(ctx, token), idToken, snapshot.OIDC.UsernameClaim)
	if err != nil {
		logman.Warn("OIDC username claim error", "error", err, "claim", snapshot.OIDC.UsernameClaim)
		return "", fmt.Errorf("OIDC 登录失败，请重试")
	}

	if _, exists := snapshot.Members[username]; !exists {
		logman.Warn("OIDC user not in members", "username", username)
		return "", fmt.Errorf("用户未配置，请联系管理员添加成员")
	}

	loginCode, err := randomToken()
	if err != nil {
		return "", fmt.Errorf("生成登录码失败: %w", err)
	}

	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	now := time.Now()
	memberCodes := 0
	for key, value := range s.oidcLoginCodes {
		if !now.Before(value.ExpiresAt) {
			delete(s.oidcLoginCodes, key)
			continue
		}
		if value.Username == username {
			memberCodes++
		}
	}
	if len(s.oidcLoginCodes) >= oidcLoginCodeMaxSize || memberCodes >= oidcLoginCodeMaxPerUser {
		return "", errors.New("OIDC 登录请求过多，请稍后重试")
	}
	s.oidcLoginCodes[loginCode] = oidcLoginCode{Username: username, Browser: binding, ExpiresAt: now.Add(oidcLoginCodeTTL)}

	return loginCode, nil
}

// OIDCExchangeRequest OIDC 一次性登录码交换请求
type OIDCExchangeRequest struct {
	Code string `json:"code" binding:"required"` // OIDC 授权码
}

// OIDCExchange 使用一次性登录码换取系统 JWT
func (s *Service) OIDCExchange(code, browser string) (*LoginResponse, error) {
	username, ok := s.consumeOIDCLoginCode(code, browser)
	if !ok {
		return nil, fmt.Errorf("登录码无效或已过期")
	}
	return s.issueLoginToken(config.Current(), username)
}

// ─── 内部方法 ───

// oidcProviderCache 缓存 OIDC Provider，避免每次请求都重新拉取元数据
type oidcProviderCache struct {
	mu        sync.Mutex
	provider  *oidc.Provider
	issuerURL string
	expiresAt time.Time
}

// get 返回缓存的 OIDC Provider，过期或 issuer 变更时重新发现。
func (c *oidcProviderCache) get(ctx context.Context, issuerURL string) (*oidc.Provider, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.provider != nil && c.issuerURL == issuerURL && time.Now().Before(c.expiresAt) {
		return c.provider, nil
	}

	p, err := oidc.NewProvider(ctx, issuerURL)
	if err != nil {
		return nil, fmt.Errorf("OIDC Provider 初始化失败: %w", err)
	}
	c.provider = p
	c.issuerURL = issuerURL
	c.expiresAt = time.Now().Add(oidcProviderTTL)
	return p, nil
}

// newOAuthConfig 构建 oauth2.Config，供 OIDCLoginURL 和 OIDCCallback 共用
func (s *Service) newOAuthConfig(ctx context.Context, conf *config.OIDCConfig) (*oidc.Provider, *oauth2.Config, error) {
	if conf == nil || !conf.Enabled || conf.IssuerURL == "" || conf.ClientID == "" {
		return nil, nil, fmt.Errorf("OIDC 未启用或配置不完整")
	}
	provider, err := s.oidcProvider.get(ctx, conf.IssuerURL)
	if err != nil {
		return nil, nil, err
	}
	oauthConfig := &oauth2.Config{
		ClientID:     conf.ClientID,
		ClientSecret: conf.ClientSecret,
		RedirectURL:  conf.RedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       oidcScopes(conf.Scopes),
	}
	return provider, oauthConfig, nil
}

// consumeOIDCState 仅允许发起登录的浏览器使用一次 state，并返回 nonce。
func (s *Service) consumeOIDCState(state string, binding [sha256.Size]byte) (string, bool) {
	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	stored, ok := s.oidcStates[state]
	if !ok {
		return "", false
	}
	if !time.Now().Before(stored.ExpiresAt) {
		delete(s.oidcStates, state)
		return "", false
	}
	if stored.Browser != binding {
		return "", false
	}
	delete(s.oidcStates, state)
	return stored.Nonce, true
}

// consumeOIDCLoginCode 消费一次性登录码，返回对应用户名
func (s *Service) consumeOIDCLoginCode(code, browser string) (string, bool) {
	if code == "" || browser == "" {
		return "", false
	}
	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	stored, ok := s.oidcLoginCodes[code]
	if !ok {
		return "", false
	}
	if !time.Now().Before(stored.ExpiresAt) {
		delete(s.oidcLoginCodes, code)
		return "", false
	}
	if stored.Browser != sha256.Sum256([]byte(browser)) {
		return "", false
	}
	delete(s.oidcLoginCodes, code)
	return stored.Username, true
}

// ─── 辅助函数 ───

// oidcUsername 从 id_token claims 或 UserInfo endpoint 中提取用户名
func oidcUsername(ctx context.Context, provider *oidc.Provider, tokenSource oauth2.TokenSource, idToken *oidc.IDToken, claimName string) (string, error) {
	claimName = strings.TrimSpace(claimName)
	if claimName == "" || claimName == "sub" {
		return idToken.Subject, nil
	}

	// 先尝试从 id_token 读取
	var idClaims map[string]any
	if err := idToken.Claims(&idClaims); err == nil {
		if v, _ := idClaims[claimName].(string); strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), nil
		}
	}

	// 回落到 UserInfo endpoint
	userInfo, err := provider.UserInfo(ctx, tokenSource)
	if err != nil {
		return "", fmt.Errorf("获取 UserInfo 失败: %w", err)
	}
	if userInfo.Subject == "" || userInfo.Subject != idToken.Subject {
		return "", errors.New("UserInfo 主体与 ID Token 不一致")
	}
	var uClaims map[string]any
	if err := userInfo.Claims(&uClaims); err != nil {
		return "", fmt.Errorf("UserInfo claims 解析失败")
	}
	value, _ := uClaims[claimName].(string)
	if value = strings.TrimSpace(value); value == "" {
		return "", fmt.Errorf("OIDC claim %s 为空", claimName)
	}
	return value, nil
}

// oidcScopes 规整 scopes 列表，确保包含 openid
func oidcScopes(scopes []string) []string {
	result := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if s = strings.TrimSpace(s); s != "" {
			result = append(result, s)
		}
	}
	if !slices.Contains(result, "openid") {
		result = append([]string{"openid"}, result...)
	}
	return result
}

// randomToken 生成 32 字节的随机 URL-safe token
func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
