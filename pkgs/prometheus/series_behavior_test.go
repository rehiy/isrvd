package prometheus

import (
	"math"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
)

func floatPtr(v float64) *float64 { return &v }
func strPtr(v string) *string     { return &v }

func histogramMetric(count uint64, sum float64, bounds []float64, counts []uint64) *dto.Metric {
	h := &dto.Histogram{SampleCount: &count, SampleSum: &sum}
	for i, upper := range bounds {
		h.Bucket = append(h.Bucket, &dto.Bucket{CumulativeCount: &counts[i], UpperBound: &upper})
	}
	return &dto.Metric{Histogram: h}
}

func TestSnapshotResetEpochAndInvalidation(t *testing.T) {
	var snap Snapshot
	now := time.Unix(1000, 0)
	first := map[string]Series{"a": {Name: "a", Values: []float64{5}}}
	snap.Update(first, nil, now, time.Minute)
	if snap.Epoch() == "" {
		t.Fatal("first update did not initialize an epoch")
	}
	epoch := snap.Epoch()
	current := map[string]Series{"a": {Name: "a", Values: []float64{8}}}
	deltas, period := snap.Update(current, nil, now.Add(5*time.Second), time.Minute)
	if period != 5 || len(deltas) != 1 || deltas[0].Values[0] != 3 || snap.Epoch() != epoch {
		t.Fatalf("valid delta = %+v, %v, epoch %q", deltas, period, snap.Epoch())
	}
	invalid := []struct {
		name   string
		series map[string]Series
		at     time.Time
		gap    time.Duration
	}{
		{"reset epoch on too large gap", current, now.Add(time.Hour), time.Minute},
		{"non monotonic time", current, now, time.Minute},
		{"extra series", map[string]Series{"a": current["a"], "b": {Values: []float64{1}}}, now.Add(6 * time.Second), time.Minute},
		{"missing series", map[string]Series{}, now.Add(6 * time.Second), time.Minute},
		{"unknown key", map[string]Series{"other": {Values: []float64{9}}}, now.Add(6 * time.Second), time.Minute},
		{"bounds changed", map[string]Series{"a": {Name: "a", Values: []float64{9}, Bounds: []float64{1}}}, now.Add(6 * time.Second), time.Minute},
		{"value count changed", map[string]Series{"a": {Name: "a", Values: []float64{9, 1}}}, now.Add(6 * time.Second), time.Minute},
		{"counter decreased", map[string]Series{"a": {Name: "a", Values: []float64{1}}}, now.Add(6 * time.Second), time.Minute},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			var s Snapshot
			s.Update(first, nil, now, time.Minute)
			deltas, period := s.Update(tt.series, nil, tt.at, tt.gap)
			if len(deltas) != 0 || period != 0 {
				t.Fatalf("invalid delta = %+v, %v", deltas, period)
			}
		})
	}
	var process Snapshot
	process.Update(first, floatPtr(1), now, time.Minute)
	if _, period := process.Update(current, floatPtr(2), now.Add(time.Second), time.Minute); period != 0 {
		t.Fatalf("process restart was treated as continuous: %v", period)
	}
	if _, period := process.Update(current, floatPtr(2), now.Add(time.Second), time.Minute); period != 0 {
		t.Fatalf("baseline after restart should be zero: %v", period)
	}
	snap.Reset()
	if snap.previous != nil || !snap.at.IsZero() {
		t.Fatal("Reset did not drop the baseline")
	}
	if _, period := snap.Update(current, nil, now.Add(10*time.Second), time.Minute); period != 0 {
		t.Fatalf("period after Reset = %v", period)
	}
	if snap.Epoch() == "" {
		t.Fatal("Reset must keep the epoch identity")
	}
}

