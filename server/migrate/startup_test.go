package migrate

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/cstore"
	"isrvd/pkgs/helper"
)

func TestMigrationRegistry(t *testing.T) {
	previous := 0
	for _, step := range migrations {
		if step.version <= previous {
			t.Fatalf("migration %d follows %d", step.version, previous)
		}
		if (step.config == nil) == (step.data == nil) {
			t.Fatalf("migration %d must register exactly one action", step.version)
		}
		previous = step.version
	}
	if previous != Version {
		t.Fatalf("last migration is %d, current version is %d", previous, Version)
	}
}

func TestStartupDataTransformsHistoryAndSecrets(t *testing.T) {
	root := t.TempDir()
	containers := filepath.Join(root, "containers")
	project := filepath.Join(containers, "demo")
	if err := os.MkdirAll(project, 0755); err != nil {
		t.Fatal(err)
	}
	store, err := cstore.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	secret := "0123456789abcdef0123456789abcdef"
	for key, value := range map[string]string{
		"webssh-cred.yml": "- id: old\n  user: tester\n  password: plaintext\n",
		"cron.yml":        "- id: old\n  type: DOCKER\n  image: example\n",
		fmt.Sprintf("compose-%x.yml", sha256.Sum256([]byte("docker:demo"))): "- id: old\n  snapshot: ciphertext\n",
	} {
		if err := store.Set(key, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Set("config.yml", []byte("schema: {version: 2}\n")); err != nil {
		t.Fatal(err)
	}
	validate := func([]byte, int) (DataSettings, error) {
		return DataSettings{RootDirectory: root, ContainerRoot: containers, DataSecret: secret}, nil
	}
	if _, err := Run(t.Context(), store, "config.yml", validate); err != nil {
		t.Fatal(err)
	}
	cred, err := store.Get("remote-cred.yml")
	if err != nil {
		t.Fatal(err)
	}
	var credentials []struct{ Password string }
	if err := yaml.Unmarshal(cred, &credentials); err != nil || len(credentials) != 1 {
		t.Fatalf("credential migration: %v", err)
	}
	aead, err := helper.NewSecretAEAD("isrvd-webssh", secret)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := helper.OpenSecret(aead, credentials[0].Password); err != nil || value != "plaintext" {
		t.Fatal("credential was not encrypted")
	}
	cron, err := store.Get("cron-list.yml")
	if err != nil || !strings.Contains(string(cron), "DOCKER_TMP") {
		t.Fatalf("cron migration: %v", err)
	}
	index, err := os.ReadFile(filepath.Join(project, ".isrvd-history-docker.yml"))
	if err != nil || bytes.Contains(index, []byte("ciphertext")) {
		t.Fatalf("invalid history index: %v", err)
	}
	version, err := os.ReadFile(filepath.Join(project, "compose.docker-old"))
	if err != nil || !bytes.Contains(version, []byte("ciphertext")) {
		t.Fatalf("history version missing: %v", err)
	}
	// A subsequent startup must leave both config bytes and legacy sources alone.
	rawConfig, err := store.Get("config.yml")
	if err != nil || !bytes.Contains(rawConfig, fmt.Appendf(nil, "version: %d", Version)) {
		t.Fatalf("wrong final config: %s, %v", rawConfig, err)
	}
	commentedConfig := append([]byte("# keep this comment\n"), rawConfig...)
	if err := store.Set("config.yml", commentedConfig); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("remote-cred.yml", []byte("[")); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), store, "config.yml", validate); err != nil {
		t.Fatal(err)
	}
	current, err := store.Get("config.yml")
	if err != nil || !bytes.Equal(commentedConfig, current) {
		t.Fatal("current config was rewritten")
	}
}

