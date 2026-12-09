package monitor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/docker"
)

func TestHistoryByNameBranches(t *testing.T) {
	if _, err := (*Collector)(nil).HistoryByName(t.Context(), "cid", "/example", 60); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil collector = %v", err)
	}
	if _, err := (&Collector{}).HistoryByName(t.Context(), "cid", "/example", 60); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("collector without docker = %v", err)
	}

	body := `{"Id":"cid","Name":"/example","State":{"Status":"running"},"Config":{"Image":"alpine"}}`
	status := http.StatusOK
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.51")
		if r.URL.Path == "/_ping" {
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer engine.Close()
	client, err := docker.NewDockerService(&docker.DockerConfig{Host: "tcp://" + strings.TrimPrefix(engine.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	store := NewHistoryStore(t.TempDir(), ContainerPrefix)
	defer store.Close()
	collector := &Collector{dockerMonitor: dockerMonitor{docker: client, ctr: store}}
	defer collector.Stop()
	now := time.Now().Unix()
	for _, record := range []Record{
		{Ts: now - 10, ContainerID: "old", Data: []byte(`{"name":"/example"}`)},
		{Ts: now - 5, ContainerID: "new", Data: []byte(`{"name":"example"}`)},
	} {
		if err := store.Append(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}

	history, err := collector.HistoryByName(t.Context(), "cid", "/example", 60)
	if err != nil || len(history) != 2 {
		t.Fatalf("HistoryByName = %+v (%v)", history, err)
	}
	history, err = collector.HistoryByName(t.Context(), "cid", "example", 60)
	if err != nil || len(history) != 2 {
		t.Fatalf("HistoryByName without slash = %+v (%v)", history, err)
	}
	for _, name := range []string{"", "/other"} {
		if _, err := collector.HistoryByName(t.Context(), "cid", name, 60); err == nil || !strings.Contains(err.Error(), "名称与 ID 不匹配") {
			t.Fatalf("name %q = %v", name, err)
		}
	}
	body = `{}`
	if _, err := collector.HistoryByName(t.Context(), "cid", "/example", 60); err == nil || !strings.Contains(err.Error(), "名称与 ID 不匹配") {
		t.Fatalf("inspect without base = %v", err)
	}
	body = `{"Id":"cid","Name":"/example"}`
	status = http.StatusNotFound
	if _, err := collector.HistoryByName(t.Context(), "cid", "/example", 60); err == nil {
		t.Fatal("inspect failure should propagate")
	}
}
