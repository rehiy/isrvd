package cstore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type etcdFake struct {
	server  *httptest.Server
	mu      sync.Mutex
	value   string
	exists  bool
	succeed bool
	fail    bool
	puts    int
	txns    int
}

func newEtcdFake(t *testing.T) (*EtcdStore, *etcdFake) {
	t.Helper()
	f := &etcdFake{succeed: true}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	store, err := newEtcdStore("etcd://"+f.server.Listener.Addr().String()+"/app/config?timeout=2s", options{})
	if err != nil {
		t.Fatal(err)
	}
	return store, f
}

func decodeBase64(raw string) string {
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return ""
	}
	return string(data)
}

func (f *etcdFake) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v3/watch" {
		_, _ = io.WriteString(w, `{"result":{"created":true}}`+"\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		http.Error(w, `{"error":"unavailable"}`, http.StatusInternalServerError)
		return
	}
	switch r.URL.Path {
	case "/v3/kv/range":
		if f.exists {
			fmt.Fprintf(w, `{"kvs":[{"value":%q}]}`, base64.StdEncoding.EncodeToString([]byte(f.value)))
		} else {
			fmt.Fprint(w, `{}`)
		}
	case "/v3/kv/put":
		f.puts++
		var body struct {
			Value string `json:"value"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.value = decodeBase64(body.Value)
		f.exists = true
		fmt.Fprint(w, `{}`)
	case "/v3/kv/txn":
		f.txns++
		if f.succeed {
			var body struct {
				Success []struct {
					RequestPut struct {
						Value string `json:"value"`
					} `json:"request_put"`
				} `json:"success"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Success) > 0 {
				f.value = decodeBase64(body.Success[0].RequestPut.Value)
				f.exists = true
			}
		}
		fmt.Fprintf(w, `{"succeeded":%t}`, f.succeed)
	default:
		http.NotFound(w, r)
	}
}

