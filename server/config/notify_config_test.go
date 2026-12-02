package config

import (
	"errors"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestNotifyConfigThresholdContract(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input FaultAlertConfig
		want  FaultAlertConfig
		valid bool
	}{
		{name: "zero defaults", want: FaultAlertConfig{RestartThreshold: 3, RestartWindow: 300, CertificateDays: 14}, valid: true},
		{name: "lower bounds", input: FaultAlertConfig{RestartThreshold: 1, RestartWindow: 30, CertificateDays: 1}, want: FaultAlertConfig{RestartThreshold: 1, RestartWindow: 30, CertificateDays: 1}, valid: true},
		{name: "upper bounds", input: FaultAlertConfig{RestartThreshold: 10000, RestartWindow: 86400, CertificateDays: 3650}, want: FaultAlertConfig{RestartThreshold: 10000, RestartWindow: 86400, CertificateDays: 3650}, valid: true},
		{name: "negative restart count", input: FaultAlertConfig{RestartThreshold: -1, RestartWindow: 47, CertificateDays: 9}, want: FaultAlertConfig{RestartThreshold: 3, RestartWindow: 47, CertificateDays: 9}},
		{name: "large restart count", input: FaultAlertConfig{RestartThreshold: 10001, RestartWindow: 47, CertificateDays: 9}, want: FaultAlertConfig{RestartThreshold: 3, RestartWindow: 47, CertificateDays: 9}},
		{name: "negative window", input: FaultAlertConfig{RestartThreshold: 4, RestartWindow: -1, CertificateDays: 9}, want: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 300, CertificateDays: 9}},
		{name: "short nonzero window", input: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 29, CertificateDays: 9}, want: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 300, CertificateDays: 9}},
		{name: "long window", input: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 86401, CertificateDays: 9}, want: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 300, CertificateDays: 9}},
		{name: "negative certificate days", input: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 47, CertificateDays: -1}, want: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 47, CertificateDays: 14}},
		{name: "large certificate days", input: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 47, CertificateDays: 3651}, want: FaultAlertConfig{RestartThreshold: 4, RestartWindow: 47, CertificateDays: 14}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := tc.input
			err := ValidateNotifyUpdate(&NotifyConfig{Events: &input})
			if (tc.valid && err != nil) || (!tc.valid && !errors.Is(err, ErrInvalidNotifyConfig)) {
				t.Fatalf("write validation: got %v, want valid=%v", err, tc.valid)
			}
			if got := FaultAlertNormalize(&input); got != tc.want {
				t.Fatalf("compatibility normalization: got %+v, want %+v", got, tc.want)
			}
			if input != tc.input {
				t.Fatalf("validation or normalization mutated input: %+v", input)
			}
		})
	}
	for _, value := range []*NotifyConfig{nil, {}} {
		if err := ValidateNotifyUpdate(value); err != nil {
			t.Errorf("absent section or events must be accepted: %v", err)
		}
	}
}

func TestLegacyNotifyConfigSnapshot(t *testing.T) {
	var legacy Config
	if err := yaml.Unmarshal([]byte(`notify:
  events:
    containerEnabled: true
    certificateEnabled: true
    restartThreshold: 10001
    restartWindow: 29
    certificateDays: 60
`), &legacy); err != nil {
		t.Fatal(err)
	}
	snapshot, err := buildSnapshot(&legacy)
	if err != nil {
		t.Fatal(err)
	}
	want := FaultAlertConfig{ContainerEnabled: true, CertificateEnabled: true, RestartThreshold: 3, RestartWindow: 300, CertificateDays: 60}
	if got := *snapshot.Notify.Events; got != want {
		t.Fatalf("legacy snapshot: got %+v, want %+v", got, want)
	}
	if legacy.Notify.Events.RestartThreshold != 10001 || legacy.Notify.Events.RestartWindow != 29 {
		t.Fatal("normalization mutated persisted input")
	}
	defaults, err := buildSnapshot(&Config{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := *defaults.Notify.Events, (FaultAlertConfig{RestartThreshold: 3, RestartWindow: 300, CertificateDays: 14}); got != want {
		t.Fatalf("missing legacy notify: got %+v, want %+v", got, want)
	}
}
