package remote

import (
	"context"
	"crypto/cipher"
	"errors"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/cstore"
	"isrvd/pkgs/helper"
)

func testAEAD(t *testing.T, material string) cipher.AEAD {
	t.Helper()
	aead, err := helper.NewSecretAEAD("isrvd-webssh", material)
	if err != nil {
		t.Fatal(err)
	}
	return aead
}

func newTestStore[T any, P storeItem[T]](t *testing.T, file, material string, prepare func(item, old P)) *itemStore[T, P] {
	t.Helper()
	dir := t.TempDir()
	source, err := cstore.Open("file://" + dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	data, err := cstore.OpenData(source, dir)
	if err != nil {
		t.Fatal(err)
	}
	ts := cstore.NewTypedWith[[]P](data, file)
	if _, err := ts.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &itemStore[T, P]{
		ts:      ts,
		aead:    testAEAD(t, material),
		label:   "测试条目",
		prepare: prepare,
	}
}

func TestSealOpenSecret(t *testing.T) {
	aead := testAEAD(t, "material-1")
	if got, err := sealSecret(aead, ""); err != nil || got != "" {
		t.Fatalf("empty secret = %q (%v)", got, err)
	}
	sealed, err := sealSecret(aead, "s3cret")
	if err != nil || !strings.HasPrefix(sealed, helper.SecretPrefix) || sealed == "s3cret" {
		t.Fatalf("sealed secret = %q (%v)", sealed, err)
	}
	if got, err := openSecret(aead, sealed); err != nil || got != "s3cret" {
		t.Fatalf("openSecret = %q (%v)", got, err)
	}
	if got, err := openSecret(aead, "legacy-plain"); err == nil || got != "" {
		t.Fatalf("legacy value = %q (%v)", got, err)
	}
	if _, err := openSecret(testAEAD(t, "material-2"), sealed); err == nil || !strings.Contains(err.Error(), "数据加密密钥可能已变更") {
		t.Fatalf("wrong key error = %v", err)
	}
}

func TestKeepSecrets(t *testing.T) {
	old := &Credential{Password: "old-password", PrivateKey: ""}
	for _, tt := range []struct {
		name                         string
		password, privateKey         string
		old                          *Credential
		wantPassword, wantPrivateKey string
	}{
		{"private key wins", "new", "key", nil, "", "key"},
		{"password wins", "new", "", nil, "new", ""},
		{"inherit password", "", "", old, "old-password", ""},
		{"no old value", "", "", nil, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			item := &Credential{Password: tt.password, PrivateKey: tt.privateKey}
			keepSecrets(item, tt.old)
			if item.Password != tt.wantPassword || item.PrivateKey != tt.wantPrivateKey {
				t.Fatalf("secrets = %q / %q", item.Password, item.PrivateKey)
			}
		})
	}
}

func TestPrepareHooks(t *testing.T) {
	for _, tt := range []struct {
		name, authType string
		cred           *Credential
	}{
		{"password", "password", &Credential{Password: "p"}},
		{"private key", "privateKey", &Credential{PrivateKey: "k"}},
		{"mixed", "privateKey", &Credential{Password: "p", PrivateKey: "k"}},
		{"empty", "", &Credential{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			credentialPrepare(tt.cred, nil)
			if tt.cred.AuthType != tt.authType {
				t.Fatalf("authType = %q, want %q", tt.cred.AuthType, tt.authType)
			}
		})
	}
	bound := &Host{CredentialID: "cred-1", User: "bob", Password: "p", PrivateKey: "k"}
	hostPrepare(bound, nil)
	if bound.Password != "p" || bound.PrivateKey != "k" {
		t.Fatalf("bound host secrets were cleared: %+v", bound)
	}
	standalone := &Host{Password: "p"}
	hostPrepare(standalone, &Host{Password: "old"})
	if standalone.Password != "p" || standalone.PrivateKey != "" {
		t.Fatalf("standalone host = %+v", standalone)
	}
}

func TestDesktopConfigurationFieldOrder(t *testing.T) {
	for _, config := range []any{
		Host{Protocol: "rdp", Domain: "office", User: "demo", Password: "encrypted"},
		Credential{Protocol: "rdp", Domain: "office", User: "demo", Password: "encrypted", AuthType: "password"},
	} {
		data, err := yaml.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "domain: office\nuser: demo\npassword: encrypted\n") {
			t.Errorf("%T fields are out of order:\n%s", config, data)
		}
	}
}