func TestOpenAndOpenWithKeyVariants(t *testing.T) {
	dir := t.TempDir()
	for _, uri := range []string{"file://" + dir, dir} {
		store, err := Open(uri)
		if err != nil {
			t.Fatalf("Open(%q): %v", uri, err)
		}
		if err := store.Set("plain.yml", []byte("value")); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Open(""); err == nil || !strings.Contains(err.Error(), "baseDir") {
		t.Fatalf("empty baseDir = %v", err)
	}
	if _, err := Open("redis://localhost:6379"); err == nil || !strings.Contains(err.Error(), "不支持的存储 URI") {
		t.Fatalf("unsupported scheme = %v", err)
	}
	for _, tt := range []struct {
		uri, wantKey string
	}{
		{"file://" + filepath.Join(dir, "config.yml"), "config.yml"},
		{filepath.Join(dir, "config.yml"), "config.yml"},
		{"relative/config.yml", "config.yml"},
	} {
		store, key, err := OpenWithKey(tt.uri)
		if err != nil || key != tt.wantKey {
			t.Fatalf("OpenWithKey(%q) = %q, %v", tt.uri, key, err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := OpenWithKey("redis://localhost/x"); err == nil {
		t.Fatal("OpenWithKey accepted unsupported scheme")
	}
	_, f := newEtcdFake(t)
	etcdStore, key, err := OpenWithKey("etcd://"+f.server.Listener.Addr().String()+"/app/config", WithEtcdCredentials("user", "pass"))
	if err != nil || key != "" || etcdStore == nil {
		t.Fatalf("etcd OpenWithKey = %v, %q, %v", etcdStore, key, err)
	}
	opts := applyOptions([]Option{WithEtcdCredentials("user", "pass")})
	if opts.etcdUsername != "user" || opts.etcdPassword != "pass" {
		t.Fatalf("applyOptions = %+v", opts)
	}
	if opts := applyOptions(nil); opts.etcdUsername != "" {
		t.Fatalf("empty options = %+v", opts)
	}
}

type customStore struct{}

func (customStore) Get(string) ([]byte, error)                 { return nil, nil }
func (customStore) Set(string, []byte) error                   { return nil }
func (customStore) CheckAndSet(string, []byte, []byte) error   { return nil }
func (customStore) Watch(context.Context, string) <-chan Event { return nil }
func (customStore) Close() error                               { return nil }

func TestOpenDataAndDataIdentity(t *testing.T) {
	dir := t.TempDir()
	source, err := newFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := OpenData(source, filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := data.(*FileStore); !ok {
		t.Fatalf("OpenData(file) = %T", data)
	}
	if err := data.Set("nodes.yml", []byte("- one")); err != nil {
		t.Fatal(err)
	}
	identity, err := DataIdentity(data, "nodes.yml")
	if err != nil || !strings.HasPrefix(identity, "file:") || !strings.HasSuffix(identity, "nodes.yml") {
		t.Fatalf("DataIdentity(file) = %q, %v", identity, err)
	}
	if _, err := DataIdentity(data, "../escape.yml"); err == nil {
		t.Fatal("DataIdentity accepted invalid key")
	}
	if _, err := DataIdentity(customStore{}, "x"); err == nil {
		t.Fatal("DataIdentity accepted unknown store")
	}
	if _, err := OpenData(customStore{}, dir); err == nil {
		t.Fatal("OpenData accepted unknown store")
	}
	etcdSource, _ := newEtcdFake(t)
	etcdData, err := OpenData(etcdSource, filepath.Join(dir, "business.v1"))
	if err != nil {
		t.Fatal(err)
	}
	derived, ok := etcdData.(*EtcdStore)
	if !ok || derived.client != etcdSource.client || !strings.HasSuffix(derived.fallback, string(filepath.Separator)) {
		t.Fatalf("OpenData(etcd) = %+v", derived)
	}
	if got, err := DataIdentity(etcdData, "nodes.yml"); err != nil || !strings.HasPrefix(got, "etcd:") || !strings.HasSuffix(got, "/app/config/nodes.yml") {
		t.Fatalf("DataIdentity(etcd) = %q, %v", got, err)
	}
}

func TestEtcdStoreConnectionOptions(t *testing.T) {
	_, f := newEtcdFake(t)
	addr := f.server.Listener.Addr().String()
	for _, tt := range []struct {
		uri, want string
	}{
		{"etcd://" + addr, "配置 key"},
		{"etcd://" + addr + "/", "配置 key"},
		{"etcd://" + addr + "/key?scheme=ftp", "scheme"},
		{"etcd://" + addr + "/key?timeout=invalid", "timeout"},
		{"etcd:///key", "endpoints"},
	} {
		if _, err := newEtcdStore(tt.uri, options{}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("newEtcdStore(%q) = %v, want %q", tt.uri, err, tt.want)
		}
	}
	store, err := newEtcdStore("etcd://alice:old@"+addr+","+addr+"/app/config?scheme=HTTP&timeout=3s&fallback=/tmp/data/",
		applyOptions([]Option{WithEtcdCredentials("bob", "new")}))
	if err != nil {
		t.Fatal(err)
	}
	if store.keyPath != "/app/config" || store.timeout != 3*time.Second || store.fallback != "/tmp/data/" {
		t.Fatalf("etcd options = %+v", store)
	}
	if _, err := Open("etcd://"+addr+"/app/config", WithEtcdCredentials("bob", "new")); err != nil {
		t.Fatal(err)
	}
	if got := store.etcdKey(""); got != "/app/config" {
		t.Fatalf("empty key = %q", got)
	}
	if got := store.etcdKey("nodes.yml"); got != "/app/config/nodes.yml" {
		t.Fatalf("derived key = %q", got)
	}
	if got := (&EtcdStore{keyPath: "/app/config/"}).etcdKey("x"); got != "/app/config/x" {
		t.Fatalf("trailing slash key = %q", got)
	}
	if got := (&EtcdStore{fallback: "/tmp/data/"}).fallbackPath("nodes.yml"); got != filepath.Join("/tmp/data", "nodes.yml") {
		t.Fatalf("fallback directory = %q", got)
	}
	if got := (&EtcdStore{fallback: "/tmp/data.yml"}).fallbackPath("nodes.yml"); got != "/tmp/data.yml" {
		t.Fatalf("fallback file = %q", got)
	}
	if got := (&EtcdStore{fallback: "/tmp/data.yml"}).fallbackPath(""); got != "/tmp/data.yml" {
		t.Fatalf("fallback empty key = %q", got)
	}
}

func TestEtcdStoreReadWriteAndFallback(t *testing.T) {
	store, f := newEtcdFake(t)
	if data, err := store.Get("nodes.yml"); err != nil || data != nil {
		t.Fatalf("missing key = %q, %v", data, err)
	}
	if err := store.Set("nodes.yml", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if data, err := store.Get("nodes.yml"); err != nil || string(data) != "one" {
		t.Fatalf("Get after Set = %q, %v", data, err)
	}
	if err := store.CheckAndSet("nodes.yml", []byte("one"), []byte("two")); err != nil {
		t.Fatalf("CheckAndSet: %v", err)
	}
	f.mu.Lock()
	f.succeed = false
	f.mu.Unlock()
	if err := store.CheckAndSet("nodes.yml", nil, []byte("stale")); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict = %v", err)
	}
	f.mu.Lock()
	f.succeed = true
	f.mu.Unlock()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.succeed, f.fail = false, false
	f.mu.Unlock()
	if err := store.CheckAndSet("nodes.yml", []byte("two"), []byte("three")); !errors.Is(err, ErrConflict) {
		t.Fatalf("txn conflict = %v", err)
	}
	f.mu.Lock()
	f.fail = true
	f.mu.Unlock()
	if _, err := store.Get("nodes.yml"); err == nil {
		t.Fatal("range error ignored")
	}
	if err := store.Set("nodes.yml", []byte("x")); err == nil {
		t.Fatal("put error ignored")
	}
	if err := store.CheckAndSet("nodes.yml", nil, []byte("x")); err == nil {
		t.Fatal("txn error ignored")
	}
	f.mu.Lock()
	f.fail, f.exists, f.succeed = false, false, true
	f.mu.Unlock()
	dir := t.TempDir()
	store.fallback = dir + string(filepath.Separator)
	if data, err := store.Get("nodes.yml"); err != nil || data != nil {
		t.Fatalf("missing fallback file = %q, %v", data, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nodes.yml"), []byte("imported"), 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := store.Get("nodes.yml"); err != nil || string(data) != "imported" {
		t.Fatalf("fallback import = %q, %v", data, err)
	}
	if f.txns == 0 {
		t.Fatal("fallback was not written back through a transaction")
	}
	if _, err := store.get(t.Context(), "nodes.yml", func(data []byte) error {
		if string(data) != "imported" {
			return errors.New("unexpected payload")
		}
		return nil
	}); err != nil {
		t.Fatalf("validated get: %v", err)
	}
	if _, err := store.get(t.Context(), "nodes.yml", func([]byte) error {
		return errors.New("rejected")
	}); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("validation rejection = %v", err)
	}
	// 回写冲突时重新读取后端当前值
	f.mu.Lock()
	f.exists, f.value, f.succeed = false, "", false
	f.mu.Unlock()
	if _, err := store.Get("nodes.yml"); err != nil {
		t.Fatalf("conflicting import = %v", err)
	}
	// fallback 是目录时读取应报错
	store.fallback = dir
	f.mu.Lock()
	f.exists = false
	f.mu.Unlock()
	if _, err := store.Get(""); err == nil || !strings.Contains(err.Error(), "读取 fallback") {
		t.Fatalf("invalid fallback path = %v", err)
	}
}

func TestEtcdStoreWatchEvents(t *testing.T) {
	store, f := newEtcdFake(t)
	f.mu.Lock()
	f.exists, f.value = true, "watched"
	f.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	events := store.Watch(ctx, "nodes.yml")
	select {
	case event, ok := <-events:
		if !ok || event.Key != "nodes.yml" || event.Type != EventPut || string(event.Value) != "watched" {
			t.Fatalf("watch event = %+v, %v", event, ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not deliver the initial state")
	}
	cancel()
	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("watch channel stayed open after cancellation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch channel did not close after cancellation")
	}
}

type typedStoreConfig struct {
	Name  string `yaml:"name"`
	Count int    `yaml:"count"`
}

func TestTypedStoreSetAndDecodeVal(t *testing.T) {
	store, err := newFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	typed := NewTypedWith[typedStoreConfig](store, "typed.yml")
	if err := typed.Set(context.Background(), typedStoreConfig{Name: "first", Count: 1}); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("Set before Get = %v", err)
	}
	if value, err := typed.Get(context.Background()); err != nil || value.Name != "" {
		t.Fatalf("Get of missing key = %+v, %v", value, err)
	}
	if err := typed.Set(context.Background(), typedStoreConfig{Name: "first", Count: 1}); err != nil {
		t.Fatal(err)
	}
	if value, err := typed.Get(context.Background()); err != nil || value.Name != "first" || value.Count != 1 {
		t.Fatalf("Get after Set = %+v, %v", value, err)
	}
	pointer := NewTypedWith[*typedStoreConfig](store, "typed.yml")
	if value, err := pointer.Get(context.Background()); err != nil || value == nil || value.Name != "first" {
		t.Fatalf("pointer TypedStore = %+v, %v", value, err)
	}
	if _, err := decodeVal[typedStoreConfig](nil); err != nil {
		t.Fatalf("decodeVal(nil): %v", err)
	}
	if _, err := decodeVal[typedStoreConfig]([]byte("name: [unterminated")); err == nil {
		t.Fatal("malformed YAML accepted")
	}
	bad := NewTypedWith[chan int](store, "bad.yml")
	if err := bad.Set(context.Background(), make(chan int)); err == nil || !strings.Contains(err.Error(), "序列化") {
		t.Fatalf("unsupported type = %v", err)
	}
}

func TestFileStoreWatchAndClose(t *testing.T) {
	store, err := newFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ch := store.Watch(context.Background(), "x.yml"); ch != nil {
		t.Fatal("FileStore.Watch must return a nil channel")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

// TypedStore 必须把调用方 ctx 传给底层文档，取消后不读写。
func TestTypedStoreHonorsContext(t *testing.T) {
	store, err := newFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	typed := NewTypedWith[typedStoreConfig](store, "typed-ctx.yml")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := typed.Get(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Get with canceled ctx = %v", err)
	}
	if err := typed.Set(ctx, typedStoreConfig{Name: "canceled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Set with canceled ctx = %v", err)
	}
}
