package copilot

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const catalogFixture = `{
  "components": {"schemas": {"Container": {"type": "object", "properties": {"name": {"type": "string"}}}}},
  "paths": {
    "/docker/containers": {"get": {"summary": "容器列表", "tags": ["docker"], "operationId": "dockerContainerList",
      "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Container"}}}}}}},
    "/docker/container/{id}": {"delete": {"summary": "删除容器", "tags": ["docker"],
      "parameters": [{"name": "id", "in": "path", "required": true}],
      "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object"}}}},
      "responses": {"200": {"content": {"application/json": {"schema": {"type": "string"}}}}}}},
    "/swarm/services": {"get": {"summary": "服务列表", "tags": ["swarm"],
      "responses": {"200": {"content": {"text/event-stream": {"schema": {"type": "string"}}}}}}},
    "/account/token": {"post": {"summary": "签发令牌"}}
  }
}`

func loadedCatalog(t *testing.T) *Service {
	t.Helper()
	s := NewService()
	if err := s.OpenAPILoad([]byte(catalogFixture)); err != nil {
		t.Fatalf("OpenAPILoad: %v", err)
	}
	return s
}

func TestOpenAPILoadAndLookupErrors(t *testing.T) {
	s := NewService()
	if _, err := s.OpenAPILookup(OpenAPIQuery{}); !errors.Is(err, ErrOpenAPIUnavailable) {
		t.Fatalf("lookup without spec = %v, want ErrOpenAPIUnavailable", err)
	}
	if err := s.OpenAPILoad([]byte("not json")); err == nil {
		t.Fatal("OpenAPILoad accepted invalid JSON")
	}
	if err := s.OpenAPILoad([]byte(`{"paths":{}}`)); err == nil {
		t.Fatal("OpenAPILoad accepted document without paths")
	}
}

func TestOpenAPILoadFailureKeepsSpec(t *testing.T) {
	s := loadedCatalog(t)
	if err := s.OpenAPILoad([]byte("not json")); err == nil {
		t.Fatal("OpenAPILoad accepted invalid JSON")
	}
	got, err := s.OpenAPILookup(OpenAPIQuery{})
	if err != nil {
		t.Fatalf("OpenAPILookup after failed load: %v", err)
	}
	if got.Mode != "catalog" || len(got.Tags) != 3 {
		t.Fatalf("catalog after failed load = %+v", got)
	}
}

func TestOpenAPILookupCatalog(t *testing.T) {
	got, err := loadedCatalog(t).OpenAPILookup(OpenAPIQuery{})
	if err != nil {
		t.Fatalf("OpenAPILookup: %v", err)
	}
	if got.Mode != "catalog" || len(got.Tags) != 3 {
		t.Fatalf("catalog = %+v", got)
	}
	want := []OpenAPITagInfo{{Name: "docker", Count: 2}, {Name: "other", Count: 1}, {Name: "swarm", Count: 1}}
	for i := range got.Tags {
		if got.Tags[i] != want[i] {
			t.Fatalf("tags = %+v, want %+v", got.Tags, want)
		}
	}
}

func TestOpenAPILookupList(t *testing.T) {
	s := loadedCatalog(t)
	tests := []struct {
		name      string
		query     OpenAPIQuery
		wantTotal int
		wantMode  string
	}{
		{"tag", OpenAPIQuery{Tag: "DOCKER"}, 2, "list"},
		{"method", OpenAPIQuery{Method: "GET"}, 2, "list"},
		{"keyword", OpenAPIQuery{Q: "container"}, 2, "list"},
		{"path with api prefix", OpenAPIQuery{Path: "/api/docker/container/:id"}, 1, "detail"},
		{"combined", OpenAPIQuery{Tag: "docker", Method: "GET"}, 1, "detail"},
		{"no match", OpenAPIQuery{Q: "missing"}, 0, "list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.OpenAPILookup(tt.query)
			if err != nil {
				t.Fatalf("OpenAPILookup: %v", err)
			}
			if got.Mode != tt.wantMode {
				t.Fatalf("mode = %q, want %q", got.Mode, tt.wantMode)
			}
			if tt.wantMode == "detail" {
				if got.Path == "" || got.Method == "" || got.Response == nil || len(got.Operations) != 0 {
					t.Fatalf("detail = %+v, want populated operation", got)
				}
				return
			}
			if got.Total != tt.wantTotal || len(got.Operations) != tt.wantTotal {
				t.Fatalf("list = %+v, want total %d", got, tt.wantTotal)
			}
			if tt.wantTotal == 0 && !strings.Contains(got.Hint, "没有匹配的接口") {
				t.Fatalf("empty result hint = %q", got.Hint)
			}
		})
	}
}