func TestItemStoreCRUD(t *testing.T) {
	store := newTestStore(t, "credentials.yml", "material", credentialPrepare)
	item := &Credential{Name: "ci", User: "alice", Password: "secret"}
	if err := store.create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	if item.ID == "" || item.AuthType != "password" {
		t.Fatalf("created item = %+v", item)
	}
	if got := store.get(item.ID); got == nil || got == item || got.Password != "secret" {
		t.Fatalf("get = %+v", got)
	}
	if got := store.get("missing"); got != nil {
		t.Fatalf("missing get = %+v", got)
	}
	list := store.list()
	if len(list) != 1 || list[0] == item {
		t.Fatalf("list = %+v", list)
	}
	list[0].Name = "mutated"
	if store.get(item.ID).Name != "ci" {
		t.Fatal("list exposed the internal item")
	}

	// 持久化时加密，内存中保持明文。
	stored, err := store.ts.Get(context.Background())
	if err != nil || len(stored) != 1 || !strings.HasPrefix(stored[0].Password, helper.SecretPrefix) || stored[0].PrivateKey != "" {
		t.Fatalf("persisted = %+v (%v)", stored, err)
	}
	if store.items[0].Password != "secret" {
		t.Fatal("in-memory secret was sealed")
	}

	update := &Credential{Name: "ci-2", User: "alice"}
	if err := store.update(context.Background(), item.ID, update); err != nil {
		t.Fatal(err)
	}
	if update.ID != item.ID || update.Password != "secret" || update.AuthType != "password" {
		t.Fatalf("updated item lost secrets: %+v", update)
	}
	if err := store.update(context.Background(), "missing", update); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("unknown update = %v", err)
	}
	if err := store.delete(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("unknown delete = %v", err)
	}
	if err := store.delete(context.Background(), item.ID); err != nil || len(store.list()) != 0 {
		t.Fatalf("delete = %v, list = %v", err, store.list())
	}
}

func TestRemoteServiceCRUD(t *testing.T) {
	hosts := newTestStore(t, "hosts.yml", "material", hostPrepare)
	credentials := newTestStore(t, "creds.yml", "material", credentialPrepare)
	s := &Service{hostStore: hosts, credentialStore: credentials}

	cred, err := s.CredentialCreate(context.Background(), &CredentialUpsertRequest{Name: "shared", User: "bob", Password: "cred-secret"})
	if err != nil || cred.ID == "" || cred.AuthType != "password" {
		t.Fatalf("credential = %+v (%v)", cred, err)
	}
	if len(s.CredentialList()) != 1 || s.CredentialInspect(cred.ID).Password != "cred-secret" {
		t.Fatal("credential list/inspect mismatch")
	}
	updated, err := s.CredentialUpdate(context.Background(), cred.ID, &CredentialUpsertRequest{Name: "shared-2", User: "bob"})
	if err != nil || updated.Name != "shared-2" || updated.Password != "cred-secret" {
		t.Fatalf("credential update = %+v (%v)", updated, err)
	}
	updated.Name = "local copy"
	if s.CredentialInspect(cred.ID).Name != "shared-2" {
		t.Fatal("credential update returned a mutable store item")
	}
	if _, err := s.CredentialUpdate(context.Background(), "missing", &CredentialUpsertRequest{}); err == nil {
		t.Fatal("unknown credential update accepted")
	}

	host, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "node", Addr: "example.invalid:22", CredentialID: cred.ID})
	if err != nil {
		t.Fatal(err)
	}
	if host.ID == "" || host.User != "bob" || host.Password != "" || host.CredentialName != "shared-2" {
		t.Fatalf("bound host = %+v", host)
	}
	if _, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "bad", Addr: "x", CredentialID: "missing"}); err == nil || !strings.Contains(err.Error(), "凭据 missing 不存在") {
		t.Fatalf("unknown credential host = %v", err)
	}
	if err := s.CredentialDelete(context.Background(), cred.ID); !errors.Is(err, ErrCredentialInUse) {
		t.Fatalf("credential in use = %v", err)
	}
	option, err := s.hostOption(host.ID)
	if err != nil || option.Addr != "example.invalid:22" || option.User != "bob" || option.Password != "cred-secret" {
		t.Fatalf("host option = %+v (%v)", option, err)
	}
	if _, err := s.hostOption("missing"); err == nil {
		t.Fatal("unknown host option accepted")
	}
	list := s.HostList()
	if len(list) != 1 || list[0].CredentialName != "shared-2" {
		t.Fatalf("host list = %+v", list)
	}
	if inspected := s.HostInspect(host.ID); inspected == nil || inspected.CredentialName != "shared-2" {
		t.Fatalf("host inspect = %+v", inspected)
	}

	standalone, err := s.HostCreate(context.Background(), &HostUpsertRequest{Name: "local", Addr: "::1", User: "root", Password: "pw"})
	if err != nil || standalone.Password != "pw" || standalone.CredentialName != "" {
		t.Fatalf("standalone host = %+v (%v)", standalone, err)
	}
	if option, err := s.hostOption(standalone.ID); err != nil || option.Password != "pw" || option.User != "root" || option.Addr != "[::1]:22" {
		t.Fatalf("standalone option = %+v (%v)", option, err)
	}
	changed, err := s.HostUpdate(context.Background(), standalone.ID, &HostUpsertRequest{Name: "local-2", Addr: "127.0.0.1:2222", User: "root"})
	if err != nil || changed.Name != "local-2" || changed.Password != "pw" {
		t.Fatalf("host update = %+v (%v)", changed, err)
	}
	if option, err := s.hostOption(standalone.ID); err != nil || option.Password != "pw" {
		t.Fatalf("host update lost password: %+v (%v)", option, err)
	}
	if _, err := s.HostUpdate(context.Background(), "missing", &HostUpsertRequest{}); err == nil {
		t.Fatal("unknown host update accepted")
	}
	if err := s.HostDelete(context.Background(), "missing"); err == nil {
		t.Fatal("unknown host delete accepted")
	}
	if err := s.HostDelete(context.Background(), host.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CredentialDelete(context.Background(), cred.ID); err != nil {
		t.Fatalf("credential delete after unbind = %v", err)
	}
	if len(s.CredentialList()) != 0 {
		t.Fatal("credential list should be empty")
	}
}
