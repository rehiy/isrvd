package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/secure"

	"isrvd/pkgs/cstore"
)

const seedConfig = `schema:
  version: 2
server:
  listenAddr: ":8080"
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`

func initFileConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	if content == "" {
		content = seedConfig
	}
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	previous := Current()
	prevStore, prevKey, prevDoc, prevCancel := store, storeKey, document, watchCancel
	prevCluster, prevPrepared := clusterConfig, preparedReload
	t.Setenv("ISRVD_CONFIG", "file://"+file)
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() {
		_ = Close()
		store, storeKey, document, watchCancel = prevStore, prevKey, prevDoc, prevCancel
		clusterConfig = prevCluster
		updateMu.Lock()
		preparedReload = prevPrepared
		updateMu.Unlock()
		Publish(previous)
		select {
		case <-ReloadCh:
		default:
		}
	})
	return file
}

func TestConfigInitAndProviderHelpers(t *testing.T) {
	file := initFileConfig(t, "")
	if store == nil || document == nil || storeKey != "config.yml" || watchCancel == nil {
		t.Fatalf("provider state = %v, %v, %q, %v", store, document, storeKey, watchCancel != nil)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("Init did not persist migrated defaults: %v", err)
	}
	if Cluster().Mode != ModeServer || IsCenter() || IsAgent() {
		t.Fatalf("cluster = %+v", Cluster())
	}
	snapshot := Current()
	if snapshot.Server.ListenAddr != ":8080" || snapshot.Server.JWTExpiration != 86400 || snapshot.Server.MaxUploadSize != 100<<20 {
		t.Fatalf("defaults = %+v", snapshot.Server)
	}
	if len(snapshot.Server.JWTSecret) < 32 || len(snapshot.Server.DataSecret) < 32 {
		t.Fatal("generated secrets are too short")
	}
	if !filepath.IsAbs(snapshot.Server.RootDirectory) || snapshot.Password.MinLength != 6 || snapshot.Passkey.Timeout != 60000 || snapshot.OIDC.UsernameClaim != "sub" || snapshot.THA.HeaderName != "X-Username" {
		t.Fatalf("normalization = %+v", snapshot)
	}
	if snapshot.Revision() == "" {
		t.Fatal("published snapshot has no revision")
	}
	if got := configRevision([]byte("payload")); got == "" || got == configRevision([]byte("other")) {
		t.Fatal("configRevision is not content sensitive")
	}
	if typed, err := OpenData[[]string]("nodes.yml"); err != nil || typed == nil {
		t.Fatalf("OpenData: %v", err)
	}
	if typed, err := OpenDataAt[[]string]("nodes.yml", t.TempDir()); err != nil || typed == nil {
		t.Fatalf("OpenDataAt: %v", err)
	}
	if typed, identity, err := OpenDataWithIdentityAt[[]string]("nodes.yml", t.TempDir()); err != nil || typed == nil || !strings.HasPrefix(identity, "file:") {
		t.Fatalf("OpenDataWithIdentityAt = %v, %q, %v", typed, identity, err)
	}
	if _, _, err := OpenDataWithIdentityAt[[]string]("../escape.yml", t.TempDir()); err == nil {
		t.Fatal("invalid data key accepted")
	}
	stored, running, err := StoredAndRunning(t.Context())
	if err != nil || stored == nil || running != snapshot || stored.Revision() == "" {
		t.Fatalf("StoredAndRunning = %v, %v, %v", stored, running, err)
	}
	if _, err := readSnapshot(t.Context(), false, ""); err != nil {
		t.Fatalf("readSnapshot: %v", err)
	}
	if _, err := readSnapshot(t.Context(), false, filepath.Join(t.TempDir(), "other-root")); err == nil || !strings.Contains(err.Error(), "基础目录已变更") {
		t.Fatalf("changed root = %v", err)
	}
	if got := envOrDefault("ISRVD_CONFIG_MISSING", "fallback"); got != "fallback" {
		t.Fatalf("envOrDefault = %q", got)
	}
	t.Setenv("ISRVD_CONFIG_SPACES", "  value  ")
	if got := envOrDefault("ISRVD_CONFIG_SPACES", "fallback"); got != "value" {
		t.Fatalf("trimmed env = %q", got)
	}
	if err := Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := Close(); err != nil {
		t.Fatalf("Close is not idempotent: %v", err)
	}
}

