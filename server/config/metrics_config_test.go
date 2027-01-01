package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"isrvd/server/migrate"
)

func TestMetricsConfigCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		want    MetricsConfig
		missing bool
		legacy  bool
	}{
		{name: "missing section", input: `{}`, want: MetricsConfig{HostEnabled: true, ContainersEnabled: true}, missing: true},
		{name: "empty section", input: `{"metrics":{}}`, want: MetricsConfig{HostEnabled: true, ContainersEnabled: true}},
		{name: "explicit false", input: `{"metrics":{"hostEnabled":false,"containersEnabled":false}}`},
		{name: "legacy fields", input: `{"metrics":{"hostDisabled":true,"containersDisabled":false}}`, want: MetricsConfig{ContainersEnabled: true}, legacy: true},
		{name: "new fields take precedence", input: `{"metrics":{"hostEnabled":true,"hostDisabled":true,"containersEnabled":false,"containersDisabled":false}}`, want: MetricsConfig{HostEnabled: true}, legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.input)
			var request struct {
				Metrics *MetricsConfig `json:"metrics"`
			}
			if err := json.Unmarshal(data, &request); err != nil {
				t.Fatal(err)
			}
			if (request.Metrics == nil) != tc.missing {
				t.Fatalf("JSON metrics missing = %v, want %v", request.Metrics == nil, tc.missing)
			}
			if request.Metrics != nil && *request.Metrics != tc.want {
				t.Fatalf("JSON metrics = %+v, want %+v", *request.Metrics, tc.want)
			}

			var conf Config
			if err := yaml.Unmarshal(data, &conf); err != nil {
				t.Fatal(err)
			}
			snapshot, err := buildSnapshot(&conf)
			if err != nil {
				t.Fatal(err)
			}
			if got := *snapshot.Metrics; got != tc.want {
				t.Fatalf("snapshot metrics = %+v, want %+v", got, tc.want)
			}
			if got := migrate.Metrics(data); got != tc.legacy {
				t.Fatalf("migration needed = %v, want %v", got, tc.legacy)
			}
			if tc.legacy {
				out, err := yaml.Marshal(&conf)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(out), "Disabled:") {
					t.Fatalf("YAML still contains a legacy metrics key: %s", out)
				}
				var saved Config
				if err := yaml.Unmarshal(out, &saved); err != nil {
					t.Fatal(err)
				}
				if saved.Metrics == nil || *saved.Metrics != tc.want {
					t.Fatalf("unexpected round-tripped metrics: %+v", saved.Metrics)
				}
			}
		})
	}
}
