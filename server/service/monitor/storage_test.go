package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/server/internal/monitoring"
)

func TestContainerHistoryShortIDMustBeUniqueAcrossRetention(t *testing.T) {
	dir := t.TempDir()
	collector := &Collector{ctr: monitoring.NewHistoryStore(dir, ContainerPrefix)}
	t.Cleanup(collector.Stop)
	now := time.Now()
	firstID := "abcdef" + strings.Repeat("1", 58)
	secondID := "abcdef" + strings.Repeat("2", 58)
	first := Record{Ts: now.Unix(), ContainerID: firstID, Data: []byte(`{"name":"/example"}`)}
	if err := collector.ctr.Append(t.Context(), first); err != nil {
		t.Fatal(err)
	}

	history, err := collector.History(t.Context(), "abcdef", 60)
	if err != nil || len(history) != 1 || history[0].ContainerID != firstID {
		t.Fatalf("unique short ID returned %+v (%v)", history, err)
	}

	// Seed a retained legacy JSONL file with a collision outside the query window.
	yesterday := now.AddDate(0, 0, -1)
	err = os.WriteFile(filepath.Join(dir, ContainerPrefix+"_"+yesterday.Format("2006-01-02")+".jsonl"),
		[]byte(fmt.Sprintf(`{"ts":%d,"container_id":%q,"data":{"name":"/older"}}`+"\n", yesterday.Unix(), secondID)), 0600)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := collector.History(t.Context(), "abcdef", 60); err == nil || len(history) != 0 {
		t.Fatalf("out-of-window collision returned %+v (%v)", history, err)
	}
	if history, err := collector.History(t.Context(), firstID, 60); err != nil || len(history) != 1 {
		t.Fatalf("full ID returned %+v (%v)", history, err)
	}
}

func TestHostExportReadsExistingHistoryWithoutSampling(t *testing.T) {
	dir := t.TempDir()
	collector := &Collector{host: monitoring.NewHistoryStore(dir, HostPrefix)}
	t.Cleanup(collector.Stop)
	record := Record{Ts: time.Now().Unix(), Data: []byte(`{"system":{"memoryTotal":256,"memoryUsed":64}}`)}
	if err := collector.host.Append(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	metrics, err := collector.HostMetricsText(t.Context())
	if err != nil || !strings.Contains(string(metrics), "isrvd_host_memory_used_bytes 64\n") {
		t.Fatalf("host metrics from persisted history: %s (%v)", metrics, err)
	}
}

func TestContainerHistoryByNameReadsRecordsAcrossInstances(t *testing.T) {
	store := monitoring.NewHistoryStore(t.TempDir(), ContainerPrefix)
	defer store.Close()
	now := time.Now().Unix()
	for _, record := range []Record{
		{Ts: now - 10, ContainerID: "old", Data: []byte(`{"name":"/example"}`)},
		{Ts: now - 8, ContainerID: "unrelated", Data: []byte(`{"name":"/example-other"}`)},
		{Ts: now - 6, ContainerID: "new", Data: []byte(`{"name":"example"}`)},
		{Ts: now - 4, Data: []byte(`{"name":"example"}`)},
	} {
		if err := store.Append(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
	history, err := readContainerNameSince(t.Context(), store, "/example", 60)
	if err != nil || len(history) != 2 || history[0].ContainerID != "old" || history[1].ContainerID != "new" {
		t.Fatalf("same-name history returned %+v (%v)", history, err)
	}
}
