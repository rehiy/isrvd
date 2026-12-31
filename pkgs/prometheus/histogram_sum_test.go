package prometheus

import (
	"math"
	"testing"
)

func TestHistogramSumSummary(t *testing.T) {
	bounds := []float64{10, 20, math.Inf(1)}
	var empty HistogramSum
	if mean, p95 := empty.Summary(); mean != nil || p95 != nil {
		t.Fatalf("empty summary = %v, %v", mean, p95)
	}

	var latency HistogramSum
	latency.Add(Series{Values: []float64{40, 4, 4, 4, 4}, Bounds: bounds})
	latency.Add(Series{Values: []float64{80, 6, 0, 6, 6}, Bounds: bounds})
	mean, p95 := latency.Summary()
	if mean == nil || *mean != 12 {
		t.Fatalf("mean = %v", mean)
	}
	if p95 == nil || math.Abs(*p95-(10+10*5.5/6)) > 1e-9 {
		t.Fatalf("p95 = %v", p95)
	}

	latency.Add(Series{Values: []float64{0, 2, 2, 2}, Bounds: []float64{5, math.Inf(1)}})
	mean, p95 = latency.Summary()
	if mean == nil || *mean != 10 || p95 != nil {
		t.Fatalf("mixed bounds summary = %v, %v", mean, p95)
	}
}
