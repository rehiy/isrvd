package openapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveStructSchemaBranches(t *testing.T) {
	root := t.TempDir()
	ctrl := filepath.Join(root, "ctrl.go")
	if err := os.WriteFile(ctrl, []byte("package app\n\ntype Local struct {\n\t// 名称\n\tName string `json:\"name\"`\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	serviceDir := filepath.Join(root, "server", "service", "demo")
	if err := os.MkdirAll(serviceDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(serviceDir, "resp.go"), []byte("package demo\n\ntype Resp struct {\n\tID string `json:\"id\"`\n\tChild *Nested `json:\"child\"`\n}\n\ntype Nested struct { Value string `json:\"value\"` }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	g := newGenerator(root, &ProjectConfig{ServiceDir: "server/service"})
	g.appTypeFiles["Local"] = ctrl

	// Definition-file redirect plus a struct found in the source file.
	schema := g.resolveStructSchema("Local", map[string]string{"Local": "name:string"}, "other.go")
	if schema == nil || schema.TypeName != "Local" || len(schema.Fields) != 1 {
		t.Fatalf("local schema = %+v", schema)
	}
	if g.structCache["Local"] == nil {
		t.Fatal("local schema was not cached")
	}

	// Alias resolution and the serialized-fields fallback.
	fallback := g.resolveStructSchema("Alias", map[string]string{"__alias__Alias": "Local", "Local": "name:string"}, "")
	if fallback == nil {
		// "Local" was already cached but the local branch still returns the file schema.
		t.Fatal("alias schema was not resolved")
	}

	// qualified local type name
	if got := g.resolveStructSchema("Local.Extra", map[string]string{"Local": "name:string"}, ""); got == nil {
		t.Fatal("qualified local type was not resolved")
	}

	// Import alias resolution, service struct discovery and nested type resolution.
	if got := g.resolveStructSchema("demo.Resp", map[string]string{}, ctrl); got == nil || got.TypeName != "Resp" {
		t.Fatalf("service schema = %+v", got)
	}
	if g.structCache["demo.Resp"] == nil {
		t.Fatal("service schema was not cached")
	}
	cached := &SchemaInfo{TypeName: "Cached"}
	g.structCache["demo.Cached"] = cached
	if got := g.resolveStructSchema("demo.Cached", nil, ""); got != cached {
		t.Fatalf("cache lookup = %+v", got)
	}
	if got := g.resolveStructSchema("Unknown", nil, ""); got != nil {
		t.Fatalf("unknown schema = %+v", got)
	}
}
