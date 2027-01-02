package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"isrvd/pkgs/cstore"
)

func TestDataFile(t *testing.T) {
	for _, pair := range []struct{ old, current string }{
		{"webssh-host.yml", "remote-host.yml"},
		{"webssh-cred.yml", "remote-cred.yml"},
		{"cron.yml", "cron-list.yml"},
	} {
		t.Run(pair.current, func(t *testing.T) {
			dir := t.TempDir()
			store, err := cstore.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			if err := dataFile[[]string](t.Context(), store, pair.current, pair.old, nil); err != nil {
				t.Fatal(err)
			}
			if data, err := store.Get(pair.current); err != nil || data != nil {
				t.Fatalf("missing data created: %q, %v", data, err)
			}
			old := []byte("# original\n- old\n")
			if err := store.Set(pair.old, old); err != nil {
				t.Fatal(err)
			}
			if err := dataFile[[]string](t.Context(), store, pair.current, pair.old, nil); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{pair.old, pair.current} {
				if data, err := store.Get(key); err != nil || !bytes.Equal(data, old) {
					t.Fatalf("%s: %q, %v", key, data, err)
				}
			}
			if err := store.Set(pair.current, []byte("[]\n")); err != nil {
				t.Fatal(err)
			}
			if err := dataFile[[]string](t.Context(), store, pair.current, pair.old, nil); err != nil {
				t.Fatal(err)
			}
			if data, err := store.Get(pair.current); err != nil || string(data) != "[]\n" {
				t.Fatalf("new value overwritten: %q, %v", data, err)
			}
			if info, err := os.Stat(filepath.Join(dir, pair.current)); err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("new file permissions: %v, %v", info, err)
			}
		})
	}
}

func TestDataFileRejectsInvalidLegacy(t *testing.T) {
	store, err := cstore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Set("cron.yml", []byte("[")); err != nil {
		t.Fatal(err)
	}
	if err := dataFile[[]string](t.Context(), store, "cron-list.yml", "cron.yml", nil); err == nil {
		t.Fatal("invalid legacy data accepted")
	}
	if data, err := store.Get("cron-list.yml"); err != nil || data != nil {
		t.Fatalf("invalid target created: %q, %v", data, err)
	}
}

func TestConfigEtcdFallbackOnlyAtStartup(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(file, []byte("server: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var value []byte
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v3/kv/range":
			var req struct{ Key []byte }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			if string(req.Key) != "/config" || value == nil {
				fmt.Fprint(w, "{}")
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"kvs": []map[string][]byte{{"value": value}}})
			}
		case "/v3/kv/txn":
			var req struct {
				Compare []struct {
					Target string
					Value  []byte
				}
				Success []struct {
					RequestPut struct{ Value []byte } `json:"request_put"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Success) != 1 {
				http.Error(w, "invalid transaction", http.StatusBadRequest)
				return
			}
			missing := value == nil && len(req.Compare) == 1 && req.Compare[0].Target == "VERSION"
			matched := value != nil && len(req.Compare) == 2 && req.Compare[1].Target == "VALUE" &&
				bytes.Equal(value, req.Compare[1].Value)
			if !missing && !matched {
				fmt.Fprint(w, `{"succeeded":false}`)
				return
			}
			value = req.Success[0].RequestPut.Value
			fmt.Fprint(w, `{"succeeded":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	store, key, err := cstore.OpenWithKey("etcd://" + server.Listener.Addr().String() + "/config?fallback=" + file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	doc, err := Run(t.Context(), store, key, func(data []byte, version int) (DataSettings, error) {
		if !bytes.Contains(data, fmt.Appendf(nil, "version: %d", version)) || !bytes.Contains(data, []byte("dataSecret:")) {
			return DataSettings{}, fmt.Errorf("unmigrated fallback")
		}
		return DataSettings{RootDirectory: dir, DataSecret: "0123456789abcdef0123456789abcdef"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	migrated := bytes.Clone(value)
	value = nil
	mu.Unlock()
	if !bytes.Contains(migrated, fmt.Appendf(nil, "version: %d", Version)) {
		t.Fatalf("fallback did not reach the current version: %s", migrated)
	}
	if data, err := doc.Read(t.Context(), nil); err != nil || data != nil {
		t.Fatalf("runtime read reimported fallback: %q, %v", data, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if value != nil {
		t.Fatal("runtime read wrote fallback")
	}
}

func TestDataFileEtcd(t *testing.T) {
	for _, mode := range []string{"old key", "local fallback", "current fallback", "conflict", "read error"} {
		t.Run(mode, func(t *testing.T) {
			const oldKey = "/config/cron.yml"
			const currentKey = "/config/cron-list.yml"
			values := map[string][]byte{}
			var mu sync.Mutex
			dir := t.TempDir()
			legacy := []byte("- old\n")
			if mode == "local fallback" || mode == "read error" {
				if err := os.WriteFile(filepath.Join(dir, "cron.yml"), legacy, 0600); err != nil {
					t.Fatal(err)
				}
			} else if mode == "current fallback" {
				if err := os.WriteFile(filepath.Join(dir, "cron-list.yml"), legacy, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				values[oldKey] = legacy
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.URL.Path {
				case "/v3/kv/range":
					var req struct{ Key []byte }
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					key := string(req.Key)
					if mode == "read error" && key == oldKey {
						http.Error(w, "unavailable", http.StatusBadGateway)
						return
					}
					if value, exists := values[key]; exists {
						_ = json.NewEncoder(w).Encode(map[string]any{"kvs": []map[string][]byte{{"value": value}}})
					} else {
						fmt.Fprint(w, "{}")
					}
				case "/v3/kv/txn":
					var req struct {
						Success []struct {
							RequestPut struct{ Key, Value []byte } `json:"request_put"`
						}
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Success) != 1 {
						http.Error(w, "invalid transaction", http.StatusBadRequest)
						return
					}
					put := req.Success[0].RequestPut
					key := string(put.Key)
					if mode == "conflict" && key == currentKey {
						values[key] = []byte("- concurrent\n")
					}
					_, exists := values[key]
					if !exists {
						values[key] = put.Value
					}
					fmt.Fprintf(w, `{"succeeded":%t}`, !exists)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			source, err := cstore.Open("etcd://" + server.Listener.Addr().String() + "/config?timeout=1s")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = source.Close() })
			store, err := cstore.OpenData(source, dir)
			if err != nil {
				t.Fatal(err)
			}
			err = dataFile[[]string](t.Context(), store, "cron-list.yml", "cron.yml", nil)
			if mode == "read error" {
				if err == nil {
					t.Fatal("backend error ignored")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if mode == "local fallback" || mode == "read error" {
				if _, exists := values[oldKey]; exists {
					t.Fatal("old etcd key unexpectedly created")
				}
			}
			want := legacy
			if mode == "conflict" {
				want = []byte("- concurrent\n")
			} else if mode == "read error" {
				want = nil
			}
			if got := values[currentKey]; !bytes.Equal(got, want) {
				t.Fatalf("new key = %q, want %q", got, want)
			}
		})
	}
}
