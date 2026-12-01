package openapi

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestMonitorContractIsCompleteAndScoped(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	data, err := Generate(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	var oa OpenAPI
	if err := json.Unmarshal(data, &oa); err != nil {
		t.Fatal(err)
	}
	discovery := newGenerator(root, DefaultConfig())
	discovery.collectServiceTypes()
	sharedSchemas := discovery.collectAllSchemas()
	for _, name := range []string{"monitoring.ContainerRecord", "monitoring.ContainerSample"} {
		if _, ok := sharedSchemas[name]; !ok {
			t.Fatalf("shared monitoring schema missing: %s", name)
		}
	}
	for path, name := range map[string]string{"/monitor/apisix": "apisix", "/monitor/caddy": "caddy"} {
		op := oa.Paths[path]["get"].(map[string]any)
		if op["description"] == "" {
			t.Fatal("operation semantics missing")
		}
		found := false
		for _, entry := range op["parameters"].([]any) {
			parameter := entry.(map[string]any)
			if parameter["name"] == "since" {
				found = true
				schema := parameter["schema"].(map[string]any)
				if parameter["required"] != false || parameter["description"] == "" || schema["type"] != "integer" || schema["format"] != "int64" || schema["default"] != float64(0) || schema["minimum"] != float64(0) {
					t.Fatalf("invalid window contract: %+v", parameter)
				}
			}
		}
		if !found {
			t.Fatal("window parameter missing")
		}
		for _, code := range []string{"200", "400", "401", "403", "500", "503"} {
			if op["responses"].(map[string]any)[code] == nil {
				t.Fatalf("response %s missing", code)
			}
		}
		schemaName := name + ".MonitorResult"
		success := op["responses"].(map[string]any)["200"].(map[string]any)
		response := success["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		payload := response["properties"].(map[string]any)["payload"].(map[string]any)
		if payload["$ref"] != "#/components/schemas/"+schemaName {
			t.Fatalf("wrong schema for %s: %+v", path, payload)
		}
		schema := oa.Components.Schemas[schemaName].(map[string]any)
		if len(schema["required"].([]any)) != 10 {
			t.Fatal("stable required fields missing")
		}
		properties := schema["properties"].(map[string]any)
		for _, field := range []string{"state", "storageState", "interval"} {
			if len(properties[field].(map[string]any)["enum"].([]any)) == 0 {
				t.Fatalf("%s enum missing", field)
			}
		}
		for _, field := range schema["required"].([]any) {
			if field == "latest" {
				t.Fatal("optional latest marked required")
			}
		}
		record := oa.Components.Schemas[name+".MonitorRecord"].(map[string]any)
		if len(record["required"].([]any)) != 3 {
			t.Fatal("sample contract incomplete")
		}
	}
	// The patch must not infer new required rules for existing host/config DTOs.
	g := newGenerator(root, DefaultConfig())
	baseline := &OpenAPI{Paths: map[string]map[string]any{}, Components: OpenAPIComponents{Schemas: map[string]any{
		"config.MonitorConfig": map[string]any{"type": "object", "properties": map[string]any{"interval": map[string]any{"type": "integer"}}},
	}}}
	g.completeMonitorContract(baseline)
	config := baseline.Components.Schemas["config.MonitorConfig"].(map[string]any)
	if _, ok := config["required"]; ok || len(baseline.Components.Schemas) != 1 {
		t.Fatal("monitor patch changed unrelated schemas")
	}
}
