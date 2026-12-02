package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/docker"
)

func TestContainerHistoryShortIDMustBeUniqueAcrossRetention(t *testing.T) {
	dir := t.TempDir()
	collector := &Collector{dockerMonitor: dockerMonitor{ctr: NewHistoryStore(dir, ContainerPrefix)}}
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

func TestContainerHistoryByNameReadsRecordsAcrossInstances(t *testing.T) {
	store := NewHistoryStore(t.TempDir(), ContainerPrefix)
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
	history, err := readContainerHistoryByName(t.Context(), store, "/example", 60)
	if err != nil || len(history) != 2 || history[0].ContainerID != "old" || history[1].ContainerID != "new" {
		t.Fatalf("same-name history returned %+v (%v)", history, err)
	}
}

func TestScanContainerSamplesDecodesLegacyAndSwarmRecords(t *testing.T) {
	dir := t.TempDir()
	collector := &Collector{dockerMonitor: dockerMonitor{ctr: NewHistoryStore(dir, ContainerPrefix)}}
	t.Cleanup(collector.Stop)
	now := time.Now()
	records := fmt.Sprintf(`{"ts":%d,"container_id":"legacy","data":{"name":"/legacy"}}
{"ts":%d,"container_id":"bad","data":null}
{"ts":%d,"container_id":"swarm","swarm":{"serviceID":"service","taskID":"task","nodeID":"node"},"data":{"name":"/swarm"}}
`, now.Unix(), now.Unix(), now.Unix())
	if err := os.WriteFile(filepath.Join(dir, ContainerPrefix+"_"+now.Format("2006-01-02")+".jsonl"), []byte(records), 0600); err != nil {
		t.Fatal(err)
	}
	var samples []ContainerSample
	err := collector.ScanContainerSamples(t.Context(), now.Unix(), nil, func(sample ContainerSample) { samples = append(samples, sample) })
	if err != nil || len(samples) != 2 {
		t.Fatalf("unexpected container samples: %+v (%v)", samples, err)
	}
	if samples[0].ContainerID != "legacy" || samples[0].Data.Name != "/legacy" || samples[0].Swarm != nil ||
		samples[1].ContainerID != "swarm" || samples[1].Swarm == nil || samples[1].Swarm.TaskID != "task" {
		t.Fatalf("container sample fields changed: %+v", samples)
	}

	samples = nil
	var sawMissingStats bool
	err = collector.ScanContainerSamples(t.Context(), now.Unix(), func(ts int64, id string, task *docker.SwarmTaskIdentity) bool {
		if id == "bad" {
			sawMissingStats = true
		}
		return ts == now.Unix() && task != nil && task.NodeID == "node"
	}, func(sample ContainerSample) { samples = append(samples, sample) })
	if err != nil || !sawMissingStats || len(samples) != 1 || samples[0].ContainerID != "swarm" {
		t.Fatalf("expected metadata filtering before Stats decoding: visited invalid Stats metadata=%v, samples=%+v (%v)", sawMissingStats, samples, err)
	}
}
