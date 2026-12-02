package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Version 版本信息（编译时通过脚本注入）
var Version = "v0.0.0"

// SecretKeep 处理"留空保留原值"的密钥类字段：
// newVal 去除首尾空白后为空则返回 oldVal，否则返回去除首尾空白后的 newVal。
// 所有可由 API 写入且响应时不回显的密钥（JWT、OIDC、Copilot、APISIX、镜像仓库密码、Caddy 私钥等）
// 统一使用本函数，避免各处对空白的处理不一致。
func SecretKeep(newVal, oldVal string) string {
	newVal = strings.TrimSpace(newVal)
	if newVal == "" {
		return oldVal
	}
	return newVal
}

// ServerNormalize 填充 Server 默认值并归一化路径
func ServerNormalize(server *ServerConfig) *ServerConfig {
	if server == nil {
		server = &ServerConfig{}
	}
	server.Title = strings.TrimSpace(server.Title)
	if server.ListenAddr == "" {
		server.ListenAddr = ":8080"
	}
	if server.JWTExpiration == 0 {
		server.JWTExpiration = 86400
	}
	if server.MaxUploadSize == 0 {
		server.MaxUploadSize = 100 << 20
	}
	if server.RootDirectory == "" {
		server.RootDirectory = "."
	}
	if !filepath.IsAbs(server.RootDirectory) {
		if abs, err := filepath.Abs(server.RootDirectory); err == nil {
			server.RootDirectory = abs
		}
	}
	return server
}

// normalizeTHA 填充 THA 默认值
func normalizeTHA(tha *THAConfig) *THAConfig {
	if tha == nil {
		tha = &THAConfig{}
	}
	if tha.HeaderName == "" {
		tha.HeaderName = "X-Username"
	}
	// 未配置可信代理来源时默认仅信任本机，避免可直连服务端口的客户端伪造用户名 Header
	if len(tha.TrustedCIDRs) == 0 {
		tha.TrustedCIDRs = []string{"127.0.0.1/32", "::1/128"}
	}
	return tha
}

// normalizeOIDC 填充 OIDC 默认值
func normalizeOIDC(oidc *OIDCConfig) *OIDCConfig {
	if oidc == nil {
		oidc = &OIDCConfig{}
	}
	if oidc.UsernameClaim == "" {
		oidc.UsernameClaim = "sub"
	}
	if len(oidc.Scopes) == 0 {
		oidc.Scopes = []string{"openid", "profile", "email"}
	}
	return oidc
}

// normalizePasskey 填充 Passkey 默认值
func normalizePasskey(passkey *PasskeyConfig) *PasskeyConfig {
	if passkey == nil {
		passkey = &PasskeyConfig{}
	}
	if passkey.Timeout == 0 {
		passkey.Timeout = 60000
	}
	return passkey
}

// normalizePassword 填充 Password 默认值
func normalizePassword(password *PasswordConfig) *PasswordConfig {
	if password == nil {
		password = &PasswordConfig{}
	}
	if password.MinLength == 0 {
		password.MinLength = 6
	}
	return password
}

// normalizeMonitor 填充 Monitor 默认值
func normalizeMonitor(monitor *MonitorConfig) *MonitorConfig {
	if monitor == nil {
		monitor = &MonitorConfig{}
	}
	switch monitor.Interval {
	case 5, 15, 30, 60:
	default:
		monitor.Interval = 0
	}
	return monitor
}

// ErrInvalidNotifyConfig 表示提交的应用故障告警阈值无效。
var ErrInvalidNotifyConfig = errors.New("故障告警配置无效")

const (
	restartThresholdMin     = 1
	restartThresholdMax     = 10000
	restartThresholdDefault = 3
	restartWindowMin        = 30
	restartWindowMax        = 86400
	restartWindowDefault    = 300
	certificateDaysMin      = 1
	certificateDaysMax      = 3650
	certificateDaysDefault  = 14
)

// ValidateNotifyUpdate 校验显式提交的应用故障告警；0 或缺省表示使用默认值。
func ValidateNotifyUpdate(value *NotifyConfig) error {
	if value == nil || value.Events == nil {
		return nil
	}
	events := value.Events
	if !validFaultAlertInput(events.RestartThreshold, restartThresholdMin, restartThresholdMax) ||
		!validFaultAlertInput(events.RestartWindow, restartWindowMin, restartWindowMax) ||
		!validFaultAlertInput(events.CertificateDays, certificateDaysMin, certificateDaysMax) {
		return fmt.Errorf("%w：重启次数为 %d–%d，窗口为 %d–%d 秒，证书提前天数为 %d–%d；0 使用默认值",
			ErrInvalidNotifyConfig, restartThresholdMin, restartThresholdMax, restartWindowMin, restartWindowMax, certificateDaysMin, certificateDaysMax)
	}
	return nil
}

// FaultAlertNormalize 兼容旧配置中的缺省或越界阈值；不自动开启告警。
func FaultAlertNormalize(events *FaultAlertConfig) FaultAlertConfig {
	var result FaultAlertConfig
	if events != nil {
		result = *events
	}
	result.RestartThreshold = normalizeFaultAlertValue(result.RestartThreshold, restartThresholdMin, restartThresholdMax, restartThresholdDefault)
	result.RestartWindow = normalizeFaultAlertValue(result.RestartWindow, restartWindowMin, restartWindowMax, restartWindowDefault)
	result.CertificateDays = normalizeFaultAlertValue(result.CertificateDays, certificateDaysMin, certificateDaysMax, certificateDaysDefault)
	return result
}

func validFaultAlertInput(value, minValue, maxValue int) bool {
	return value == 0 || value >= minValue && value <= maxValue
}

func normalizeFaultAlertValue(value, minValue, maxValue, defaultValue int) int {
	if value == 0 || !validFaultAlertInput(value, minValue, maxValue) {
		return defaultValue
	}
	return value
}

// normalizeNotify 保证应用故障配置完整，并保留旧配置的关闭状态。
func normalizeNotify(value *NotifyConfig) *NotifyConfig {
	result := &NotifyConfig{}
	if value != nil {
		*result = *value
	}
	events := FaultAlertNormalize(result.Events)
	result.Events = &events
	return result
}
