package openapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGetOpenAPITypeAndDataSchema(t *testing.T) {
	for _, tt := range []struct {
		goType, want string
	}{
		{"string", "string"}, {"int", "integer"}, {"int8", "integer"}, {"int32", "integer"},
		{"uint64", "integer"}, {"float32", "number"}, {"float64", "number"},
		{"bool", "boolean"}, {"interface{}", "string"}, {"unknown", "string"},
	} {
		if got := getOpenAPIType(tt.goType); got != tt.want {
			t.Fatalf("getOpenAPIType(%q) = %q, want %q", tt.goType, got, tt.want)
		}
	}
	schemas := map[string]*SchemaInfo{
		"account.MemberInfo": {TypeName: "account.MemberInfo"},
		"MemberInfo":         {TypeName: "MemberInfo"},
		"other_Thing":        {TypeName: "other_Thing"},
		"other.Thing":        {TypeName: "other.Thing"},
	}
	for _, tt := range []struct {
		typeName, want string
	}{
		{"string", `"type":"string"`},
		{"*int64", `"type":"integer"`},
		{"[]string", `"type":"array"`},
		{"[]*int", `"type":"integer"`},
		{"account.[]*MemberInfo", `"$ref":"#/components/schemas/account.MemberInfo"`},
		{"account.[]*other.Thing", `"$ref":"#/components/schemas/other.Thing"`},
		{"account.[]*Unknown", `"type":"object"`},
		{"account.[]*string", `"type":"string"`},
		{"[]*MemberInfo", `"$ref":"#/components/schemas/MemberInfo"`},
		{"[]*Unknown", `"type":"object"`},
		{"[]*other_Thing", `"$ref":"#/components/schemas/other_Thing"`},
		{"map[string]any", `"type":"object"`},
		{"account.MemberInfo", `"$ref":"#/components/schemas/account.MemberInfo"`},
		{"Missing", `"type":"object"`},
	} {
		data, err := json.Marshal(buildDataSchema(tt.typeName, schemas))
		if err != nil || !strings.Contains(string(data), tt.want) {
			t.Fatalf("buildDataSchema(%q) = %s, %v, want %q", tt.typeName, data, err, tt.want)
		}
	}
	if got := missingSchema("Missing"); got["type"] != "object" || !strings.Contains(got["description"].(string), "Missing") {
		t.Fatalf("missingSchema = %+v", got)
	}
}

func TestParseFieldsStringAndRetainSchemas(t *testing.T) {
	info := parseFieldsString("Demo", "name:string:true;count:int;broken;age:int64:true;:empty")
	if info.TypeName != "Demo" || len(info.Fields) != 4 || info.Fields[3].Name != "" {
		t.Fatalf("parseFieldsString = %+v", info)
	}
	if !info.Fields[0].Required || info.Fields[1].Required || !info.Fields[2].Required {
		t.Fatalf("required flags = %+v", info.Fields)
	}
	if got := parseFieldsString("Empty", ""); len(got.Fields) != 0 {
		t.Fatalf("empty fields = %+v", got)
	}
	oa := &OpenAPI{
		Paths: map[string]map[string]any{
			"/demo": {"get": map[string]any{"responses": []any{map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/Used"},
			}}}},
		},
		Components: OpenAPIComponents{Schemas: map[string]any{
			"Used": map[string]any{"type": "object", "properties": map[string]any{
				"child": map[string]any{"$ref": "#/components/schemas/Child"},
			}},
			"Child": map[string]any{"type": "object"}, "Orphan": map[string]any{"type": "object"},
		}},
	}
	if err := oa.retainReferencedSchemas(); err != nil {
		t.Fatal(err)
	}
	kept := oa.Components.Schemas
	if len(kept) != 2 || kept["Used"] == nil || kept["Child"] == nil || kept["Orphan"] != nil {
		t.Fatalf("retainReferencedSchemas = %+v", kept)
	}
	broken := &OpenAPI{
		Paths:      map[string]map[string]any{"/x": {"get": map[string]any{"$ref": "#/components/schemas/Missing"}}},
		Components: OpenAPIComponents{Schemas: map[string]any{}},
	}
	if err := broken.retainReferencedSchemas(); err == nil || !strings.Contains(err.Error(), "无法解析") {
		t.Fatalf("unresolved reference = %v", err)
	}
}
