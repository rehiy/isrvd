package monitor

import (
	"math"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
)

func nearMetric(t *testing.T, value *float64, expected float64) {
	t.Helper()
	if value == nil || math.Abs(*value-expected) > 1e-6 {
		t.Fatalf("got %v, want %g", value, expected)
	}
}

func withoutMetricTypes(text []byte) []byte {
	var lines []string
	for _, line := range strings.Split(string(text), "\n") {
		if !strings.HasPrefix(line, "# TYPE") {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func TestMetricSeriesRetainsCanonicalLabels(t *testing.T) {
	code, route := "code", "route"
	status, routeID := "200", "route|quoted=\"value\""
	labels := []*dto.LabelPair{{Name: &route, Value: &routeID}, {Name: &code, Value: &status}}
	series := make(map[string]metricSeries)
	if err := addMetricSeries(series, "requests", &dto.Metric{Label: labels}, []float64{10}, nil); err != nil {
		t.Fatal(err)
	}
	if labels[0].GetName() != "route" {
		t.Fatal("original label order was modified")
	}
	if err := addMetricSeries(series, "requests", &dto.Metric{Label: []*dto.LabelPair{labels[1], labels[0]}}, []float64{20}, nil); err == nil {
		t.Fatal("same labels in different order created a second series")
	}
	baseline := metricSnapshot{}
	now := time.Unix(1000, 0)
	baseline.update(series, nil, now, 15)
	current := make(map[string]metricSeries)
	if err := addMetricSeries(current, "requests", &dto.Metric{Label: labels}, []float64{20}, nil); err != nil {
		t.Fatal(err)
	}
	deltas, period := baseline.update(current, nil, now.Add(10*time.Second), 15)
	if period != 10 || len(deltas) != 1 || deltas[0].values[0] != 10 || metricLabel(deltas[0].labels, "code") != status || metricLabel(deltas[0].labels, "route") != routeID || metricLabel(deltas[0].labels, "missing") != "" {
		t.Fatal("numeric deltas or label identity were lost")
	}
	for _, record := range current {
		if record.values[0] != 20 {
			t.Fatal("delta changed the next baseline")
		}
	}
}

func TestMetricQuantileAndFiniteValues(t *testing.T) {
	bounds := []float64{10, 50, math.Inf(1)}
	nearMetric(t, metricQuantile(bounds, map[float64]float64{10: 90, 50: 100, math.Inf(1): 100}, 100), 30)
	if metricQuantile(bounds, map[float64]float64{10: 50, 50: 60, math.Inf(1): 100}, 100) != nil {
		t.Fatal("quantile in infinite bucket must be unknown")
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), -1} {
		if finiteMetricValue(value) != nil {
			t.Fatal("invalid value accepted")
		}
	}
	nearMetric(t, finiteMetricValue(0), 0)
}
