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
	for _, name := range []string{"monitor.Record", "docker.ContainerSample"} {
		if _, ok := sharedSchemas[name]; !ok {
			t.Fatalf("shared monitoring schema missing: %s", name)
		}
	}
	for path, name := range map[string]string{"/monitor/apisix": "Apisix", "/monitor/caddy": "Caddy"} {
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
		schemaName := "monitor." + name + "MonitorResult"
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
		record := oa.Components.Schemas[map[string]string{"Apisix": "apisix.MonitorRecord", "Caddy": "caddy.MonitorRecord"}[name]].(map[string]any)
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

func TestResourceMonitorContract(t *testing.T) {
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
	if oa.Paths["/overview/monitor"] != nil {
		t.Fatal("monitoring must not be exposed by overview")
	}
	for _, source := range []string{"host", "container", "containers"} {
		op, ok := oa.Paths["/monitor/"+source]["get"].(map[string]any)
		if !ok || op["description"] == "" {
			t.Fatalf("missing %s operation", source)
		}
		parameters := map[string]map[string]any{}
		for _, entry := range op["parameters"].([]any) {
			parameter := entry.(map[string]any)
			parameters[parameter["name"].(string)] = parameter
		}
		if parameters["type"] != nil {
			t.Fatal("source dispatch parameter must not remain")
		}
		if source == "containers" {
			if len(parameters) != 0 {
				t.Fatal("snapshot must have no query parameters")
			}
		} else {
			window := parameters["since"]["schema"].(map[string]any)
			if window["default"] != float64(3600) || window["minimum"] != float64(0) || window["format"] != "int64" {
				t.Fatalf("invalid history window: %+v", window)
			}
			if source == "container" && (parameters["id"]["required"] != true || parameters["name"] == nil) {
				t.Fatal("container identity contract incomplete")
			}
			if source == "host" && (parameters["id"] != nil || parameters["name"] != nil) {
				t.Fatal("host must not accept container identity parameters")
			}
		}
		responses := op["responses"].(map[string]any)
		for _, status := range []string{"200", "401", "403", "500", "503"} {
			if responses[status] == nil {
				t.Fatalf("%s response missing for %s", status, source)
			}
		}
		if source == "container" && responses["400"] == nil {
			t.Fatal("missing container ID response missing")
		}
		schema := responses["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		payload := schema["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)["payload"].(map[string]any)
		if source == "containers" {
			if payload["$ref"] != "#/components/schemas/monitor.ContainerSnapshotResult" || payload["anyOf"] != nil {
				t.Fatalf("snapshot response contains non-snapshot payload: %+v", payload)
			}
		} else {
			variants := payload["anyOf"].([]any)
			if len(variants) != 3 || variants[1].(map[string]any)["type"] != "array" || variants[2].(map[string]any)["nullable"] != true {
				t.Fatalf("history/realtime response incomplete: %+v", variants)
			}
			if source == "host" {
				record := variants[0].(map[string]any)
				stat := record["properties"].(map[string]any)["data"].(map[string]any)
				if stat["$ref"] != "#/components/schemas/local.HostStat" || oa.Components.Schemas["local.HostStat"] == nil {
					t.Fatal("host stat schema missing")
				}
			}
		}
	}
}
