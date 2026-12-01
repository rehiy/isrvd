package monitoring

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

const MaxMetricSamples = 20000

// Series 保存标签及数值，直方图还包含分桶边界。
type Series struct {
	Name   string
	Labels []*dto.LabelPair
	Values []float64
	Bounds []float64
}

// Snapshot 用上一轮样本计算累计量差分，零值可用。
type Snapshot struct {
	previous map[string]Series
	at       time.Time
	epoch    string
	process  *float64
}

// Update returns numeric per-series differences without interpreting metric semantics.
func (p *Snapshot) Update(series map[string]Series, process *float64, now time.Time, maxGap time.Duration) ([]Series, float64) {
	period := now.Sub(p.at).Seconds()
	valid := !p.at.IsZero() && period > 0 && period <= maxGap.Seconds()
	if p.process != nil && process != nil && *p.process != *process {
		valid = false
	}
	if len(series) != len(p.previous) {
		valid = false
	}
	for key, current := range series {
		old, ok := p.previous[key]
		if !ok || !slices.Equal(current.Bounds, old.Bounds) || len(current.Values) != len(old.Values) {
			valid = false
			continue
		}
		for i, value := range current.Values {
			if value < old.Values[i] {
				valid = false
			}
		}
	}
	if !valid || p.epoch == "" {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			panic(err)
		}
		p.epoch = hex.EncodeToString(id[:])
	}
	var deltas []Series
	if valid {
		deltas = make([]Series, 0, len(series))
		for key, current := range series {
			values := slices.Clone(current.Values)
			for i := range values {
				values[i] -= p.previous[key].Values[i]
			}
			current.Values = values
			deltas = append(deltas, current)
		}
	} else {
		period = 0
	}
	p.previous, p.at, p.process = series, now, process
	return deltas, period
}

// Reset drops the counter baseline after a failed or missing sample.
func (p *Snapshot) Reset() {
	p.previous, p.at = nil, time.Time{}
}

func (p *Snapshot) Epoch() string { return p.epoch }

// DecodeMetrics bounds text decoding and validates only explicitly allowed families.
func DecodeMetrics(text []byte, allowed map[string]string) (map[string]*dto.MetricFamily, error) {
	if len(text) > maxPrometheusBodyBytes {
		return nil, errors.New("指标响应过大")
	}
	var selected bytes.Buffer
	for name, kind := range allowed {
		selected.WriteString("# TYPE ")
		selected.WriteString(name)
		selected.WriteString(" ")
		selected.WriteString(kind)
		selected.WriteString("\n")
	}
	scanner := bufio.NewScanner(bytes.NewReader(text))
	scanner.Buffer(make([]byte, 4096), 64<<10)
	lines := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		name := line
		if strings.HasPrefix(line, "#") {
			fields := strings.Fields(line)
			if len(fields) < 3 || (fields[1] != "TYPE" && fields[1] != "HELP") {
				continue
			}
			name = fields[2]
			if fields[1] == "TYPE" {
				if expected := allowed[name]; expected != "" && (len(fields) != 4 || fields[3] != expected) {
					return nil, errors.New("指标类型无效")
				}
				continue
			}
		} else if i := strings.IndexAny(line, "{ \t"); i >= 0 {
			name = line[:i]
		}
		family := name
		for _, suffix := range []string{"_bucket", "_sum", "_count"} {
			family = strings.TrimSuffix(family, suffix)
		}
		if allowed[name] == "" && allowed[family] == "" {
			continue
		}
		lines++
		if lines > MaxMetricSamples {
			return nil, errors.New("指标样本过多")
		}
		selected.WriteString(line)
		selected.WriteByte('\n')
	}
	if scanner.Err() != nil {
		return nil, errors.New("指标行过长")
	}
	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(&selected)
	if err != nil {
		return nil, errors.New("指标格式无效")
	}
	for _, family := range families {
		for _, metric := range family.Metric {
			if len(metric.Label) > 32 {
				return nil, errors.New("指标标签过多")
			}
			for _, label := range metric.Label {
				if len(label.GetName()) > 128 || len(label.GetValue()) > 1024 {
					return nil, errors.New("指标标签过长")
				}
			}
		}
	}
	return families, nil
}

func AddHistogram(series map[string]Series, name string, metric *dto.Metric, scale float64, includeBuckets bool) error {
	if metric.Histogram == nil {
		return errors.New("指标类型无效")
	}
	h := metric.Histogram
	values := []float64{h.GetSampleSum() * scale, float64(h.GetSampleCount())}
	var bounds []float64
	if includeBuckets {
		previous := -1.0
		count := uint64(0)
		for _, b := range h.Bucket {
			bound := b.GetUpperBound() * scale
			if math.IsNaN(bound) || bound <= previous || b.GetCumulativeCount() < count || b.GetCumulativeCount() > h.GetSampleCount() {
				return errors.New("延迟分桶无效")
			}
			previous, count = bound, b.GetCumulativeCount()
			bounds = append(bounds, bound)
			values = append(values, float64(count))
		}
		if len(bounds) == 0 || !math.IsInf(bounds[len(bounds)-1], 1) {
			bounds = append(bounds, math.Inf(1))
			values = append(values, float64(h.GetSampleCount()))
		}
	}
	return AddSeries(series, name, metric, values, bounds)
}

func AddSeries(series map[string]Series, name string, metric *dto.Metric, values, bounds []float64) error {
	for _, value := range values {
		if FiniteValue(value) == nil {
			return errors.New("指标数值无效")
		}
	}
	labels := slices.Clone(metric.Label)
	slices.SortFunc(labels, func(a, b *dto.LabelPair) int { return strings.Compare(a.GetName(), b.GetName()) })
	var key strings.Builder
	key.WriteString(name)
	for _, label := range labels {
		key.WriteByte('|')
		key.WriteString(label.GetName())
		key.WriteByte('=')
		key.WriteString(strconv.Quote(label.GetValue()))
	}
	id := key.String()
	if _, exists := series[id]; exists {
		return errors.New("指标序列重复")
	}
	series[id] = Series{Name: name, Labels: labels, Values: values, Bounds: bounds}
	return nil
}

func Label(labels []*dto.LabelPair, name string) string {
	for _, label := range labels {
		if label.GetName() == name {
			return label.GetValue()
		}
	}
	return ""
}

func FiniteValue(value float64) *float64 {
	if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}

func AddGauge(target **float64, value float64) {
	if FiniteValue(value) == nil {
		return
	}
	if *target == nil {
		*target = new(float64)
	}
	*target = FiniteValue(**target + value)
}

func Quantile95(bounds []float64, buckets map[float64]float64, count float64) *float64 {
	rank := count * 0.95
	lower, previous := 0.0, 0.0
	for _, upper := range bounds {
		cumulative := buckets[upper]
		if cumulative < previous || cumulative > count {
			return nil
		}
		if cumulative >= rank && cumulative > previous {
			if math.IsInf(upper, 1) {
				return nil
			}
			return FiniteValue(lower + (upper-lower)*(rank-previous)/(cumulative-previous))
		}
		lower, previous = upper, cumulative
	}
	return nil
}