func TestConfigRequestsStopWaitingForUpdateLock(t *testing.T) {
	initFileConfig(t, "")
	updateMu.Lock()
	defer updateMu.Unlock()
	for name, op := range map[string]func(context.Context) error{
		"read": func(ctx context.Context) error {
			_, _, err := StoredAndRunning(ctx)
			return err
		},
		"write": func(ctx context.Context) error {
			_, err := UpdateStored(ctx, nil, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				done <- op(ctx)
			}()
			select {
			case err := <-done:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected deadline while waiting on the lock, got %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("request was still waiting on the configuration lock")
			}
		})
	}
}

func TestConfigUpdateAndPreparedReload(t *testing.T) {
	initFileConfig(t, "")
	stored, _, err := StoredAndRunning(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	revision := stored.Revision()
	if revision == "" {
		t.Fatal("stored snapshot has no revision")
	}
	if err := Update(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("Update(nil) = %v", err)
	}
	if err := Update(context.Background(), func(*Snapshot) error { return errors.New("mutator failed") }); err == nil || err.Error() != "mutator failed" {
		t.Fatalf("mutator error = %v", err)
	}
	keepSnapshot := func(*Snapshot) error {
		return nil
	}
	if _, err := UpdateStored(t.Context(), nil, keepSnapshot); err != nil {
		t.Fatalf("UpdateStored(nil): %v", err)
	}
	stored, _, err = StoredAndRunning(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	revision = stored.Revision()
	stale := "stale-revision"
	if _, err := UpdateStored(t.Context(), &stale, keepSnapshot); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision = %v", err)
	}
	if err := Update(context.Background(), nil); !errors.Is(err, ErrReloadPending) {
		t.Fatalf("Update while stored config is pending = %v", err)
	}
	Publish(stored)
	newRevision, err := UpdateStored(t.Context(), &revision, func(s *Snapshot) error {
		s.Server.Title = "updated"
		return nil
	})
	if err != nil || newRevision == "" || newRevision == revision {
		t.Fatalf("UpdateStored = %q, %v", newRevision, err)
	}
	if _, err := UpdateStored(t.Context(), &revision, keepSnapshot); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stored revision reuse = %v", err)
	}
	if err := Update(context.Background(), keepSnapshot); !errors.Is(err, ErrReloadPending) {
		t.Fatalf("Update while an updated config is stored = %v", err)
	}
	candidate, err := PreviewStored(true)
	if err != nil || candidate == nil || candidate.Server.Title != "updated" {
		t.Fatalf("PreviewStored = %+v, %v", candidate, err)
	}
	if same, err := PreviewStored(false); err != nil || same == nil {
		t.Fatalf("changed stored config was not detected: %v, %v", same, err)
	}
	if _, p, err := ReservePrepared(true, func(*Snapshot) bool { return false }); err != nil || p != nil {
		t.Fatalf("not-ready reservation = %v, %v", p, err)
	}
	candidate, prepared, err := ReservePrepared(true, func(*Snapshot) bool { return true })
	if err != nil || prepared == nil || candidate == nil {
		t.Fatalf("ReservePrepared = %+v, %v, %v", candidate, prepared, err)
	}
	if _, _, err := ReservePrepared(true, func(*Snapshot) bool { return true }); !errors.Is(err, ErrReloadPending) {
		t.Fatalf("double reservation = %v", err)
	}
	if err := Update(context.Background(), keepSnapshot); !errors.Is(err, ErrReloadPending) {
		t.Fatalf("Update during reload = %v", err)
	}
	if _, err := UpdateStored(t.Context(), nil, keepSnapshot); !errors.Is(err, ErrReloadPending) {
		t.Fatalf("UpdateStored during reload = %v", err)
	}
	latest, matches, err := prepared.Recheck(true)
	if err != nil || !matches || latest != candidate {
		t.Fatalf("Recheck = %+v, %v, %v", latest, matches, err)
	}
	prepared.Publish()
	if Current().Server.Title != "updated" {
		t.Fatal("prepared snapshot was not published")
	}
	if _, err := PreviewStored(false); err != nil {
		t.Fatalf("preview after publish: %v", err)
	}
	prepared.Release()
	if _, matches, err := prepared.Recheck(true); !errors.Is(err, ErrReloadPending) || matches {
		t.Fatalf("Recheck after release = %v, %v", err, matches)
	}
	prepared.Release()
	var called bool
	if err := Update(context.Background(), func(s *Snapshot) error { s.Server.Title = "runtime"; return nil }, func(s *Snapshot) { called = s.Server.Title == "runtime" }); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !called || Current().Server.Title != "runtime" {
		t.Fatal("afterPublish callback or publish failed")
	}
}

