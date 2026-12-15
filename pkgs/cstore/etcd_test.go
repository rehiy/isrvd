package cstore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEtcdStoreRejectsInvalidConnectionSettings(t *testing.T) {
	tests := []struct {
		uri  string
		want string
	}{
		{"etcd://127.0.0.1:2379/app/config?scheme=ftp", "scheme"},
		{"etcd://127.0.0.1:2379/app/config?scheme=file", "scheme"},
		{"etcd://127.0.0.1:2379/app/config?timeout=0s", "timeout"},
		{"etcd://127.0.0.1:2379/app/config?timeout=-1s", "timeout"},
		{"etcd://,,/app/config", "endpoints"},
	}
	for _, tt := range tests {
		t.Run(tt.uri, func(t *testing.T) {
			_, err := newEtcdStore(tt.uri, options{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("newEtcdStore(%q): expected %s validation error, got %v", tt.uri, tt.want, err)
			}
		})
	}
}

func TestTypedStoreValidatesEtcdFallbackBeforeImport(t *testing.T) {
	var imports atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3/kv/range":
			fmt.Fprint(w, `{}`)
		case "/v3/kv/txn":
			imports.Add(1)
			fmt.Fprint(w, `{"succeeded":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	root := t.TempDir()
	store, err := Open("etcd://" + server.Listener.Addr().String() + "/config?fallback=" + root + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	filename := "nodes.yml"
	nodes := NewTypedWith[[]string](store, filename)
	if err := os.WriteFile(filepath.Join(root, filename), []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := nodes.Get(context.Background()); err == nil || imports.Load() != 0 {
		t.Fatalf("malformed fallback reached etcd: error %v, imports %d", err, imports.Load())
	}
	if err := os.WriteFile(filepath.Join(root, filename), []byte("- example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err = nodes.document.Read(ctx, func([]byte) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || imports.Load() != 0 {
		t.Fatalf("canceled fallback import: error %v, imports %d", err, imports.Load())
	}
	if values, err := nodes.Get(context.Background()); err != nil || len(values) != 1 || values[0] != "example" || imports.Load() != 1 {
		t.Fatalf("valid fallback did not load and import: values %v, error %v, imports %d", values, err, imports.Load())
	}
}
