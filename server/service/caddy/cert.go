package caddy

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rehiy/libgo/certify"

	"isrvd/pkgs/caddy"
	"isrvd/server/config"
)

// ─── SSL 证书 CRUD ───

// CertForm SSL 证书统一编辑模型
//
// 通过 Source 区分四种来源：
//   - file：load_files，Certificate/KeyContent 为磁盘文件路径
//   - pem：load_pem，Certificate/KeyContent 为 PEM 文本
//   - automate：automation.policies[].subjects，Subject 为域名
//   - cached：运行时文件缓存（只读），Subject 为域名，含有效期字段
type CertForm struct {
	AlertKey    string   `json:"-"`
	Key         string   `json:"key,omitempty"`         // 复合主键 <source>-<index>，cached 为 cached-<相对路径>；仅响应使用，请求中被忽略
	Source      string   `json:"source"`                // file / pem / automate / cached
	Subject     string   `json:"subject,omitempty"`     // automate/cached：目标域名；file/pem：解析自证书 CN
	Certificate string   `json:"certificate,omitempty"` // file：证书文件路径；pem：证书 PEM 文本
	KeyContent  string   `json:"keyContent,omitempty"`  // file：私钥文件路径；pem：私钥 PEM 文本（响应时不返回）
	Tags        []string `json:"tags,omitempty"`        // Caddy 内部标签（file/pem 可选）
	Format      string   `json:"format,omitempty"`      // 证书格式，仅 file 使用（默认 PEM）

	// 以下字段由证书内容解析填充，automate 类型无证书文件故留空
	Issuer    string     `json:"issuer,omitempty"`    // 签发机构 Common Name
	NotBefore *time.Time `json:"notBefore,omitempty"` // 证书生效时间
	NotAfter  *time.Time `json:"notAfter,omitempty"`  // 证书过期时间
	SANs      []string   `json:"sans,omitempty"`      // Subject Alternative Names（DNS）
}

// CertList 列出所有证书（合并四种来源：file / pem / automate / cached）
func (s *Service) CertList(ctx context.Context) ([]CertForm, bool, error) {
	cfg, err := s.client.ConfigAll(ctx)
	if err != nil {
		return nil, false, err
	}
	list, complete := s.certListFromConfig(ctx, cfg)
	return list, complete, ctx.Err()
}

// certListFromConfig 返回可展示的证书及列表是否完整，过滤没有到期时间的缓存证书。
func (s *Service) certListFromConfig(ctx context.Context, cfg *caddy.Config) ([]CertForm, bool) {
	all, complete := s.collectCerts(ctx, cfg)
	return slices.DeleteFunc(all, func(form CertForm) bool {
		return form.Source == CertSourceCached && form.NotAfter == nil
	}), complete
}

// CertListForAlerts 保留存在但暂时不可解析的证书，并说明缓存扫描是否完整。
func (s *Service) CertListForAlerts(ctx context.Context) ([]CertForm, bool, error) {
	cfg, err := s.client.ConfigAll(ctx)
	if err != nil {
		return nil, false, err
	}
	all, complete := s.collectCerts(ctx, cfg)
	return slices.DeleteFunc(all, func(form CertForm) bool {
		return form.Source == CertSourceAutomate
	}), complete, ctx.Err()
}

