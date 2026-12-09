package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func resetNotifySends(t *testing.T) {
	t.Helper()
	sendsMu.Lock()
	previousClosed, previousActive, previousQueues := sendsClosed, sendsActive, sendQueues
	sendsClosed, sendsActive, sendQueues = false, 0, map[[2]string]chan webhookDelivery{}
	sendsMu.Unlock()
	t.Cleanup(func() {
		sendsWG.Wait()
		sendsMu.Lock()
		sendsClosed, sendsActive, sendQueues = previousClosed, previousActive, previousQueues
		sendsMu.Unlock()
	})
}

func newWebhookReceiver(t *testing.T) (*httptest.Server, chan string) {
	t.Helper()
	received := make(chan string, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	return server, received
}

func waitWebhook(t *testing.T, received chan string) string {
	t.Helper()
	select {
	case body := <-received:
		return body
	case <-time.After(3 * time.Second):
		t.Fatal("webhook was not delivered")
		return ""
	}
}

func TestEventSendAndJobFailureNotifier(t *testing.T) {
	resetNotifySends(t)
	server, received := newWebhookReceiver(t)
	cfg := &config.NotifyConfig{
		Webhooks: []*config.WebhookConfig{nil, {Name: "empty", URL: "  "}, {Name: "main", URL: server.URL}},
		Events:   &config.FaultAlertConfig{CronEnabled: true},
	}
	if !WebhooksAvailable(cfg) {
		t.Fatal("valid webhook was not detected")
	}
	if WebhooksAvailable(nil) || WebhooksAvailable(&config.NotifyConfig{Webhooks: []*config.WebhookConfig{{URL: "ftp://x"}}}) {
		t.Fatal("invalid webhook reported as available")
	}
	if hooks := snapshotWebhooks(cfg); len(hooks) != 1 {
		t.Fatalf("snapshotWebhooks = %+v", hooks)
	}
	EventSend(cfg, "resource.cpu", &Event{Event: "resource.alert", Level: "warning", Title: "CPU", Data: map[string]any{"value": 90}})
	body := waitWebhook(t, received)
	var event Event
	if err := json.Unmarshal([]byte(body), &event); err != nil || event.Source != "isrvd" || event.Timestamp == 0 || event.Title != "CPU" || event.Data["value"] != float64(90) {
		t.Fatalf("event payload = %q, %v", body, err)
	}
	JobFailureNotifier(cfg)("job-1", "backup", "run-1", 12)
	failure := waitWebhook(t, received)
	if !strings.Contains(failure, "cron.failed") || !strings.Contains(failure, "backup") || !strings.Contains(failure, "run-1") || strings.Contains(failure, "secret-content") {
		t.Fatalf("failure payload = %q", failure)
	}
	disabled := &config.NotifyConfig{Webhooks: cfg.Webhooks, Events: &config.FaultAlertConfig{}}
	JobFailureNotifier(disabled)("job-1", "backup", "run-1", 12)
	JobFailureNotifier(nil)("job-1", "backup", "run-1", 12)
	EventSend(nil, "", nil)
	EventSend(cfg, "", nil)
	sendTo(nil, "", &Event{})
}

func TestWebhookRenderingValidationAndSendOne(t *testing.T) {
	resetNotifySends(t)
	server, received := newWebhookReceiver(t)
	hook := &config.WebhookConfig{Name: "templated", URL: server.URL, Template: `{"event":{{json .Event}},"title":"{{.Title}}"}`}
	evt := &Event{Event: "resource.alert", Level: "critical", Title: "磁盘", Message: "usage", Data: map[string]any{"disk": "/"}}
	body, err := renderBody(hook, evt)
	if err != nil || !strings.Contains(string(body), `"event":"resource.alert"`) || !strings.Contains(string(body), "磁盘") {
		t.Fatalf("renderBody = %q, %v", body, err)
	}
	if _, err := templateJSON(func() {}); err == nil {
		t.Fatal("non-serializable value accepted")
	}
	if got, err := templateJSON(map[string]int{"a": 1}); err != nil || got != `{"a":1}` {
		t.Fatalf("templateJSON = %q, %v", got, err)
	}
	if _, err := renderBody(&config.WebhookConfig{Template: "{{"}, evt); err == nil {
		t.Fatal("invalid template accepted")
	}
	if _, err := renderBody(&config.WebhookConfig{Template: "{{json .Data}}"}, &Event{Data: map[string]any{"bad": func() {}}}); err == nil {
		t.Fatal("template execution error accepted")
	}
	if standard, err := renderBody(&config.WebhookConfig{}, evt); err != nil || !strings.Contains(string(standard), "resource.alert") {
		t.Fatalf("standard body = %q, %v", standard, err)
	}
	for _, raw := range []string{"", "ftp://x", "https://", "://bad", "http://user@"} {
		if _, err := validateWebhookURL(raw); err == nil {
			t.Fatalf("validateWebhookURL(%q) accepted", raw)
		}
	}
	if got, err := validateWebhookURL("  " + server.URL + "  "); err != nil || got.String() != server.URL {
		t.Fatalf("valid webhook URL = %v, %v", got, err)
	}
	ctx := context.Background()
	sendOne(ctx, &config.WebhookConfig{URL: "ftp://invalid"}, evt)
	sendOne(ctx, &config.WebhookConfig{Template: "{{"}, evt)
	sendOne(ctx, hook, evt)
	if delivered := waitWebhook(t, received); !strings.Contains(delivered, "resource.alert") {
		t.Fatalf("templated delivery = %q", delivered)
	}
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	sendOne(ctx, &config.WebhookConfig{URL: failing.URL}, evt)
	failing.Close()
	sendOne(ctx, &config.WebhookConfig{URL: failing.URL}, evt)
	closedCtx, cancel := context.WithCancel(context.Background())
	cancel()
	sendOne(closedCtx, &config.WebhookConfig{URL: server.URL}, evt)
}

func TestSendToQueueBranches(t *testing.T) {
	resetNotifySends(t)
	server, received := newWebhookReceiver(t)
	hook := &config.WebhookConfig{Name: "keyed", URL: server.URL}
	evt := &Event{Event: "test", Source: "custom", Timestamp: 123}
	sendTo([]*config.WebhookConfig{nil, hook}, "key", evt)
	sendTo([]*config.WebhookConfig{hook}, "key", evt)
	_ = waitWebhook(t, received)
	select {
	case <-received:
	case <-time.After(500 * time.Millisecond):
	}
	sendsMu.Lock()
	sendsActive = maxWebhookSends
	sendsMu.Unlock()
	sendTo([]*config.WebhookConfig{{URL: server.URL}}, "other", evt)
	sendsMu.Lock()
	sendsActive = 0
	sendsClosed = true
	sendsMu.Unlock()
	sendTo([]*config.WebhookConfig{hook}, "key2", evt)
}
