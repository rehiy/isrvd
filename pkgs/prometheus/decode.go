package prometheus

import (
	"bufio"
	"bytes"
	"errors"
	"strings"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

const MaxMetricSamples = 20000

// DecodeMetrics bounds text decoding and validates only explicitly allowed families.
func DecodeMetrics(text []byte, allowed map[string]string) (map[string]*dto.MetricFamily, error) {
	if len(text) > MaxPrometheusBodyBytes {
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