func TestConfigMigrationFromLegacyDocument(t *testing.T) {
	legacy := `schema:
  version: 1
server:
  jwtSecret: "0123456789abcdef0123456789abcdef"
  proxyHeaderName: X-Forwarded-User
  proxyTrustedCIDRs:
    - 10.0.0.0/8
agent:
  model: demo-model
  baseUrl: https://llm.example.invalid
members:
  - username: alice
    password: plaintext
`
	initFileConfig(t, legacy)
	snapshot := Current()
	if snapshot.Server.JWTSecret != "0123456789abcdef0123456789abcdef" || snapshot.Server.DataSecret != snapshot.Server.JWTSecret {
		t.Fatal("legacy JWT secret was not reused as the data secret")
	}
	if snapshot.THA == nil || !snapshot.THA.Enabled || snapshot.THA.HeaderName != "X-Forwarded-User" {
		t.Fatalf("THA migration = %+v", snapshot.THA)
	}
	if snapshot.Copilot == nil || snapshot.Copilot.Model != "demo-model" {
		t.Fatalf("Copilot migration = %+v", snapshot.Copilot)
	}
	member := snapshot.Members["alice"]
	if member == nil || !secure.IsBcrypt(member.Password) {
		t.Fatalf("password migration = %+v", member)
	}
}

