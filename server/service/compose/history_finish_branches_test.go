package compose

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/rehiy/libgo/strutil"

	"isrvd/pkgs/compose"
)

func TestHistoryFinishUnavailableAndOversizedSnapshot(t *testing.T) {
	svc, root := newHistoryService(t)
	ctx := context.Background()
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	composeFile := filepath.Join(dir, compose.ComposeFileName)
	if err := os.WriteFile(composeFile, []byte("name: demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Swarm inspection is unavailable; only metadata should be recorded.
	svc.historyFinish(ctx, "swarm", "demo", "deploy", true)
	records, err := svc.historyList(context.Background(), "docker", "demo")
	if err != nil {
		t.Fatal(err)
	}
	swarmRecords, err := svc.historyList(context.Background(), "swarm", "demo")
	if err != nil || len(swarmRecords) != 1 || swarmRecords[0].HasSnapshot {
		t.Fatalf("swarm metadata history = %+v (%v)", swarmRecords, err)
	}

	// A snapshot larger than the limit is dropped, then retried as metadata only.
	big := "name: demo\n#" + strings.Repeat("x", 600*1024) + "\n"
	if err := os.WriteFile(composeFile, []byte(big), 0644); err != nil {
		t.Fatal(err)
	}
	svc.historyFinish(ctx, "docker", "demo", "deploy", true)
	records, err = svc.historyList(context.Background(), "docker", "demo")
	if err != nil || len(records) != 1 || records[0].HasSnapshot || !records[0].Success {
		t.Fatalf("oversized snapshot history = %+v (%v)", records, err)
	}
}

func TestHistorySaveConflictingVersion(t *testing.T) {
	svc, root := newHistoryService(t)
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	store, _, err := svc.historyStore(context.Background(), "docker", "demo")
	if err != nil {
		t.Fatal(err)
	}
	id := strutil.NewString()
	version, _, err := svc.historyVersionStore(context.Background(), "docker", "demo", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := version.Set(context.Background(), &HistoryRecord{ID: id, Snapshot: "stored"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.historySave(context.Background(), store, "docker", "demo", []HistoryRecord{{ID: id, Snapshot: "different"}}); err == nil || !strings.Contains(err.Error(), "内容不一致") {
		t.Fatalf("conflicting version = %v", err)
	}
}

func TestHistoryCleanupBranches(t *testing.T) {
	svc, root := newHistoryService(t)
	dir := filepath.Join(root, "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	retainedID := uuid.NewString()
	staleID := uuid.NewString()
	files := map[string]string{
		historyVersionFile("docker", retainedID): "retained",
		historyVersionFile("docker", staleID):    "stale",
		historyVersionFile("docker", "bad-id"):   "invalid uuid",
		historyVersionFile("swarm", staleID):     "other target",
		".isrvd-history-docker.yml":              "metadata",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("target", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0755); err != nil {
		t.Fatal(err)
	}
	svc.historyCleanup("docker", "demo", []HistoryRecord{{ID: retainedID}})
	for name, want := range map[string]bool{
		historyVersionFile("docker", retainedID): true,
		historyVersionFile("docker", staleID):    false,
		historyVersionFile("docker", "bad-id"):   true,
		historyVersionFile("swarm", staleID):     true,
		".isrvd-history-docker.yml":              true,
		"link":                                   true,
		"subdir":                                 true,
	} {
		_, err := os.Lstat(filepath.Join(dir, name))
		if (err == nil) != want {
			t.Fatalf("%s existence = %v, want %v", name, err == nil, want)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	svc.historyCleanup("docker", "demo", nil)
}
