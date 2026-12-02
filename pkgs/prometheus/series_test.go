package prometheus

import (
	"math"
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

func TestMetricSeriesRetainsCanonicalLabels(t *testing.T) {
	code, route := "code", "route"
	status, routeID := "200", "route|quoted=\"value\""
	labels := []*dto.LabelPair{{Name: &route, Value: &routeID}, {Name: &code, Value: &status}}
	series := make(map[string]Series)
	if err := AddSeries(series, "requests", &dto.Metric{Label: labels}, []float64{10}, nil); err != nil {
		t.Fatal(err)
	}
	if labels[0].GetName() != "route" {
		t.Fatal("original label order was modified")
	}
	if err := AddSeries(series, "requests", &dto.Metric{Label: []*dto.LabelPair{labels[1], labels[0]}}, []float64{20}, nil); err == nil {
		t.Fatal("same labels in different order created a second series")
	}
	baseline := Snapshot{}
	now := time.Unix(1000, 0)
	baseline.Update(series, nil, now, time.Minute)
	current := make(map[string]Series)
	if err := AddSeries(current, "requests", &dto.Metric{Label: labels}, []float64{20}, nil); err != nil {
		t.Fatal(err)
	}
	deltas, period := baseline.Update(current, nil, now.Add(10*time.Second), time.Minute)
	if period != 10 || len(deltas) != 1 || deltas[0].Values[0] != 10 || Label(deltas[0].Labels, "code") != status || Label(deltas[0].Labels, "route") != routeID || Label(deltas[0].Labels, "missing") != "" {
		t.Fatal("numeric deltas or label identity were lost")
	}
	for _, record := range current {
		if record.Values[0] != 20 {
			t.Fatal("delta changed the next baseline")
		}
	}
}

func TestMetricQuantileAndNonNegativeValues(t *testing.T) {
	bounds := []float64{10, 50, math.Inf(1)}
	nearMetric(t, Quantile95(bounds, map[float64]float64{10: 90, 50: 100, math.Inf(1): 100}, 100), 30)
	if Quantile95(bounds, map[float64]float64{10: 50, 50: 60, math.Inf(1): 100}, 100) != nil {
		t.Fatal("quantile in infinite bucket must be unknown")
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), -1} {
		if NonNegativeValue(value) != nil {
			t.Fatal("invalid value accepted")
		}
	}
	nearMetric(t, NonNegativeValue(0), 0)
}