func TestMigrationsAndSnapshotValidation(t *testing.T) {
	if got := SecretKeep("  ", "old"); got != "old" {
		t.Fatalf("SecretKeep = %q", got)
	}
	if got := SecretKeep(" new ", "old"); got != "new" {
		t.Fatalf("SecretKeep trimmed = %q", got)
	}
	if _, err := buildSnapshot(nil); err == nil {
		t.Fatal("nil config accepted")
	}
	if _, err := buildSnapshot(&Config{Members: []*MemberConfig{{}}}); err == nil || !strings.Contains(err.Error(), "用户名不能为空") {
		t.Fatalf("empty member name = %v", err)
	}
	if _, err := buildSnapshot(&Config{Members: []*MemberConfig{{Username: "a"}, {Username: "a"}}}); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("duplicate member = %v", err)
	}
	if s, err := cloneSnapshot(nil); err != nil || s == nil || s.Server == nil {
		t.Fatalf("cloneSnapshot(nil) = %+v, %v", s, err)
	}
	if conf, err := migrateSchemaCheck(); err != nil || !conf {
		t.Fatalf("migrateSchema = %v, %v", conf, err)
	}
	for _, tt := range []struct {
		name, value string
		ok          bool
	}{
		{"https", "https://example.invalid/path", true},
		{"http", "http://127.0.0.1:8080", true},
		{"relative", "/path", false},
		{"ftp", "ftp://example.invalid", false},
		{"userinfo", "https://user@example.invalid", false},
		{"empty", "", false},
	} {
		if _, err := parseHTTPURL("field", tt.value); (err == nil) != tt.ok {
			t.Fatalf("parseHTTPURL(%q) = %v", tt.value, err)
		}
	}
	if got := PathToAbs("", "/root"); got != "/root" {
		t.Fatalf("PathToAbs = %q", got)
	}
	if got := PathToAbs("sub", "/root"); got != filepath.Join("/root", "sub") {
		t.Fatalf("PathToAbs relative = %q", got)
	}
	if got := PathToAbs("", ""); got != "." {
		t.Fatalf("PathToAbs empty = %q", got)
	}
	if got := PathToRel("/root/sub", "/root"); got != "./sub" {
		t.Fatalf("PathToRel = %q", got)
	}
	if got := PathToRel("/root", "/root"); got != "./" {
		t.Fatalf("PathToRel root = %q", got)
	}
	if got := PathToRel("/other", "/root"); got != "/other" {
		t.Fatalf("PathToRel outside = %q", got)
	}
	base, err := buildSnapshot(&Config{})
	if err != nil {
		t.Fatal(err)
	}
	invalid := []struct {
		name   string
		mutate func(*Snapshot)
	}{
		{"short data secret", func(s *Snapshot) { s.Server.DataSecret = "short" }},
		{"short jwt secret", func(s *Snapshot) { s.Server.JWTSecret = "short" }},
		{"passkey rpName", func(s *Snapshot) { s.Passkey.Enabled = true; s.Passkey.RPName = "" }},
		{"passkey rpID", func(s *Snapshot) { s.Passkey.Enabled = true; s.Passkey.RPName = "rp"; s.Passkey.RPID = "https://x" }},
		{"passkey origins", func(s *Snapshot) { s.Passkey.Enabled = true; s.Passkey.RPName = "rp"; s.Passkey.RPID = "x.invalid" }},
		{"passkey origin URL", func(s *Snapshot) {
			s.Passkey.Enabled = true
			s.Passkey.RPName, s.Passkey.RPID = "rp", "x.invalid"
			s.Passkey.RPOrigins = []string{"/relative"}
		}},
		{"oidc clientId", func(s *Snapshot) { s.OIDC.Enabled = true }},
		{"oidc issuer", func(s *Snapshot) { s.OIDC.Enabled = true; s.OIDC.ClientID = "id"; s.OIDC.IssuerURL = "bad" }},
		{"oidc redirect", func(s *Snapshot) {
			s.OIDC.Enabled = true
			s.OIDC.ClientID, s.OIDC.IssuerURL = "id", "https://issuer.invalid"
		}},
		{"no login method", func(s *Snapshot) { s.Password.Disabled = true }},
		{"invalid member", func(s *Snapshot) { s.Members["bad"] = &MemberConfig{Username: "other"} }},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			copy, err := cloneSnapshot(base)
			if err != nil {
				t.Fatal(err)
			}
			tt.mutate(copy)
			if err := validateSnapshot(copy); err == nil {
				t.Fatal("invalid snapshot accepted")
			}
		})
	}
	withNils, err := cloneSnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	withNils.Members["nil"] = nil
	withNils.Docker.Registries = []*DockerRegistry{nil, {Name: "hub"}}
	if err := validateSnapshot(withNils); err != nil || len(withNils.Members) != 0 || len(withNils.Docker.Registries) != 1 {
		t.Fatalf("nil cleanup = %+v, %v", withNils, err)
	}
}

func migrateSchemaCheck() (bool, error) {
	conf := &Config{}
	if !migrateSchema(conf, nil) || conf.Schema.Version != schema.Version {
		return false, errors.New("schema migration failed")
	}
	if migrateSchema(conf, nil) {
		return false, errors.New("schema migration was not idempotent")
	}
	conf = &Config{Schema: &SchemaConfig{Version: 1}}
	if !migrateSchema(conf, nil) {
		return false, errors.New("legacy schema was not migrated")
	}
	if !migrateJWTSecret(&Config{}, nil) {
		return false, errors.New("JWT secret was not generated")
	}
	if !migratePasswords(&Config{Members: []*MemberConfig{{Username: "a", Password: "plaintext"}}}, nil) {
		return false, errors.New("plaintext password was not migrated")
	}
	hashed, err := secure.BcryptHash("plaintext")
	if err != nil {
		return false, err
	}
	if migratePasswords(&Config{Members: []*MemberConfig{{Username: "a", Password: hashed}}}, nil) {
		return false, errors.New("bcrypt password was migrated again")
	}
	data, _ := yaml.Marshal(map[string]any{"server": map[string]any{"proxyHeaderName": "X-User"}})
	if !migrateTHA(&Config{}, data) {
		return false, errors.New("THA migration failed")
	}
	if migrateTHA(&Config{THA: &THAConfig{}}, data) {
		return false, errors.New("existing THA was overwritten")
	}
	agentData, _ := yaml.Marshal(map[string]any{"agent": map[string]any{"model": "demo"}})
	if !migrateCopilot(&Config{}, agentData) {
		return false, errors.New("Copilot migration failed")
	}
	if migrateCopilot(&Config{}, nil) {
		return false, errors.New("missing agent section was migrated")
	}
	metricsData, _ := yaml.Marshal(map[string]any{"metrics": map[string]any{"hostDisabled": true}})
	conf = &Config{Metrics: &MetricsConfig{}}
	_ = migrateMetrics(conf, metricsData)
	return true, nil
}