func TestOpenAPILookupDetail(t *testing.T) {
	got, err := loadedCatalog(t).OpenAPILookup(OpenAPIQuery{Path: "docker/containers", Method: "get"})
	if err != nil {
		t.Fatalf("OpenAPILookup: %v", err)
	}
	if got.Mode != "detail" || got.Method != "get" || got.Path != "/docker/containers" || got.Tag != "docker" {
		t.Fatalf("detail = %+v", got)
	}
	if len(got.Parameters) != 0 || got.RequestBody != nil || got.RequestBodyRequired {
		t.Fatalf("unexpected request fields: %+v", got)
	}
	response, ok := got.Response.(map[string]any)
	if !ok || response["type"] != "object" {
		t.Fatalf("$ref response not expanded: %+v", got.Response)
	}
	props, ok := response["properties"].(map[string]any)
	if !ok {
		t.Fatalf("nested schema not expanded: %+v", response)
	}
	if _, ok := props["name"]; !ok {
		t.Fatalf("schema properties = %+v", props)
	}
}

func TestOpenAPILookupToolUnsupportedReason(t *testing.T) {
	s := loadedCatalog(t)
	tests := []struct {
		path string
		want string
	}{
		{"/account/token", "密钥或令牌"},
		{"/swarm/services", "SSE"},
	}
	for _, tt := range tests {
		got, err := s.OpenAPILookup(OpenAPIQuery{Path: tt.path})
		if err != nil {
			t.Fatalf("OpenAPILookup: %v", err)
		}
		if !strings.Contains(got.ToolUnsupportedReason, tt.want) {
			t.Fatalf("reason for %s = %q, want %q", tt.path, got.ToolUnsupportedReason, tt.want)
		}
	}
}

func TestOpenAPIDualFormatSupportsJSONTool(t *testing.T) {
	const operation = `{"responses":{"200":{"content":{"text/event-stream":{},"application/json":{"schema":{"type":"object"}}}}}}`
	var op openAPIOp
	op.Description = "[SSE] 文案不决定响应类型"
	if err := json.Unmarshal([]byte(operation), &op.Raw); err != nil {
		t.Fatal(err)
	}
	if reason := op.toolUnsupportedReason(); reason != "" {
		t.Fatalf("dual-format operation is blocked: %s", reason)
	}
}

func TestOpenAPIListLimit(t *testing.T) {
	spec := &openAPISpec{}
	for i := 0; i < openAPIListLimit+3; i++ {
		spec.ops = append(spec.ops, openAPIOp{Method: "get"})
	}
	got := spec.list(spec.ops)
	if !got.Truncated || got.Total != openAPIListLimit+3 || len(got.Operations) != openAPIListLimit {
		t.Fatalf("list = total %d, truncated %v, operations %d", got.Total, got.Truncated, len(got.Operations))
	}
}

func TestNormalizeOpenAPIPath(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"", ""},
		{"  /api/docker/containers/  ", "/docker/containers"},
		{"docker/containers", "/docker/containers"},
		{"/docker/container/:id", "/docker/container/{id}"},
		{"/api/*path", "/{path}"},
	}
	for _, tt := range tests {
		if got := normalizeOpenAPIPath(tt.path); got != tt.want {
			t.Fatalf("normalizeOpenAPIPath(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}
