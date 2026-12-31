package prometheus

import (
	"fmt"
	"strconv"
	"strings"
)

// Row 一行样本：labels 为 名称/取值 交替的键值对
type Row struct {
	Labels []string
	Value  float64
}

// Writer 按指标族分组输出指标文本格式（text exposition format）
type Writer struct{ b strings.Builder }

// Write 按指标族输出 HELP/TYPE 及样本行；rows 为空时不输出。
func (w *Writer) Write(typ, name, help string, rows ...Row) {
	if len(rows) == 0 {
		return
	}
	fmt.Fprintf(&w.b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
	for _, r := range rows {
		w.b.WriteString(name)
		for i := 0; i+1 < len(r.Labels); i += 2 {
			sep := ","
			if i == 0 {
				sep = "{"
			}
			fmt.Fprintf(&w.b, `%s%s="%s"`, sep, r.Labels[i], textEscaper.Replace(r.Labels[i+1]))
		}
		if len(r.Labels) > 0 {
			w.b.WriteByte('}')
		}
		w.b.WriteString(" ")
		w.b.WriteString(strconv.FormatFloat(r.Value, 'g', -1, 64))
		w.b.WriteString("\n")
	}
}

// textEscaper 转义标签值中的特殊字符。
var textEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// Bytes 返回已累积的指标文本。
func (w *Writer) Bytes() []byte { return []byte(w.b.String()) }
