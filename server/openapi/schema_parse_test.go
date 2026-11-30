package openapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSamePackageNestedSchemas(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "server", "service", "monitor")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"response.go": "package monitor\ntype Response struct { Latest *Record `json:\"latest,omitempty\"`; Records []*Record `json:\"records\"`; Value *float64 `json:\"value,omitempty\"` }\n",
		"record.go":   "package monitor\ntype Record struct { Data Values `json:\"data\"` }; type Values struct { Rate *float64 `json:\"rate,omitempty\"` }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g := newGenerator(root, DefaultConfig())
	g.collectServiceTypes()
	response := g.structCache["monitor.Response"]
	if response == nil {
		t.Fatal("response missing")
	}
	for _, field := range response.Fields {
		switch field.Name {
		case "latest":
			if field.Type != "*monitor.Record" {
				t.Fatal(field.Type)
			}
		case "records":
			if field.Type != "[]*monitor.Record" {
				t.Fatal(field.Type)
			}
		case "value":
			if field.Type != "*float64" {
				t.Fatal("primitive type was qualified")
			}
		}
	}
	record := g.structCache["monitor.Record"]
	if record == nil || record.Fields[0].Type != "monitor.Values" {
		t.Fatal("same-package nested value not qualified")
	}
	if len(g.pkgStructs) != 1 || !g.pkgStructs[dir]["Record"] || !g.pkgStructs[dir]["Values"] {
		t.Fatal("same-package struct names were not cached by directory")
	}
	prop := buildProperty(response.Fields[0].Type, g.structCache)
	if prop["$ref"] != "#/components/schemas/monitor.Record" {
		t.Fatalf("missing record reference: %v", prop)
	}
}
