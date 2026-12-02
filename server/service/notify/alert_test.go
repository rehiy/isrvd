package notify

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"isrvd/server/config"
)

func useTempAlertStore(t *testing.T) {
	t.Helper()
	previous := config.Current()
	snapshot, server := *previous, *previous.Server
	server.RootDirectory = t.TempDir()
	snapshot.Server = &server
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })
}

func TestHostAlertsInheritOnlyActiveRules(t *testing.T) {
	useTempAlertStore(t)
	cpu := config.AlertRule{Metric: MetricCPU, Threshold: 80, Duration: 2}
	memory := config.AlertRule{Metric: MetricMemory, Threshold: 90, Duration: 1}
	cfg := &config.NotifyConfig{Rules: []*config.AlertRule{&cpu, &memory, nil, &cpu}}
	over := &HostUsage{CPUPercent: 85, MemoryPercent: 95}

	first := NewHostAlerts(cfg, nil)
	first.Check(over)
	if state := first.states[cpu]; state.firing || state.exceed != 1 {
		t.Fatalf("duplicate rules should count only one sample: %+v", state)
	}
	if !first.states[memory].firing {
		t.Fatal("alerts still track usage without configured webhooks")
	}
	modified := config.AlertRule{Metric: memory.Metric, Threshold: 91, Duration: memory.Duration}
	next := NewHostAlerts(&config.NotifyConfig{Rules: []*config.AlertRule{&modified, &cpu}}, first)
	if next.states[cpu] != first.states[cpu] || len(next.states) != 2 {
		t.Fatal("unchanged rule did not inherit its consecutive sample count")
	}
	if _, exists := next.states[memory]; exists || next.states[modified] != (ruleState{}) {
		t.Fatal("changed rule inherited old alert state")
	}
	next.Check(over)
	if !next.states[cpu].firing || first.states[cpu].firing {
		t.Fatal("next generation did not fire independently from its predecessor")
	}
	third := NewHostAlerts(&config.NotifyConfig{Rules: []*config.AlertRule{&cpu}}, next)
	if !third.states[cpu].firing {
		t.Fatal("unchanged firing rule did not inherit its state")
	}
	third.Check(&HostUsage{})
	if third.states[cpu] != (ruleState{}) || !next.states[cpu].firing {
		t.Fatal("recovery state should not modify the previous generation")
	}
	purged := NewHostAlerts(nil, next)
	reenabled := NewHostAlerts(cfg, purged)
	if len(purged.states) != 0 || reenabled.states[cpu] != (ruleState{}) || reenabled.states[memory] != (ruleState{}) {
		t.Fatal("removed rules retained state after re-enabling them")
	}
	independent := NewHostAlerts(cfg, nil)
	independent.Check(over)
	if independent.states[cpu].firing {
		t.Fatal("independent assembly inherited firing state")
	}
}

func TestHostAlertsUseNewChannelWithoutRepeatingAlert(t *testing.T) {
	useTempAlertStore(t)
	deliveries := make(chan string, 8)
	setupWebhookTest(t, func(r *http.Request) (*http.Response, error) {
		var event Event
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			return nil, err
		}
		deliveries <- r.URL.Host + ":" + event.Event
		return webhookResponse()
	})
	rule := &config.AlertRule{Metric: MetricCPU, Threshold: 80, Duration: 1}
	settings := func(host string) *config.NotifyConfig {
		return &config.NotifyConfig{
			Rules:    []*config.AlertRule{rule},
			Webhooks: []*config.WebhookConfig{{URL: "https://" + host}},
		}
	}
	previous := NewHostAlerts(settings("old.example.test"), nil)
	over := &HostUsage{CPUPercent: 80}
	previous.Check(over)
	awaitWebhook(t, deliveries, "old.example.test:resource.alert")
	current := NewHostAlerts(settings("new.example.test"), previous)
	current.Check(over)
	current.Check(&HostUsage{CPUPercent: -1})
	sendsWG.Wait()
	if len(deliveries) != 0 {
		t.Fatal("switching webhook or an unknown sample changed the alert state")
	}
	current.Check(&HostUsage{CPUPercent: 79})
	awaitWebhook(t, deliveries, "new.example.test:resource.recover")
}

func TestHostAlertsRetryPersistenceOnNextSample(t *testing.T) {
	useTempAlertStore(t)
	root := alertRoot()
	blocked := root + ".blocked"
	over := &HostUsage{CPUPercent: 85}
	under := &HostUsage{CPUPercent: 75}
	rule := &config.AlertRule{Metric: MetricCPU, Threshold: 80, Duration: 2}
	alerts := NewHostAlerts(&config.NotifyConfig{Rules: []*config.AlertRule{rule}}, nil)

	alerts.Check(over)
	if err := os.WriteFile(root, nil, 0600); err != nil {
		t.Fatal(err)
	}
	alerts.Check(over)
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	alerts.Check(over)
	alerts.Check(over)
	open, err := AlertList("open", 10)
	if err != nil || len(open) != 1 || open[0].Count != 1 {
		t.Fatalf("after store recovery: open=%+v err=%v", open, err)
	}

	if err := os.Rename(root, blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root, nil, 0600); err != nil {
		t.Fatal(err)
	}
	alerts.Check(under)
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(blocked, root); err != nil {
		t.Fatal(err)
	}
	alerts.Check(under)
	alerts.Check(under)
	recovered, err := AlertList("recovered", 10)
	if err != nil || len(recovered) != 1 || recovered[0].ID != open[0].ID || recovered[0].Count != 2 {
		t.Fatalf("after retrying recovery: records=%+v err=%v", recovered, err)
	}
}
