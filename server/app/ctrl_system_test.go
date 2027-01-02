package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
)

func publishSavedConfig(t *testing.T) {
	t.Helper()
	_, prepared, err := config.ReservePrepared(false, func(*config.Snapshot) bool { return true })
	if err != nil || prepared == nil {
		t.Fatalf("failed to reserve saved config: %v", err)
	}
	defer prepared.Release()
	if _, matches, err := prepared.Recheck(false); err != nil || !matches {
		t.Fatalf("saved config changed before publication: %v", err)
	}
	prepared.Publish()
}

func TestSystemRootDirectoryRequiresRestart(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	dir := t.TempDir()
	filename := filepath.Join(dir, "config.yml")
	t.Setenv("ISRVD_CONFIG", filename)
	t.Setenv("ISRVD_MODE", config.ModeServer)
	oldRoot, nextRoot := t.TempDir(), t.TempDir()
	writeConfig := func(root, title string) {
		t.Helper()
		data := fmt.Sprintf("schema:\n  version: %d\nserver:\n  rootDirectory: %q\n  title: %q\n  jwtSecret: config-test-jwt-key-32-characters\n  dataSecret: config-test-data-key-32-characters\ndocker:\n  host: unix://%s\nmonitor:\n  interval: 0\n", config.SchemaVersion, root, title, filepath.Join(dir, "docker.sock"))
		if err := os.WriteFile(filename, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig(oldRoot, "before restart")
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = config.Close()
		select {
		case <-config.ReloadCh:
		default:
		}
	})

	running := config.Current()
	app := &App{}
	router := gin.New()
	router.PUT("/api/system/config", app.systemConfigUpdate)
	save := func(server string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"baseRevision":%q,"server":%s}`, config.Current().Revision(), server)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodPut, "/api/system/config", strings.NewReader(body)))
		if res.Code != want {
			t.Fatalf("save returned %d, want %d: %s", res.Code, want, res.Body.String())
		}
	}
	save(fmt.Sprintf(`{"rootDirectory":%q}`, nextRoot), http.StatusBadRequest)
	if saved, _, err := config.StoredAndRunning(t.Context()); err != nil || saved == nil || saved.Revision() != running.Revision() {
		t.Fatalf("rejected save changed the persisted revision: %v", err)
	}
	for _, server := range []string{
		fmt.Sprintf(`{"rootDirectory":%q,"title":"unchanged root"}`, oldRoot),
		`{"title":"omitted root"}`,
		`{"rootDirectory":"","title":"empty root"}`,
	} {
		save(server, http.StatusOK)
		publishSavedConfig(t)
		if config.Current().Server.RootDirectory != oldRoot {
			t.Fatal("API changed the deployment directory")
		}
	}

	running = config.Current()
	writeConfig(oldRoot, "reload candidate")
	_, prepared, err := config.ReservePrepared(false, func(*config.Snapshot) bool { return true })
	if err != nil || prepared == nil {
		t.Fatalf("failed to reserve a reload with the existing directory: %v", err)
	}
	writeConfig(nextRoot, "after restart")
	_, matches, err := prepared.Recheck(false)
	prepared.Release()
	if err == nil || matches {
		t.Fatal("reload recheck accepted a changed deployment directory")
	}
	app.reload(t.Context(), true)
	if config.Current() != running {
		t.Fatal("reload partially applied a configuration with a changed deployment directory")
	}
	if saved, _, err := config.StoredAndRunning(t.Context()); err != nil || saved == nil || saved.Server.RootDirectory != nextRoot {
		t.Fatalf("reload did not preserve the saved deployment directory: %v", err)
	}

	if err := config.Close(); err != nil {
		t.Fatal(err)
	}
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	if server := config.Current().Server; server.RootDirectory != nextRoot || server.Title != "after restart" {
		t.Fatal("restart did not activate the saved configuration")
	}
}

func TestSystemConfigInvalidNotifyTranslation(t *testing.T) {
	router := gin.New()
	router.Use(languageMiddleware)
	app := &App{}
	router.PUT("/api/system/config", app.systemConfigUpdate)
	for lang, want := range map[string]string{
		"zh-Hans": "故障告警配置无效：重启次数为 1–10000，窗口为 30–86400 秒，证书提前天数为 1–3650；0 使用默认值",
		"en":      "fault alert config is invalid: restart count must be 1-10000, window 30-86400 seconds, certificate reminder days 1-3650; 0 means default",
		"ja":      "無効な故障アラーム設定：再起動回数は 1–10000、期間は 30–86400 秒、証明書の通知日数は 1–3650 の範囲です。0 はデフォルト値を使用します",
	} {
		t.Run(lang, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/system/config", strings.NewReader(`{"notify":{"events":{"restartWindow":29}}}`))
			req.Header.Set("Accept-Language", lang)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			var envelope APIResponse
			if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if res.Code != http.StatusBadRequest || envelope.Message != want {
				t.Fatalf("response was %d %q; want 400 %q", res.Code, envelope.Message, want)
			}
		})
	}
}

func TestSystemConfigRequestCancelEtcd(t *testing.T) {
	var blockedPath atomic.Value
	started, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	etcd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == blockedPath.Load() {
			started <- struct{}{}
			<-r.Context().Done()
			canceled <- struct{}{}
			return
		}
		switch r.URL.Path {
		case "/v3/kv/range":
			_, _ = io.WriteString(w, `{}`)
		case "/v3/watch":
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer etcd.Close()

	previous := config.Current()
	defer config.Publish(previous)
	t.Setenv("ISRVD_CONFIG", "etcd://"+etcd.Listener.Addr().String()+"/config?timeout=10s")
	t.Setenv("ISRVD_MODE", config.ModeServer)
	t.Setenv("ETCD_USERNAME", "")
	t.Setenv("ETCD_PASSWORD", "")
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	defer config.Close()

	router := gin.New()
	for _, route := range (&App{}).defineSystemRoutes() {
		if route.Path == "/system/config" {
			router.Handle(route.Method, "/api"+route.Path, route.Handler)
		}
	}
	for _, tc := range []struct{ method, query, body, rpc string }{
		{http.MethodGet, "?stored=true", "", "/v3/kv/range"},
		{http.MethodPut, "", `{"baseRevision":"","server":{"title":"draft"}}`, "/v3/kv/txn"},
	} {
		t.Run(tc.method, func(t *testing.T) {
			blockedPath.Store(tc.rpc)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			req := httptest.NewRequestWithContext(ctx, tc.method, "/api/system/config"+tc.query, strings.NewReader(tc.body))
			done := make(chan struct{})
			go func() {
				defer close(done)
				router.ServeHTTP(httptest.NewRecorder(), req)
			}()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatalf("etcd did not receive %s", tc.rpc)
			}
			cancel()
			select {
			case <-canceled:
			case <-time.After(2 * time.Second):
				t.Fatalf("etcd request %s did not inherit client cancellation", tc.rpc)
			}
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("HTTP handler did not stop after cancellation")
			}
		})
	}
}

func TestSystemConfigReadAndWriteContract(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	filename := filepath.Join(t.TempDir(), "config.yml")
	t.Setenv("ISRVD_CONFIG", filename)
	t.Setenv("ISRVD_MODE", config.ModeServer)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := config.Close(); err != nil {
			t.Error(err)
		}
		select {
		case <-config.ReloadCh:
		default:
		}
	})

	router := gin.New()
	app := &App{}
	for _, route := range app.defineSystemRoutes() {
		if route.Path == "/system/config" {
			router.Handle(route.Method, "/api"+route.Path, route.Handler)
		}
	}
	request := func(method, query, body string, wantStatus int) map[string]json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "/api/system/config"+query, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != wantStatus {
			t.Fatalf("%s status %d, expected %d: %s", method, res.Code, wantStatus, res.Body.String())
		}
		var envelope struct {
			Payload map[string]json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Payload
	}

	fallback := request(http.MethodGet, "?stored=true", "", http.StatusOK)
	if fallback["server"] == nil || fallback["config"] != nil {
		t.Fatal("without a stored snapshot the response must be the unwrapped runtime config")
	}
	initial := request(http.MethodPut, "", `{"baseRevision":"","server":{"title":"first saved draft"}}`, http.StatusOK)
	if len(initial["revision"]) == 0 {
		t.Fatal("first PUT did not establish a saved revision")
	}
	if conflict := request(http.MethodPut, "", `{"baseRevision":"","server":{"title":"stale first draft"}}`, http.StatusConflict); string(conflict["code"]) != `"revision_conflict"` {
		t.Fatalf("expected a revision conflict for a second first save, got %s", conflict["code"])
	}

	const jwt = "testing-jwt-fixture-longer-than-32"
	const dataKey = "testing-data-fixture-longer-than-32"
	fixture := []byte(fmt.Sprintf("schema:\n  version: %d\n", config.SchemaVersion) + `server:
  rootDirectory: ` + fmt.Sprintf("%q", config.Current().Server.RootDirectory) + `
  title: original
  jwtSecret: ` + jwt + `
  dataSecret: ` + dataKey + `
oidc:
  clientSecret: oidc-fixture
copilot:
  apiKey: copilot-fixture
apisix:
  adminKey: apisix-fixture
  metricsUrl: https://example.test/metrics?token=metrics-fixture
docker:
  host: tcp://docker.test:2376
  tls:
    cert: test-certificate
    key: tls-fixture
  registries:
  - url: example.test
    username: alice
    password: registry-fixture
  - url: example.test
    username: bob
    password: old-account-fixture
notify:
  events:
    containerEnabled: true
    restartWindow: 300
links:
- label: old link
  url: https://example.test
`)
	if err := os.WriteFile(filename, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	publishSavedConfig(t)

	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "", `{"server":{"title":"rejected"},"notify":{"events":{"restartWindow":29}}}`, http.StatusBadRequest)
	if after, err := os.ReadFile(filename); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("invalid PUT modified persisted configuration: %v", err)
	}

	read := request(http.MethodGet, "?stored=true", "", http.StatusOK)
	if read["config"] == nil || read["server"] != nil {
		t.Fatal("stored response must have a payload.config wrapper")
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(read["config"], &sections); err != nil {
		t.Fatal(err)
	}
	for section, fields := range map[string][]string{
		"server": {"jwtSecret", "dataSecret"}, "oidc": {"clientSecret"}, "copilot": {"apiKey"}, "apisix": {"adminKey"},
		"docker": {"password", "key"},
	} {
		for _, field := range fields {
			if bytes.Contains(sections[section], []byte(`"`+field+`"`)) {
				t.Fatalf("stored response exposes %s.%s", section, field)
			}
		}
	}
	if !bytes.Contains(sections["apisix"], []byte(`"metricsUrl":"******"`)) {
		t.Fatal("stored response does not mask APISIX metrics credentials")
	}
	if !bytes.Contains(sections["notify"], []byte(`"restartWindow":300`)) {
		t.Fatal("old out-of-range thresholds must be readable as defaults")
	}

	patch := `{"baseRevision":` + string(read["savedRevision"]) + `,
		"server":{"title":"saved","jwtSecret":"  ","dataSecret":"should-not-replace"},
		"oidc":{"clientSecret":""},
		"copilot":{"model":"new-model"},
		"apisix":{"metricsUrl":" ****** "},
		"docker":{"host":"tcp://docker.test:2376","tls":{"cert":"test-certificate","key":""},"registries":[
			{"url":"example.test","username":"alice","password":" "},
			{"url":"example.test","username":"charlie","password":""},
			{"url":"other.test","username":"bob","password":" new-password-fixture "}
		]},
		"notify":{"events":{"containerEnabled":true,"restartThreshold":0,"restartWindow":0,"certificateDays":3650}},
		"links":[]
	}`
	save := request(http.MethodPut, "", patch, http.StatusOK)
	var revision string
	if err := json.Unmarshal(save["revision"], &revision); err != nil || revision == "" {
		t.Fatalf("PUT did not return a saved revision: %v", err)
	}
	pending := request(http.MethodGet, "?stored=true", "", http.StatusOK)
	if !bytes.Equal(pending["savedRevision"], save["revision"]) || !bytes.Equal(pending["runningRevision"], read["runningRevision"]) ||
		bytes.Equal(pending["savedRevision"], pending["runningRevision"]) {
		t.Fatal("stored-only save should not be reported as active")
	}
	if conflict := request(http.MethodPut, "", `{"server":{"title":"pending"}}`, http.StatusConflict); conflict["code"] != nil {
		t.Fatalf("reload pending must be distinguishable from a revision conflict: %s", conflict["code"])
	}
	if got := config.Current().Server.Title; got != "original" {
		t.Errorf("PUT changed the running snapshot before reload: %q", got)
	}
	stored, _, err := config.StoredAndRunning(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stored.Server.Title != "saved" || stored.Server.JWTSecret != jwt || stored.Server.DataSecret != dataKey ||
		stored.OIDC.ClientSecret != "oidc-fixture" || stored.Copilot.APIKey != "copilot-fixture" || stored.Copilot.Model != "new-model" ||
		stored.Apisix.AdminKey != "apisix-fixture" || stored.Apisix.MetricsURL != "https://example.test/metrics?token=metrics-fixture" {
		t.Fatal("PUT did not preserve secrets or apply updates")
	}
	if stored.Docker.TLS.Key != "tls-fixture" || len(stored.Docker.Registries) != 3 || stored.Docker.Registries[0].Password != "registry-fixture" ||
		stored.Docker.Registries[1].Password != "" || stored.Docker.Registries[2].Password != "new-password-fixture" {
		t.Fatal("PUT did not preserve TLS or match and update registry secrets correctly")
	}
	if want := (config.FaultAlertConfig{ContainerEnabled: true, RestartThreshold: 3, RestartWindow: 300, CertificateDays: 3650}); *stored.Notify.Events != want {
		t.Errorf("stored fault alert thresholds: got %+v, want %+v", *stored.Notify.Events, want)
	}
	if len(stored.Links) != 0 || stored.Password.MinLength != previous.Password.MinLength {
		t.Fatal("PUT did not distinguish an explicit empty list from omitted sections")
	}
	publishSavedConfig(t)
	active := request(http.MethodGet, "?stored=true", "", http.StatusOK)
	if !bytes.Equal(active["savedRevision"], save["revision"]) || !bytes.Equal(active["runningRevision"], save["revision"]) {
		t.Fatal("reload did not make the saved revision active")
	}
	beforeConflict, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if conflict := request(http.MethodPut, "", `{"baseRevision":`+string(read["savedRevision"])+`,"server":{"title":"stale"}}`, http.StatusConflict); string(conflict["code"]) != `"revision_conflict"` {
		t.Fatalf("expected a revision conflict for an outdated draft, got %s", conflict["code"])
	}
	if afterConflict, err := os.ReadFile(filename); err != nil || !bytes.Equal(afterConflict, beforeConflict) {
		t.Fatalf("revision conflict modified persisted configuration: %v", err)
	}
	external := bytes.Clone(beforeConflict)
	external = append(external, '\n', '#', '\n')
	if _, err := config.UpdateStored(t.Context(), &revision, func(draft *config.Snapshot) error {
		draft.Server.Title = "must not overwrite external changes"
		return os.WriteFile(filename, external, 0600)
	}); !errors.Is(err, config.ErrRevisionConflict) {
		t.Fatalf("expected a revision conflict at commit, got %v", err)
	}
	if got, err := os.ReadFile(filename); err != nil || !bytes.Equal(got, external) {
		t.Fatalf("commit conflict overwrote the external save: %v", err)
	}
	if err := os.WriteFile(filename, beforeConflict, 0600); err != nil {
		t.Fatal(err)
	}
	later := request(http.MethodPut, "", `{"baseRevision":`+string(active["savedRevision"])+`,"server":{"title":"next"}}`, http.StatusOK)
	if len(later["revision"]) == 0 || bytes.Equal(later["revision"], save["revision"]) {
		t.Fatal("subsequent changed save did not have its own revision")
	}
}