func TestClusterEnvironmentValidation(t *testing.T) {
	previous := clusterConfig
	t.Cleanup(func() { clusterConfig = previous })
	for _, tt := range []struct {
		name, mode, url, token string
		ok                     bool
	}{
		{"server", ModeServer, "", "", true},
		{"center", "CENTER", "", "", true},
		{"agent", ModeAgent, "https://center.example.invalid/", strings.Repeat("a", 64), true},
		{"unknown mode", "cluster", "", "", false},
		{"agent without url", ModeAgent, "", strings.Repeat("a", 64), false},
		{"agent with path", ModeAgent, "https://center.example.invalid/path", strings.Repeat("a", 64), false},
		{"agent with query", ModeAgent, "https://center.example.invalid/?x=1", strings.Repeat("a", 64), false},
		{"agent with short token", ModeAgent, "https://center.example.invalid", "short", false},
		{"agent with whitespace token", ModeAgent, "https://center.example.invalid", strings.Repeat("a", 63) + " ", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ISRVD_MODE", tt.mode)
			t.Setenv("ISRVD_CENTER_URL", tt.url)
			t.Setenv("ISRVD_NODE_TOKEN", tt.token)
			err := loadClusterEnv()
			if (err == nil) != tt.ok {
				t.Fatalf("loadClusterEnv = %v", err)
			}
			if tt.ok {
				got := Cluster()
				if got.Mode != strings.ToLower(tt.mode) || strings.HasSuffix(got.CenterURL, "/") {
					t.Fatalf("cluster = %+v", got)
				}
				if IsCenter() != (got.Mode == ModeCenter) || IsAgent() != (got.Mode == ModeAgent) {
					t.Fatal("mode predicates disagree")
				}
			}
		})
	}
	t.Setenv("ISRVD_MODE", ModeServer)
	if err := loadClusterEnv(); err != nil {
		t.Fatal(err)
	}
}

func TestWatchConfigChangesWithEvents(t *testing.T) {
	previous := store
	previousCancel := watchCancel
	previousKey := storeKey
	t.Cleanup(func() {
		store, watchCancel, storeKey = previous, previousCancel, previousKey
		select {
		case <-ReloadCh:
		default:
		}
	})
	store = channelStore{events: make(chan cstore.Event)}
	storeKey = "config.yml"
	ctx, cancel := context.WithCancel(context.Background())
	select {
	case <-ReloadCh:
	default:
	}
	watchConfigChanges(ctx)
	store.(channelStore).events <- cstore.Event{Type: cstore.EventPut, Key: "config.yml"}
	select {
	case <-ReloadCh:
	case <-ctx.Done():
		t.Fatal("no reload event")
	}
	store.(channelStore).events <- cstore.Event{Type: cstore.EventDelete, Key: "config.yml"}
	close(store.(channelStore).events)
	cancel()
	watchWG.Wait()
}

type channelStore struct{ events chan cstore.Event }

func (channelStore) Get(string) ([]byte, error)                          { return nil, nil }
func (channelStore) Set(string, []byte) error                            { return nil }
func (channelStore) CheckAndSet(string, []byte, []byte) error            { return nil }
func (s channelStore) Watch(context.Context, string) <-chan cstore.Event { return s.events }
func (channelStore) Close() error                                        { return nil }

// 取消的请求不得进入配置修改，也不得发布新快照。
func TestUpdateHonorsCanceledContext(t *testing.T) {
	initFileConfig(t, "")
	before := Current().Server.Title
	mutated := false

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Update(ctx, func(draft *Snapshot) error {
		mutated = true
		draft.Server.Title = "canceled"
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Update with canceled ctx = %v", err)
	}
	if mutated {
		t.Fatal("mutator ran after the request context was canceled")
	}
	if got := Current().Server.Title; got != before {
		t.Fatalf("running snapshot changed to %q after canceled update", got)
	}
}