// collectCerts 汇总文件、PEM、自动管理与缓存证书，同时返回列表是否完整。
func (s *Service) collectCerts(ctx context.Context, cfg *caddy.Config) ([]CertForm, bool) {
	out := make([]CertForm, 0)
	if cfg.Apps != nil && cfg.Apps.TLS != nil {
		tls := cfg.Apps.TLS
		if tls.Certificates != nil {
			for i, f := range tls.Certificates.LoadFiles {
				form := CertForm{
					Key:         buildCertKey(CertSourceFile, i),
					Source:      CertSourceFile,
					AlertKey:    "file:" + f.Certificate,
					Certificate: f.Certificate,
					Tags:        f.Tags,
					Format:      f.Format,
				}
				fillCertInfo(&form, parseCertFile(f.Certificate))
				out = append(out, form)
			}
			for i, p := range tls.Certificates.LoadPEM {
				form := CertForm{
					Key:         buildCertKey(CertSourcePEM, i),
					Source:      CertSourcePEM,
					Certificate: p.Certificate,
					Tags:        p.Tags,
				}
				cert := certify.PEMParse([]byte(p.Certificate))
				if cert != nil {
					form.AlertKey = pemIdentity(cert)
				}
				fillCertInfo(&form, cert)
				out = append(out, form)
			}
		}
		if tls.Automation != nil {
			idx := 0
			for _, policy := range tls.Automation.Policies {
				for _, subject := range policy.Subjects {
					out = append(out, CertForm{
						Key:     buildCertKey(CertSourceAutomate, idx),
						Source:  CertSourceAutomate,
						Subject: subject,
					})
					idx++
				}
			}
		}
	}

	cached, complete := scanCertCache(ctx, cfg.Storage)
	return append(out, cached...), complete
}

// CertCreate 创建证书
func (s *Service) CertCreate(ctx context.Context, req CertForm) error {
	if err := validateCertForm(req, true); err != nil {
		return err
	}
	return s.client.ConfigMutate(ctx, func(cfg *caddy.Config) error {
		tls := ensureTLS(cfg)
		switch req.Source {
		case CertSourceFile:
			ensureCerts(tls).LoadFiles = append(tls.Certificates.LoadFiles, caddy.TLSLoadFile{
				Certificate: req.Certificate,
				Key:         config.SecretKeep(req.KeyContent, ""),
				Tags:        req.Tags,
				Format:      req.Format,
			})
		case CertSourcePEM:
			ensureCerts(tls).LoadPEM = append(tls.Certificates.LoadPEM, caddy.TLSLoadPEM{
				Certificate: req.Certificate,
				Key:         config.SecretKeep(req.KeyContent, ""),
				Tags:        req.Tags,
			})
		case CertSourceAutomate:
			appendAutomateSubject(tls, req.Subject)
		}
		return nil
	})
}

// CertUpdate 更新证书（按 key 定位）
func (s *Service) CertUpdate(ctx context.Context, key string, req CertForm) error {
	source, index, err := parseCertKey(key)
	if err != nil {
		return err
	}
	if req.Source != "" && req.Source != source {
		return fmt.Errorf("不支持跨来源更新（%s → %s）", source, req.Source)
	}
	req.Source = source
	if err := validateCertForm(req, false); err != nil {
		return err
	}

	return s.client.ConfigMutate(ctx, func(cfg *caddy.Config) error {
		tls := ensureTLS(cfg)
		switch source {
		case CertSourceFile:
			if tls.Certificates == nil || index < 0 || index >= len(tls.Certificates.LoadFiles) {
				return fmt.Errorf("证书不存在")
			}
			item := &tls.Certificates.LoadFiles[index]
			item.Certificate = req.Certificate
			item.Key = config.SecretKeep(req.KeyContent, item.Key)
			item.Tags = req.Tags
			item.Format = req.Format
		case CertSourcePEM:
			if tls.Certificates == nil || index < 0 || index >= len(tls.Certificates.LoadPEM) {
				return fmt.Errorf("证书不存在")
			}
			item := &tls.Certificates.LoadPEM[index]
			item.Certificate = req.Certificate
			item.Key = config.SecretKeep(req.KeyContent, item.Key)
			item.Tags = req.Tags
		case CertSourceAutomate:
			if !replaceAutomateSubject(tls, index, req.Subject) {
				return fmt.Errorf("证书不存在")
			}
		}
		return nil
	})
}

