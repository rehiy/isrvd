package caddy

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/caddy"
	"isrvd/server/config"
)

func testCertificate(t *testing.T) ([]byte, *x509.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uri, _ := url.Parse("https://app.example.invalid/")
	template := &x509.Certificate{
		SerialNumber:   big.NewInt(7),
		Subject:        pkix.Name{CommonName: "app.example.invalid", Organization: []string{"iSrvd"}},
		Issuer:         pkix.Name{CommonName: "Test CA"},
		DNSNames:       []string{"app.example.invalid", "www.example.invalid"},
		IPAddresses:    []net.IP{net.ParseIP("127.0.0.1")},
		EmailAddresses: []string{"ops@example.invalid"},
		URIs:           []*url.URL{uri},
		NotBefore:      time.Now().Add(-time.Hour),
		NotAfter:       time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), parsed, filepath.Join(t.TempDir(), "cert.crt")
}

func TestCertFileParsingAndIdentity(t *testing.T) {
	pemBytes, parsed, path := testCertificate(t)
	if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if cert := parseCertFile(path); cert == nil || cert.Subject.CommonName != "app.example.invalid" {
		t.Fatalf("parseCertFile = %+v", cert)
	}
	if cert := parseCertFile(path + ".missing"); cert != nil {
		t.Fatalf("missing file = %+v", cert)
	}
	identity := pemIdentity(parsed)
	if !strings.HasPrefix(identity, "pem:") || len(identity) != 68 || identity != pemIdentity(parsed) {
		t.Fatalf("pemIdentity = %q", identity)
	}
	other := *parsed
	other.DNSNames = []string{"other.example.invalid"}
	if pemIdentity(&other) == identity {
		t.Fatal("identity does not depend on SANs")
	}

	form := &CertForm{}
	fillCertInfo(form, parsed)
	if form.Subject != "app.example.invalid" || form.Issuer != "app.example.invalid" || form.NotBefore == nil || form.NotAfter == nil || len(form.SANs) != 2 {
		t.Fatalf("filled form = %+v", form)
	}
	preset := &CertForm{Subject: "preset"}
	fillCertInfo(preset, parsed)
	if preset.Subject != "preset" || preset.Issuer != "app.example.invalid" {
		t.Fatalf("preset form = %+v", preset)
	}
	fillCertInfo(form, nil)
	noCN := *parsed
	noCN.Subject.CommonName = ""
	fillCertInfo(form, &noCN)
	_ = form

	if key := buildCertKey(CertSourcePEM, 3); key != "pem-3" {
		t.Fatalf("buildCertKey = %q", key)
	}
	for _, tt := range []struct {
		key, source string
		index       int
		wantErr     string
	}{
		{"file-2", CertSourceFile, 2, ""},
		{"pem-0", CertSourcePEM, 0, ""},
		{"automate-9", CertSourceAutomate, 9, ""},
		{"no-dash", "", 0, "不支持的证书来源"},
		{"cached-1", "", 0, "不支持的证书来源"},
		{"file-x", "", 0, "无效的证书下标"},
		{"file--1", "", 0, "无效的证书下标"},
	} {
		source, index, err := parseCertKey(tt.key)
		if tt.wantErr == "" {
			if err != nil || source != tt.source || index != tt.index {
				t.Fatalf("parseCertKey(%q) = %q / %d (%v)", tt.key, source, index, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("parseCertKey(%q) = %v, want %q", tt.key, err, tt.wantErr)
		}
	}
}

func TestValidateCertFormAndAutomationHelpers(t *testing.T) {
	for _, tt := range []struct {
		form   CertForm
		create bool
		want   string
	}{
		{CertForm{Source: CertSourceFile}, true, "证书路径不能为空"},
		{CertForm{Source: CertSourceFile, Certificate: "/tmp/a.crt"}, true, "私钥路径不能为空"},
		{CertForm{Source: CertSourceFile, Certificate: "/tmp/a.crt"}, false, ""},
		{CertForm{Source: CertSourcePEM}, true, "证书 PEM 内容不能为空"},
		{CertForm{Source: CertSourcePEM, Certificate: "pem"}, true, "私钥 PEM 内容不能为空"},
		{CertForm{Source: CertSourcePEM, Certificate: "pem"}, false, ""},
		{CertForm{Source: CertSourceAutomate}, true, "自动签发主机名不能为空"},
		{CertForm{Source: CertSourceAutomate, Subject: "app.example"}, true, ""},
		{CertForm{Source: "unknown"}, true, "不支持的证书来源"},
	} {
		err := validateCertForm(tt.form, tt.create)
		if tt.want == "" {
			if err != nil {
				t.Fatalf("validateCertForm(%+v, %v) = %v", tt.form, tt.create, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("validateCertForm(%+v, %v) = %v, want %q", tt.form, tt.create, err, tt.want)
		}
	}

	tlsApp := &caddy.TLSApp{}
	certs := ensureCerts(tlsApp)
	if certs == nil || tlsApp.Certificates != certs {
		t.Fatal("ensureCerts did not attach the certificates container")
	}
	if ensureCerts(tlsApp) != certs {
		t.Fatal("ensureCerts replaced an existing container")
	}
	appendAutomateSubject(tlsApp, "a.example")
	appendAutomateSubject(tlsApp, "b.example")
	if len(tlsApp.Automation.Policies) != 1 || len(tlsApp.Automation.Policies[0].Subjects) != 2 {
		t.Fatalf("policies = %+v", tlsApp.Automation.Policies)
	}
	if !replaceAutomateSubject(tlsApp, 1, "c.example") || tlsApp.Automation.Policies[0].Subjects[1] != "c.example" {
		t.Fatal("replaceAutomateSubject failed")
	}
	if replaceAutomateSubject(tlsApp, 99, "x") || !removeAutomateSubject(tlsApp, 0) || len(tlsApp.Automation.Policies[0].Subjects) != 1 {
		t.Fatal("replace/remove index handling failed")
	}
	if removeAutomateSubject(tlsApp, 99) {
		t.Fatal("out-of-range remove succeeded")
	}
	empty := &caddy.TLSApp{}
	if replaceAutomateSubject(empty, 0, "x") || removeAutomateSubject(empty, 0) {
		t.Fatal("nil automation should be rejected")
	}
}

func TestCollectCertsAllSources(t *testing.T) {
	pemBytes, _, certFile := testCertificate(t)
	if err := os.WriteFile(certFile, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cachedDir := filepath.Join(root, "certificates", "acme", "app.example.invalid")
	if err := os.MkdirAll(cachedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cached := filepath.Join(cachedDir, "app.example.invalid.crt")
	if err := os.WriteFile(cached, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cachedDir, "ignored.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &caddy.Config{
		Storage: map[string]any{"module": "file_system", "root": root},
		Apps: &caddy.AppsConfig{TLS: &caddy.TLSApp{
			Certificates: &caddy.TLSCerts{
				LoadFiles: []caddy.TLSLoadFile{{Certificate: certFile, Tags: []string{"tag"}}},
				LoadPEM:   []caddy.TLSLoadPEM{{Certificate: string(pemBytes)}},
			},
			Automation: &caddy.TLSAutomation{Policies: []caddy.TLSPolicy{{Subjects: []string{"auto.example.invalid"}}}},
		}},
	}
	s := &Service{}
	all, complete := s.certListFromConfig(t.Context(), cfg)
	if !complete || len(all) != 4 {
		t.Fatalf("certListFromConfig = %+v, complete = %v", all, complete)
	}
	byKey := map[string]CertForm{}
	for _, form := range all {
		byKey[form.Key] = form
	}
	if byKey["file-0"].Subject != "app.example.invalid" || byKey["file-0"].Issuer != "app.example.invalid" || byKey["file-0"].AlertKey != "file:"+certFile {
		t.Fatalf("file form = %+v", byKey["file-0"])
	}
	if !strings.HasPrefix(byKey["pem-0"].AlertKey, "pem:") || byKey["pem-0"].NotAfter == nil {
		t.Fatalf("pem form = %+v", byKey["pem-0"])
	}
	if byKey["automate-0"].Subject != "auto.example.invalid" {
		t.Fatalf("automate form = %+v", byKey["automate-0"])
	}
	cachedForm := byKey["cached-certificates/acme/app.example.invalid/app.example.invalid.crt"]
	if cachedForm.Source != CertSourceCached || cachedForm.Subject != "app.example.invalid" || cachedForm.NotAfter == nil {
		t.Fatalf("cached form = %+v", cachedForm)
	}
	for _, storage := range []map[string]any{
		nil,
		{"module": "file_system", "root": filepath.Join(root, "missing")},
		{"module": "redis", "root": root},
	} {
		if certs, complete := scanCertCache(t.Context(), storage); len(certs) != 0 || complete {
			t.Fatalf("scanCertCache for %v = %+v / %v", storage, certs, complete)
		}
	}
	emptyStorage := map[string]any{"module": "file_system", "root": t.TempDir()}
	if certs, complete := scanCertCache(t.Context(), emptyStorage); len(certs) != 0 || !complete {
		t.Fatalf("existing empty storage = %+v / %v", certs, complete)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, complete := scanCertCache(canceled, cfg.Storage); complete {
		t.Fatal("canceled scan reported as complete")
	}
	if err := os.WriteFile(filepath.Join(cachedDir, "invalid.crt"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if certs, complete := s.certListFromConfig(t.Context(), cfg); complete || len(certs) != 4 {
		t.Fatalf("partially readable storage = %+v / %v", certs, complete)
	}
}

func TestCertCreateUpdateAndDeleteAllSources(t *testing.T) {
	pemBytes, _, certFile := testCertificate(t)
	if err := os.WriteFile(certFile, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := newCaddyAdminFake(t)
	if err := s.CertCreate(t.Context(), CertForm{
		Source: CertSourceFile, Certificate: certFile, KeyContent: "/tmp/key.pem", Tags: []string{"tag"}, Format: "pem",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CertCreate(t.Context(), CertForm{
		Source: CertSourcePEM, Certificate: string(pemBytes), KeyContent: "private-pem",
	}); err != nil {
		t.Fatal(err)
	}
	certs, _, err := s.CertList(t.Context())
	if err != nil || len(certs) != 2 || certs[0].Key != "file-0" || certs[1].Key != "pem-0" {
		t.Fatalf("certs after create = %+v (%v)", certs, err)
	}
	if err := s.CertUpdate(t.Context(), "file-0", CertForm{Source: CertSourceFile, Certificate: certFile, Format: "der"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CertUpdate(t.Context(), "pem-0", CertForm{Source: CertSourcePEM, Certificate: string(pemBytes)}); err != nil {
		t.Fatal(err)
	}
	if err := s.CertUpdate(t.Context(), "file-0", CertForm{Source: CertSourcePEM, Certificate: string(pemBytes)}); err == nil || !strings.Contains(err.Error(), "不支持跨来源更新") {
		t.Fatalf("cross-source update = %v", err)
	}
	if err := s.CertUpdate(t.Context(), "bad", CertForm{}); err == nil {
		t.Fatal("invalid key accepted")
	}
	if err := s.CertUpdate(t.Context(), "file-99", CertForm{Certificate: certFile}); err == nil || !strings.Contains(err.Error(), "证书不存在") {
		t.Fatalf("missing file update = %v", err)
	}
	if err := s.CertDelete(t.Context(), "file-0"); err != nil {
		t.Fatal(err)
	}
	if err := s.CertDelete(t.Context(), "pem-0"); err != nil {
		t.Fatal(err)
	}
	if err := s.CertDelete(t.Context(), "pem-0"); err == nil || !strings.Contains(err.Error(), "证书不存在") {
		t.Fatalf("missing pem delete = %v", err)
	}
	if certs, _, err := s.CertList(t.Context()); err != nil || len(certs) != 0 {
		t.Fatalf("certs after delete = %+v (%v)", certs, err)
	}
}

func TestCaddyMiscHelpers(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/config/" {
			_, _ = w.Write([]byte("{}"))
			return
		}
		_, _ = w.Write([]byte("caddy_http_requests_total 5\n"))
	}))
	defer upstream.Close()
	text, err := ScrapeMetrics(t.Context(), upstream.URL+"/metrics")
	if err != nil || string(text) != "caddy_http_requests_total 5\n" {
		t.Fatalf("ScrapeMetrics = %q (%v)", text, err)
	}

	converter := NewMonitorConverter(0)
	converter.Reset()
	record := MonitorRecord{Ts: 7, Epoch: "epoch"}
	ts, epoch := record.SampleIdentity()
	if ts != 7 || epoch != "epoch" {
		t.Fatalf("identity = %d / %q", ts, epoch)
	}
	view := RouteView{Index: 3, Route: caddy.Route{Group: "g"}}
	out, err := json.Marshal(view)
	if err != nil || !strings.Contains(string(out), `"index":3`) || !strings.Contains(string(out), `"group":"g"`) {
		t.Fatalf("RouteView = %s (%v)", out, err)
	}
	if hasUnmanagedAutoHTTPS(&caddy.AutomaticHTTPS{Disable: true}) {
		t.Fatal("managed fields only should not be reported as unmanaged")
	}
	if !hasUnmanagedAutoHTTPS(&caddy.AutomaticHTTPS{Skip: []string{"localhost"}}) {
		t.Fatal("extra fields should be reported as unmanaged")
	}

	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	snapshot := *original
	cfg := config.CaddyConfig{}
	if original.Caddy != nil {
		cfg = *original.Caddy
	}
	cfg.AdminURL = upstream.URL
	snapshot.Caddy = &cfg
	config.Publish(&snapshot)
	if _, err := NewService(t.Context(), config.Current().Caddy); err != nil {
		t.Fatalf("NewService = %v", err)
	}
}
