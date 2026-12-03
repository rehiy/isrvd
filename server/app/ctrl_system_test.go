package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/websocket"

	"isrvd/server/config"
	"isrvd/server/service/cron"
	"isrvd/server/service/node"
)

func TestCenterNodeStoreRejectsBadRootAndAllowsCorrection(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	dir := t.TempDir()
	filename := filepath.Join(dir, "config.yml")
	t.Setenv("ISRVD_CONFIG", filename)
	t.Setenv("ISRVD_MODE", config.ModeCenter)
	oldRoot, badRoot, nextRoot := t.TempDir(), t.TempDir(), t.TempDir()
	writeConfig := func(root string) {
		t.Helper()
		data := fmt.Sprintf("schema:\n  version: 2\nserver:\n  rootDirectory: %q\n  jwtSecret: config-test-jwt-key-32-characters\n  dataSecret: config-test-data-key-32-characters\ndocker:\n  host: unix://%s\nmonitor:\n  interval: 0\n", root, filepath.Join(dir, "docker.sock"))
		if err := os.WriteFile(filename, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig(oldRoot)
	if err := os.WriteFile(filepath.Join(badRoot, "node-list.yml"), []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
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
	nodes, err := node.NewService(running)
	if err != nil {
		t.Fatal(err)
	}
	defer nodes.Close()
	if _, err := nodes.NodeCreate(&node.NodeRequest{Name: "original"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	app := &App{
		nodes: nodes, lifecycleCtx: ctx, cronRuntime: cron.NewRuntime(), wsConfig: &websocket.ServerConfig{},
		serviceGeneration: &serviceGeneration{cfg: running, cancel: func() {}},
	}
	app.resetRequestContext()
	defer func() {
		cancel()
		app.retireServices(app.serviceGeneration)
		app.cleanupWG.Wait()
	}()
	router := gin.New()
	router.PUT("/api/system/config", app.systemConfigUpdate)
	save := func(root, revision string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"baseRevision":%q,"server":{"rootDirectory":%q}}`, revision, root)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodPut, "/api/system/config", strings.NewReader(body)))
		if res.Code != want {
			t.Fatalf("save returned %d, want %d: %s", res.Code, want, res.Body.String())
		}
	}
	save(badRoot, running.Revision(), http.StatusBadRequest)
	if saved, err := config.Stored(); err != nil || saved.Revision() != running.Revision() {
		t.Fatalf("rejected save changed the persisted revision: %v", err)
	}

	writeConfig(badRoot)
	app.reload(ctx, true)
	if config.Current() != running || len(nodes.NodeList()) != 1 {
		t.Fatal("failed reload changed the running revision or node list")
	}
	save(nextRoot, running.Revision(), http.StatusConflict)
	saved, err := config.Stored()
	if err != nil {
		t.Fatal(err)
	}
	save(nextRoot, saved.Revision(), http.StatusOK)
	app.reload(ctx, false)
	if config.Current().Server.RootDirectory != nextRoot || len(nodes.NodeList()) != 0 {
		t.Fatal("corrected configuration and node storage were not installed")
	}
	if _, err := nodes.NodeCreate(&node.NodeRequest{Name: "after-correction"}); err != nil {
		t.Fatal(err)
	}
	restarted, err := node.NewService(config.Current())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if list := restarted.NodeList(); len(list) != 1 || list[0].Name != "after-correction" {
		t.Fatal("new node was not persisted under the installed root")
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
	fixture := []byte(`schema:
  version: 2
server:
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
    restartWindow: 29
links:
- label: old link
  url: https://example.test
`)
	if err := os.WriteFile(filename, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.PublishStored(true); err != nil {
		t.Fatal(err)
	}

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
	stored, err := config.Stored()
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
	if _, err := config.PublishStored(false); err != nil {
		t.Fatal(err)
	}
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
	if _, err := config.UpdateStored(&revision, func(draft *config.Snapshot) error {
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