// CertDelete 删除证书
func (s *Service) CertDelete(ctx context.Context, key string) error {
	source, index, err := parseCertKey(key)
	if err != nil {
		return err
	}
	return s.client.ConfigMutate(ctx, func(cfg *caddy.Config) error {
		tls := ensureTLS(cfg)
		switch source {
		case CertSourceFile:
			if tls.Certificates == nil || index < 0 || index >= len(tls.Certificates.LoadFiles) {
				return fmt.Errorf("证书不存在")
			}
			tls.Certificates.LoadFiles = slices.Delete(tls.Certificates.LoadFiles, index, index+1)
		case CertSourcePEM:
			if tls.Certificates == nil || index < 0 || index >= len(tls.Certificates.LoadPEM) {
				return fmt.Errorf("证书不存在")
			}
			tls.Certificates.LoadPEM = slices.Delete(tls.Certificates.LoadPEM, index, index+1)
		case CertSourceAutomate:
			if !removeAutomateSubject(tls, index) {
				return fmt.Errorf("证书不存在")
			}
		}
		return nil
	})
}

// ─── 辅助函数 ───

// scanCertCache 扫描全局文件存储；扫描不完整时仍返回已发现的条目。
func scanCertCache(ctx context.Context, storage map[string]any) ([]CertForm, bool) {
	storageRoot, _ := storage["root"].(string)
	if storage["module"] != "file_system" || !filepath.IsAbs(storageRoot) || ctx.Err() != nil {
		return nil, false
	}
	root, err := os.OpenRoot(storageRoot)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	const certsDir = "certificates"
	var result []CertForm
	complete := true
	err = fs.WalkDir(root.FS(), certsDir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path != certsDir || d != nil || !errors.Is(err, fs.ErrNotExist) {
				complete = false
			}
			return nil
		}
		if (path == certsDir && !d.IsDir()) || d.Type()&fs.ModeSymlink != 0 {
			complete = false
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".crt") {
			return nil
		}
		key := "cached-" + path
		form := CertForm{Key: key, AlertKey: key, Source: CertSourceCached}
		if data, err := root.ReadFile(path); err == nil {
			fillCertInfo(&form, certify.PEMParse(data))
		}
		complete = complete && form.NotAfter != nil
		result = append(result, form)
		return nil
	})
	return result, complete && err == nil
}

// pemIdentity 由证书主体名称生成稳定标识，续期后保持不变。
func pemIdentity(parsed *x509.Certificate) string {
	names := make([]string, 0, len(parsed.DNSNames))
	for _, name := range parsed.DNSNames {
		names = append(names, "dns:"+name)
	}
	for _, ip := range parsed.IPAddresses {
		names = append(names, "ip:"+ip.String())
	}
	for _, email := range parsed.EmailAddresses {
		names = append(names, "email:"+email)
	}
	for _, uri := range parsed.URIs {
		names = append(names, "uri:"+uri.String())
	}
	slices.Sort(names)
	identity := parsed.Subject.String() + "\x00" + parsed.PublicKeyAlgorithm.String() + "\x00" + strings.Join(names, "\x00")
	return fmt.Sprintf("pem:%x", sha256.Sum256([]byte(identity)))
}

// buildCertKey 由来源与下标构造证书 key。
func buildCertKey(source string, index int) string {
	return fmt.Sprintf("%s-%d", source, index)
}

// parseCertKey 解析并校验 buildCertKey 生成的 key。
func parseCertKey(key string) (string, int, error) {
	source, indexText, ok := strings.Cut(key, "-")
	if !ok {
		return "", 0, fmt.Errorf("无效的证书 key: %s", key)
	}
	if source != CertSourceFile && source != CertSourcePEM && source != CertSourceAutomate {
		return "", 0, fmt.Errorf("不支持的证书来源: %s", source)
	}
	idx, err := strconv.Atoi(indexText)
	if err != nil || idx < 0 {
		return "", 0, fmt.Errorf("无效的证书下标: %s", indexText)
	}
	return source, idx, nil
}

