package notify

import (
	"errors"
	"testing"
	"time"
)

func TestAlertLifecycle(t *testing.T) {
	root := t.TempDir()
	event := Event{Event: "container.alert", Timestamp: 100, Title: "test"}
	first, muted, err := recordAlert(root, "container:1", event, 2)
	if err != nil || muted || first == nil {
		t.Fatalf("record: %v", err)
	}
	deliveryFinished(first, "success")
	if err := updateAlert(root, first.id, "ack", "operator", 101); err != nil {
		t.Fatal(err)
	}
	if err := updateAlert(root, first.id, "silence", "operator", 102); err != nil {
		t.Fatal(err)
	}
	event.Timestamp = 103
	second, muted, err := recordAlert(root, "container:1", event, 2)
	if err != nil || !muted || second.id != first.id {
		t.Fatalf("repeat: %v, muted=%v", err, muted)
	}
	deliveryFinished(first, "failed")
	rows, err := listAlerts(root, "open", 10)
	if err != nil || len(rows) != 1 || rows[0].Count != 2 || rows[0].AcknowledgedBy != "operator" ||
		rows[0].Delivery.Skipped != 2 || rows[0].Delivery.Failed != 0 ||
		rows[0].Event.AlertID != first.id || rows[0].Event.ID != second.revision {
		t.Fatalf("open: %+v, %v", rows, err)
	}
	event.Event, event.Timestamp = "container.recover", 104
	_, muted, err = recordAlert(root, "container:1", event, 0)
	if err != nil || muted {
		t.Fatalf("recover: %v, muted=%v", err, muted)
	}
	rows, err = listAlerts(root, "recovered", 10)
	if err != nil || len(rows) != 1 || rows[0].SilencedUntil != 0 ||
		rows[0].InitialEvent.Event != "container.alert" || rows[0].InitialEvent.ID != first.revision {
		t.Fatalf("recovered: %+v, %v", rows, err)
	}
	event.Event, event.Timestamp = "container.alert", 105
	third, _, err := recordAlert(root, "container:1", event, 0)
	if err != nil || third.id == first.id {
		t.Fatalf("new incident: %v", err)
	}
	if err := updateAlert(root, third.id, "close", "operator", 106); err != nil {
		t.Fatal(err)
	}
	if err := updateAlert(root, "missing", "ack", "operator", 107); !errors.Is(err, ErrAlertNotFound) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAlertIndependentEvents(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 2; i++ {
		if _, _, err := recordAlert(root, "", Event{Event: "cron.failed", Timestamp: int64(i + 1)}, 0); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := listAlerts(root, "event", 2)
	if err != nil || len(rows) != 2 || rows[0].ID == rows[1].ID || rows[0].UpdatedAt != 2 {
		t.Fatalf("events: %+v, %v", rows, err)
	}
}

func TestAlertRetentionKeepsOpenRecords(t *testing.T) {
	rows := make([]AlertRecord, 0, alertRecordLimit+2)
	for i := 0; i <= alertHistoryLimit; i++ {
		rows = append(rows, AlertRecord{State: "recovered"})
	}
	for i := 0; i <= alertActiveLimit; i++ {
		rows = append(rows, AlertRecord{State: "open"})
	}
	rows = trimAlertRecords(rows)
	if len(rows) != alertRecordLimit {
		t.Fatalf("expected %d records, got %d", alertRecordLimit, len(rows))
	}
	if rows[alertHistoryLimit].State != "open" {
		t.Fatal("history evicted active records")
	}
}

func TestAlertListReportsExpiredDeliveryAsUnknown(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	expired, _, err := recordAlert(root, "", Event{Event: "cron.failed", Timestamp: now.Add(-time.Hour).Unix()}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := recordAlert(root, "", Event{Event: "cron.failed", Timestamp: now.Unix()}, 1); err != nil {
		t.Fatal(err)
	}
	rows, err := listAlerts(root, "", 2)
	if err != nil || len(rows) != 2 {
		t.Fatalf("reopened alert store: rows=%+v err=%v", rows, err)
	}
	if want := (AlertDelivery{Pending: 1}); rows[0].Delivery != want {
		t.Fatalf("active delivery: got %+v want %+v", rows[0].Delivery, want)
	}
	if want := (AlertDelivery{Unknown: 2}); rows[1].Delivery != want {
		t.Fatalf("expired delivery: got %+v want %+v", rows[1].Delivery, want)
	}

	deliveryFinished(expired, "success")
	rows, err = listAlerts(root, "", 2)
	if err != nil || len(rows) != 2 {
		t.Fatalf("after recording result: rows=%+v err=%v", rows, err)
	}
	if want := (AlertDelivery{Unknown: 1, Succeeded: 1}); rows[1].Delivery != want {
		t.Fatalf("updated delivery: got %+v want %+v", rows[1].Delivery, want)
	}
}