func TestHistogramAddBranches(t *testing.T) {
	series := make(map[string]Series)
	if err := HistogramAdd(series, "latency", &dto.Metric{}, 1, true); err == nil || err.Error() != "指标类型无效" {
		t.Fatalf("missing histogram = %v", err)
	}
	metric := histogramMetric(10, 25, []float64{1, 5}, []uint64{4, 9})
	if err := HistogramAdd(series, "latency", metric, 2, true); err != nil {
		t.Fatalf("HistogramAdd: %v", err)
	}
	got := series["latency"]
	if len(got.Values) != 5 || got.Values[0] != 50 || got.Values[1] != 10 || got.Values[2] != 4 || got.Values[3] != 9 || got.Values[4] != 10 {
		t.Fatalf("scaled values = %+v", got.Values)
	}
	if len(got.Bounds) != 3 || got.Bounds[0] != 2 || got.Bounds[1] != 10 || !math.IsInf(got.Bounds[2], 1) {
		t.Fatalf("bounds were not completed with +Inf: %+v / %+v", got.Bounds, got.Values)
	}
	if err := HistogramAdd(series, "latency", metric, 1, true); err == nil || err.Error() != "指标序列重复" {
		t.Fatalf("duplicate = %v", err)
	}
	other := make(map[string]Series)
	if err := HistogramAdd(other, "latency", metric, 1, false); err != nil {
		t.Fatalf("without buckets: %v", err)
	}
	if len(other["latency"].Values) != 2 || other["latency"].Bounds != nil {
		t.Fatalf("unbucketed series = %+v", other["latency"])
	}
	for _, tt := range []struct {
		name   string
		metric *dto.Metric
	}{
		{"NaN bound", histogramMetric(10, 1, []float64{math.NaN()}, []uint64{1})},
		{"duplicate bounds", histogramMetric(10, 1, []float64{1, 1}, []uint64{1, 2})},
		{"descending counts", histogramMetric(10, 1, []float64{1, 2}, []uint64{5, 4})},
		{"count above samples", histogramMetric(2, 1, []float64{1}, []uint64{3})},
		{"negative sum", histogramMetric(2, -1, nil, nil)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := HistogramAdd(make(map[string]Series), "x", tt.metric, 1, true); err == nil {
				t.Fatal("invalid histogram accepted")
			}
		})
	}
	empty := make(map[string]Series)
	if err := HistogramAdd(empty, "x", histogramMetric(3, 1, nil, nil), 1, true); err != nil {
		t.Fatalf("empty buckets: %v", err)
	}
	if got := empty["x"]; len(got.Bounds) != 1 || !math.IsInf(got.Bounds[0], 1) || got.Values[2] != 3 {
		t.Fatalf("implicit +Inf bucket = %+v", got)
	}
}

func TestSeriesAddGaugeAndQuantileBranches(t *testing.T) {
	series := make(map[string]Series)
	if err := SeriesAdd(series, "x", &dto.Metric{}, []float64{math.Inf(1)}, nil); err == nil || err.Error() != "指标数值无效" {
		t.Fatalf("invalid value = %v", err)
	}
	labels := []*dto.LabelPair{{Name: strPtr("b"), Value: strPtr("2")}, {Name: strPtr("a"), Value: strPtr("1")}}
	if err := SeriesAdd(series, "x", &dto.Metric{Label: labels}, []float64{1}, nil); err != nil {
		t.Fatal(err)
	}
	key := seriesKeyForTest("x", labels)
	if got, ok := series[key]; !ok || got.Labels[0].GetName() != "a" {
		t.Fatalf("labels were not sorted into a canonical key: %+v", series)
	}
	if Label(labels, "b") != "2" || Label(nil, "a") != "" {
		t.Fatal("Label lookup failed")
	}
	var gauge *float64
	GaugeAdd(&gauge, math.NaN())
	GaugeAdd(&gauge, -1)
	if gauge != nil {
		t.Fatal("invalid gauge value initialized the pointer")
	}
	GaugeAdd(&gauge, 2)
	GaugeAdd(&gauge, 3)
	nearMetric(t, gauge, 5)
	bounds := []float64{1, 10}
	if Quantile95(bounds, map[float64]float64{1: 5, 10: 1}, 10) != nil {
		t.Fatal("decreasing cumulative counts accepted")
	}
	if Quantile95(bounds, map[float64]float64{1: 12, 10: 12}, 10) != nil {
		t.Fatal("cumulative count above total accepted")
	}
	if Quantile95(bounds, map[float64]float64{1: 1, 10: 1}, 10) != nil {
		t.Fatal("zero-width bucket accepted")
	}
	nearMetric(t, Quantile95(bounds, map[float64]float64{1: 1, 10: 10}, 10), 9.5)
}

func seriesKeyForTest(name string, labels []*dto.LabelPair) string {
	// 复用实现的正规化规则，通过一次 SeriesAdd 取得键名。
	tmp := make(map[string]Series)
	_ = SeriesAdd(tmp, name, &dto.Metric{Label: labels}, []float64{0}, nil)
	for key := range tmp {
		return key
	}
	return ""
}
