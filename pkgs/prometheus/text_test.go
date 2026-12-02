package prometheus

import (
	"bytes"
	"testing"
)

func TestWriterEscapesLabelsAndPreservesFiniteGauge(t *testing.T) {
	var writer Writer
	label := "quoted\"\\line\nvalue"
	writer.Write("gauge", "sample_value", "Fixture value.", Row{Labels: []string{"instance", label}, Value: -2.5})
	writer.Write("gauge", "missing_value", "Missing values are omitted.")
	text := writer.Bytes()
	if bytes.Contains(text, []byte("missing_value")) {
		t.Fatal("empty metric family must be omitted")
	}
	families, err := DecodeMetrics(text, map[string]string{"sample_value": "gauge"})
	if err != nil {
		t.Fatal(err)
	}
	metric := families["sample_value"].Metric[0]
	if metric.GetGauge().GetValue() != -2.5 || Label(metric.Label, "instance") != label {
		t.Fatalf("text roundtrip changed labels or gauge: %+v", metric)
	}
	var empty Writer
	if len(empty.Bytes()) != 0 {
		t.Fatal("empty writer must not invent samples")
	}
}