func TestStartupResumesAfterFailedMigration(t *testing.T) {
	root := t.TempDir()
	store, err := cstore.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	write := func(key, value string) {
		t.Helper()
		if err := store.Set(key, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	write("config.yml", "server: {}\n")
	write("webssh-host.yml", "- password: plaintext\n")
	write("webssh-cred.yml", "[")
	settings := DataSettings{RootDirectory: root}
	validate := func(data []byte, version int) (DataSettings, error) {
		var config struct {
			Schema struct {
				Version int `yaml:"version"`
			} `yaml:"schema"`
			Server struct {
				DataSecret string `yaml:"dataSecret"`
			} `yaml:"server"`
		}
		if err := yaml.Unmarshal(data, &config); err != nil {
			return settings, err
		}
		if config.Schema.Version != version || config.Server.DataSecret == "" {
			return settings, fmt.Errorf("invalid prepared config")
		}
		settings.DataSecret = config.Server.DataSecret
		return settings, nil
	}
	if _, err := Run(t.Context(), store, "config.yml", validate); err == nil {
		t.Fatal("malformed credentials did not stop migration")
	}
	checkpoint, err := store.Get("config.yml")
	if err != nil || !bytes.Contains(checkpoint, []byte("version: 2027010203")) {
		t.Fatalf("unexpected checkpoint: %s, %v", checkpoint, err)
	}
	secret := settings.DataSecret
	host, err := store.Get("remote-host.yml")
	if err != nil || len(host) == 0 {
		t.Fatalf("host was not migrated before failure: %v", err)
	}
	write("cron-list.yml", "[")
	write("webssh-cred.yml", "- password: plaintext\n")
	if _, err := Run(t.Context(), store, "config.yml", validate); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if settings.DataSecret != secret {
		t.Fatal("retry changed the persisted key")
	}
	current, err := store.Get("remote-host.yml")
	if err != nil || !bytes.Equal(current, host) {
		t.Fatal("retry rewrote existing ciphertext")
	}
	raw, err := store.Get("config.yml")
	if err != nil || !bytes.Contains(raw, fmt.Appendf(nil, "version: %d", Version)) {
		t.Fatalf("version did not advance: %s, %v", raw, err)
	}
}

func TestStartupRejectsFutureVersion(t *testing.T) {
	store, err := cstore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	future := fmt.Appendf(nil, "schema: {version: %d}\n", Version+1)
	if err := store.Set("config.yml", future); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), store, "config.yml", nil); err == nil {
		t.Fatal("future schema accepted")
	}
	got, err := store.Get("config.yml")
	if err != nil || !bytes.Equal(got, future) {
		t.Fatal("future config was rewritten")
	}
}

func TestStartupMovesDesktopTrust(t *testing.T) {
	root := t.TempDir()
	store, err := cstore.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	const hostKey = "desktop@desktop.example:3389"
	pin := strings.Repeat("ab", 32)
	remembered := strings.Repeat("cd", 32)
	for file, data := range map[string]string{
		"config.yml":           "schema: {version: 2027010205}\n",
		"remote-host.yml":      "- id: desktop\n  protocol: rdp\n  addr: desktop.example:3389\n  user: tester\n  certFingerprint: " + pin + "\n",
		"remote-rdp-trust.yml": hostKey + ":\n  alice: " + remembered + "\n",
	} {
		if err := store.Set(file, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Run(t.Context(), store, "config.yml", func([]byte, int) (DataSettings, error) {
		return DataSettings{RootDirectory: root}, nil
	}); err != nil {
		t.Fatal(err)
	}
	data, err := store.Get("remote-host.yml")
	if err != nil || bytes.Contains(data, []byte("certFingerprint")) || !bytes.Contains(data, []byte("user: tester")) {
		t.Fatalf("unexpected host data: %s, %v", data, err)
	}
	trust := cstore.NewTypedWith[map[string]map[string]string](store, "remote-rdp-trust.yml")
	pins, err := trust.Get(t.Context())
	if err != nil || pins[hostKey][""] != pin || pins[hostKey]["alice"] != remembered {
		t.Fatalf("unexpected trust records: %v, %v", pins, err)
	}
}