// validateCertForm 校验证书表单
//
// create=true 时强制要求私钥非空；
// create=false（更新）时私钥留空表示保留原值，允许通过。
func validateCertForm(req CertForm, create bool) error {
	switch req.Source {
	case CertSourceFile:
		if strings.TrimSpace(req.Certificate) == "" {
			return fmt.Errorf("证书路径不能为空")
		}
		if create && strings.TrimSpace(req.KeyContent) == "" {
			return fmt.Errorf("私钥路径不能为空")
		}
	case CertSourcePEM:
		if strings.TrimSpace(req.Certificate) == "" {
			return fmt.Errorf("证书 PEM 内容不能为空")
		}
		if create && strings.TrimSpace(req.KeyContent) == "" {
			return fmt.Errorf("私钥 PEM 内容不能为空")
		}
	case CertSourceAutomate:
		if strings.TrimSpace(req.Subject) == "" {
			return fmt.Errorf("自动签发主机名不能为空")
		}
	default:
		return fmt.Errorf("不支持的证书来源: %s", req.Source)
	}
	return nil
}

// ensureCerts 返回证书配置，缺失时创建。
func ensureCerts(tls *caddy.TLSApp) *caddy.TLSCerts {
	if tls.Certificates == nil {
		tls.Certificates = &caddy.TLSCerts{}
	}
	return tls.Certificates
}

// appendAutomateSubject 把 subject 追加到自动签发列表
//
// 如果 automation.policies 为空，创建一个新策略；否则追加到第一个策略
func appendAutomateSubject(tls *caddy.TLSApp, subject string) {
	if tls.Automation == nil {
		tls.Automation = &caddy.TLSAutomation{}
	}
	if len(tls.Automation.Policies) == 0 {
		tls.Automation.Policies = []caddy.TLSPolicy{{Subjects: []string{subject}}}
		return
	}
	tls.Automation.Policies[0].Subjects = append(tls.Automation.Policies[0].Subjects, subject)
}

// replaceAutomateSubject 按全局 index 替换 subject，返回是否成功
func replaceAutomateSubject(tls *caddy.TLSApp, index int, subject string) bool {
	if tls.Automation == nil {
		return false
	}
	cur := 0
	for pi := range tls.Automation.Policies {
		policy := &tls.Automation.Policies[pi]
		for si := range policy.Subjects {
			if cur == index {
				policy.Subjects[si] = subject
				return true
			}
			cur++
		}
	}
	return false
}

// removeAutomateSubject 按全局 index 删除 subject，返回是否成功
func removeAutomateSubject(tls *caddy.TLSApp, index int) bool {
	if tls.Automation == nil {
		return false
	}
	cur := 0
	for pi := range tls.Automation.Policies {
		policy := &tls.Automation.Policies[pi]
		for si := range policy.Subjects {
			if cur == index {
				policy.Subjects = slices.Delete(policy.Subjects, si, si+1)
				return true
			}
			cur++
		}
	}
	return false
}

// parseCertFile 从 PEM 文件中提取第一个 CERTIFICATE block 并解析。
// Caddy 缓存文件包含私钥 + 证书链多个 block，需逐块扫描。
func parseCertFile(path string) *x509.Certificate {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return certify.PEMParse(data)
}

// fillCertInfo 将 x509.Certificate 中的证书信息填充到 CertForm
func fillCertInfo(form *CertForm, cert *x509.Certificate) {
	if cert == nil {
		return
	}
	if form.Subject == "" {
		form.Subject = cert.Subject.CommonName
		if form.Subject == "" && len(cert.DNSNames) > 0 {
			form.Subject = cert.DNSNames[0]
		}
	}
	form.Issuer = cert.Issuer.CommonName
	form.NotBefore = &cert.NotBefore
	form.NotAfter = &cert.NotAfter
	form.SANs = cert.DNSNames
}
