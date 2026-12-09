package i18n

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const testLang Lang = "test-lang"

func registerTestLanguage(t *testing.T) {
	t.Helper()
	Register(Language{Code: testLang, Tags: []string{"xx-Test", "xx"}}, map[string]string{
		"请求失败":            "request failed",
		"操作成功":            "operation succeeded",
		"共 %d 项":          "total %d items",
		"不支持的来源: %s":      "unsupported source: %s",
		"找不到 %s 的 %d 个结果": "no %d results for %s",
		"百分比 100%%":       "ratio 100%%",
		"":                "ignored",
		"删除失败":            "",
	})
}

func TestCatalogLookupAndSources(t *testing.T) {
	registerTestLanguage(t)
	cat := catalogFor(testLang)
	if cat == nil {
		t.Fatal("test language was not registered")
	}
	if got, ok := cat.lookup("请求失败"); !ok || got != "request failed" {
		t.Fatalf("exact lookup = %q, %v", got, ok)
	}
	for _, tt := range []struct {
		in, want string
	}{
		{"共 3 项", "total 3 items"},
		{"找不到 abc 的 5 个结果", "no abc results for 5"},
		{"不支持的来源: file", "unsupported source: file"},
		{"百分比 100%", "ratio 100%"},
	} {
		if got, ok := cat.lookup(tt.in); !ok || got != tt.want {
			t.Fatalf("lookup(%q) = %q, %v; want %q", tt.in, got, ok, tt.want)
		}
	}
	for _, segment := range []string{"", "already English", "中文未登记", "共 项", "共 -3 项"} {
		if got, ok := cat.lookup(segment); ok || got != segment {
			t.Fatalf("lookup(%q) = %q, %v; want unchanged", segment, got, ok)
		}
	}
	var nilCatalog *catalog
	if got, ok := nilCatalog.lookup("中文"); ok || got != "中文" {
		t.Fatalf("nil catalog lookup = %q, %v", got, ok)
	}
	sources := cat.sources()
	if !slices.IsSorted(sources) || !slices.Contains(sources, "请求失败") || slices.Contains(sources, "删除失败") || slices.Contains(sources, "") {
		t.Fatalf("sources = %+v", sources)
	}
	// 后登记的模板覆盖先登记的同名模板
	cat.add("共 %d 项", "count %d")
	if got, ok := cat.lookup("共 9 项"); !ok || got != "count 9" {
		t.Fatalf("duplicate template = %q, %v", got, ok)
	}
	cat.add("简单文案", "simple")
	if got, ok := cat.lookup("简单文案"); !ok || got != "simple" {
		t.Fatalf("late exact entry = %q, %v", got, ok)
	}
	cat.sortTemplates()
	if got, ok := cat.lookup("共 9 项"); !ok || got != "count 9" {
		t.Fatalf("sorted templates lost specificity: %q, %v", got, ok)
	}
}

func TestCompilePatternAndFillTemplate(t *testing.T) {
	if _, _, ok := compilePattern("无占位符"); ok {
		t.Fatal("plain source compiled as a template")
	}
	for _, tt := range []struct {
		source, input, wantCapture string
	}{
		{"数量 %d", "数量 42", "42"},
		{"名称 %s", "名称 demo", "demo"},
		{"转义 %q", "转义 'x'", "'x'"},
		{"百分比 %%", "百分比 %", ""},
		{"前缀 %v 与 %w 后缀", "前缀 A 与 B 后缀", "A"},
	} {
		t.Run(tt.source, func(t *testing.T) {
			pattern, head, ok := compilePattern(tt.source)
			if !ok || !strings.HasPrefix(tt.source, head) {
				t.Fatalf("compilePattern(%q) = %v, %q, %v", tt.source, pattern, head, ok)
			}
			match := pattern.FindStringSubmatch(tt.input)
			if match == nil {
				t.Fatalf("%q did not match %q", pattern, tt.input)
			}
			if tt.wantCapture != "" && match[1] != tt.wantCapture {
				t.Fatalf("first capture = %q, want %q", match[1], tt.wantCapture)
			}
		})
	}
	for _, tt := range []struct {
		template string
		args     []string
		want     string
	}{
		{"%s=%d %v %w %q %T", []string{"a", "1", "b", "c", "d", "e"}, "a=1 b c d e"},
		{"%s and %s", []string{"one"}, "one and %s"},
		{"100%% done", nil, "100% done"},
		{"literal %x and %", []string{"a"}, "literal %x and %"},
		{"", []string{"a"}, ""},
	} {
		if got := fillTemplate(tt.template, tt.args); got != tt.want {
			t.Fatalf("fillTemplate(%q, %v) = %q, want %q", tt.template, tt.args, got, tt.want)
		}
	}
}

func TestTranslateSegmentsAndFallbacks(t *testing.T) {
	registerTestLanguage(t)
	for _, tt := range []struct {
		name, message, want string
	}{
		{"whole template", "共 3 项", "total 3 items"},
		{"template with colon", "不支持的来源: file", "unsupported source: file"},
		{"multiline template", "不支持的来源: first\nsecond", "unsupported source: first\nsecond"},
		{"segmented", "请求失败: 操作成功", "request failed: operation succeeded"},
		{"partially translated", "请求失败: unknown", "request failed: unknown"},
		{"han prefix keeps ascii separator", "unknown: 请求失败", "unknown: request failed"},
		{"han prefix uses full width separator", "未知原因: 请求失败", "未知原因：request failed"},
		{"no entry", "中文未登记", "中文未登记"},
		{"empty", "", ""},
		{"ascii only", "plain text", "plain text"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Translate(testLang, tt.message); got != tt.want {
				t.Fatalf("Translate(%q) = %q, want %q", tt.message, got, tt.want)
			}
		})
	}
	if got := Translate(Source, "请求失败"); got != "请求失败" {
		t.Fatalf("source language = %q", got)
	}
	if got := Translate(Lang("not-registered"), "请求失败"); got != "请求失败" {
		t.Fatalf("unknown language = %q", got)
	}
	if !Known(testLang) || Known(Lang("not-registered")) {
		t.Fatal("Known did not reflect the registry")
	}
	languages := Languages()
	if !slices.IsSorted(languages) || !slices.Contains(languages, testLang) {
		t.Fatalf("Languages = %+v", languages)
	}
	if got := resolveTag("XX-TEST-extra"); got != testLang {
		t.Fatalf("resolveTag fallback = %q", got)
	}
	if got := resolveTag("unknown"); got != "" {
		t.Fatalf("unknown tag = %q", got)
	}
	for _, tt := range []struct {
		spec, want string
	}{
		{"", string(Default)},
		{" , ", string(Default)},
		{"xx;q=not-a-number", string(Default)},
		{"xx;q=0.9,xx;q=0.2", string(testLang)},
		{"xx;q=0,unknown;q=1", string(Default)},
		{"unknown;q=1,xx;q=0.5", string(testLang)},
		{"xx-test", string(testLang)},
		{"en;q=0.8,xx;q=0.5", "en"},
	} {
		if got := string(Parse(tt.spec)); got != tt.want {
			t.Fatalf("Parse(%q) = %q, want %q", tt.spec, got, tt.want)
		}
	}
	r := httptest.NewRequest("GET", "/?lang=xx", nil)
	r.Header.Set("Accept-Language", "en")
	if got := Negotiate(r); got != testLang {
		t.Fatalf("Negotiate = %q", got)
	}
	if got := TR(r, "请求失败"); got != "request failed" {
		t.Fatalf("TR = %q", got)
	}
}
