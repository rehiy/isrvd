package notify

import (
	"encoding/json"
	"net/http"
	"testing"

	"isrvd/server/config"
)

func TestHostAlertsInheritOnlyActiveRules(t *testing.T) {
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
