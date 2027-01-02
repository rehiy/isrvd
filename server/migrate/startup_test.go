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

func TestStartupConfigIdempotent(t *testing.T) {
	legacy := []byte(`schema:
  version: 1
server:
  jwtSecret: "0123456789abcdef0123456789abcdef"
  proxyHeaderName: X-User
agent:
  model: test
metrics:
  hostDisabled: true
  containersEnabled: false
  containersDisabled: false
`)
	current, err := configBytes(legacy, 2)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(current, []byte("proxyHeaderName")) || bytes.Contains(current, []byte("hostDisabled")) || bytes.Contains(current, []byte("agent:")) {
		t.Fatal("legacy fields remain")
	}
	again, err := configBytes(current, 2)
	if err != nil || !bytes.Equal(current, again) {
		t.Fatalf("migration is not idempotent: %v", err)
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
		"cron.yml": "- id: old\n  type: DOCKER\n  image: example\n",
		fmt.Sprintf("compose-%x.yml", sha256.Sum256([]byte("docker:demo"))): "- id: old\n  snapshot: ciphertext\n",
	} {
		if err := store.Set(key, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Data(t.Context(), store, root, containers, secret); err != nil {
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
	if err := Data(t.Context(), store, root, containers, secret); err != nil {
		t.Fatal(err)
	}
	current, err := store.Get("remote-cred.yml")
	if err != nil || !bytes.Equal(cred, current) {
		t.Fatal("encrypted data was rewritten")
	}
}
