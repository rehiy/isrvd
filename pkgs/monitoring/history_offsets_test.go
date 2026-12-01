package monitoring

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type testHistoryRecord struct {
	Ts          int64           `json:"ts"`
	Data        json.RawMessage `json:"data"`
	ContainerID string          `json:"container_id,omitempty"`
}

func TestHistoryOffsetsSeekWithoutSkippingOutOfOrderRecords(t *testing.T) {
	store := NewHistoryStore(t.TempDir(), "ctr")
	defer store.Close()
	now := time.Now()
	date := now.Format("2006-01-02")
	path := filepath.Join(store.dir, historyNaming(store.prefix).FileName(date))

	old := historyLine(t, now.Unix()-90, "old", 4096)
	fresh := historyLine(t, now.Unix()-20, "fresh", 16)
	late := historyLine(t, now.Unix()-30, "late", 16)
	initial := strings.Repeat(old, 130) + fresh + strings.Repeat(old, 130)
	if err := os.WriteFile(path, []byte(initial+strings.TrimSuffix(late, "\n")), 0600); err != nil {
		t.Fatal(err)
	}

	readIDs := func() []string {
		t.Helper()
		var ids []string
		err := store.Scan(t.Context(), now.Unix()-60, nil, func(line []byte) bool {
			var record testHistoryRecord
			if err := json.Unmarshal(line, &record); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, record.ContainerID)
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if ids := readIDs(); !slices.Equal(ids, []string{"fresh"}) {
		t.Fatalf("cold scan returned %v", ids)
	}
	offsets := store.offsets.days[date].offsets
	if off := offsetForTime(offsets, now.Unix()-60); off < historyOffsetStride || off >= int64(len(old)*130) {
		t.Fatalf("wrong warm seek offset %d", off)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n" + historyLine(t, now.Unix()-40, "out-of-order", 16)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if ids := readIDs(); !slices.Equal(ids, []string{"fresh", "late", "out-of-order"}) {
		t.Fatalf("warm scan missed a complete or out-of-order line: %v", ids)
	}

	replacement := path + ".new"
	if err := os.WriteFile(replacement, []byte(historyLine(t, now.Unix()-10, "replacement", 16)+strings.Repeat(old, 260)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if ids := readIDs(); !slices.Equal(ids, []string{"replacement"}) {
		t.Fatalf("file replacement retained old offsets: %v", ids)
	}
	if err := os.WriteFile(path, []byte(historyLine(t, now.Unix()-10, "truncated", 16)), 0600); err != nil {
		t.Fatal(err)
	}
	if ids := readIDs(); !slices.Equal(ids, []string{"truncated"}) {
		t.Fatalf("file truncation retained old offsets: %v", ids)
	}
}

func TestHistoryOffsetsAcrossDays(t *testing.T) {
	store := NewHistoryStore(t.TempDir(), "host")
	defer store.Close()
	now := time.Now()
	previous := now.AddDate(0, 0, -1)
	for _, sample := range []struct {
		when time.Time
		id   string
	}{
		{previous, "yesterday"}, {now, "today"},
	} {
		path := filepath.Join(store.dir, historyNaming(store.prefix).FileName(sample.when.Format("2006-01-02")))
		line := historyLine(t, sample.when.Unix(), sample.id, 4096)
		if err := os.WriteFile(path, []byte(strings.Repeat(line, 80)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, cutoff := range []int64{previous.Unix(), previous.Unix() + 1} {
		count := 0
		if err := store.Scan(t.Context(), cutoff, nil, func([]byte) bool { count++; return true }); err != nil {
			t.Fatal(err)
		}
		expected := 80
		if cutoff == previous.Unix() {
			expected = 160
		}
		if count != expected {
			t.Fatalf("cutoff %v returned %d records, want %d", cutoff, count, expected)
		}
	}
}

func historyLine(t *testing.T, ts int64, id string, padding int) string {
	t.Helper()
	data, err := json.Marshal(strings.Repeat("x", padding))
	if err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(testHistoryRecord{Ts: ts, Data: data, ContainerID: id})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}
