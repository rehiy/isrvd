package app

import (
	"net/http"
	"strings"
	"testing"

	"isrvd/server/config"
	"isrvd/server/service/copilot"
)

const minimalCopilotOpenAPI = `{"openapi":"3.0.3","paths":{"/docker/containers":{"get":{"tags":["docker"],"summary":"列出容器","operationId":"DockerContainerList","responses":{"200":{"description":"ok"}}}}},"components":{"schemas":{}}}`

func newCopilotHandlerApp(t *testing.T) *App {
	t.Helper()
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	initAppConfig(t)
	return &App{serviceGeneration: &serviceGeneration{copilotSvc: copilot.NewService()}}
}

func TestCopilotCatalogHandlerBranches(t *testing.T) {
	app := newCopilotHandlerApp(t)
	callBehaviorHandler(t, app.copilotCatalog, http.MethodGet, "/api/copilot/catalog", nil, nil, http.StatusServiceUnavailable, "OpenAPI")
	if err := app.copilotSvc.OpenAPILoad([]byte(minimalCopilotOpenAPI)); err != nil {
		t.Fatal(err)
	}
	callBehaviorHandler(t, app.copilotCatalog, http.MethodGet, "/api/copilot/catalog", nil, nil, http.StatusOK, "docker")
	callBehaviorHandler(t, app.copilotCatalog, http.MethodGet, "/api/copilot/catalog?tag=docker", nil, nil, http.StatusOK, "DockerContainerList")
	callBehaviorHandler(t, app.copilotCatalog, http.MethodGet, "/api/copilot/catalog?path=/docker/containers&method=get", nil, nil, http.StatusOK, "列出容器")
	if routes := app.defineCopilotRoutes(); len(routes) != 2 || routes[0].Handler == nil {
		t.Fatalf("copilot routes = %+v", routes)
	}
}

func TestDecodeAGUIInputBranches(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want string
	}{
		{name: "single object", body: `{"runId":"r1"}`},
		{name: "multiple values", body: `{"runId":"r1"}{"runId":"r2"}`, want: "多个 JSON 值"},
		{name: "invalid json", body: `{`, want: ""},
		{name: "trailing garbage", body: `{"runId":"r1"} xyz`, want: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := filerContext(http.MethodPost, "/api/copilot/agui", strings.NewReader(tt.body))
			var input copilot.AGUIInput
			err := decodeAGUIInput(c.Writer, c.Request, 4096, &input)
			if tt.want != "" || tt.name == "invalid json" || tt.name == "trailing garbage" {
				if err == nil || (tt.want != "" && !strings.Contains(err.Error(), tt.want)) {
					t.Fatalf("decode = %v, want %q", err, tt.want)
				}
			} else if err != nil || input.RunID != "r1" {
				t.Fatalf("decode = %v, input = %+v", err, input)
			}
		})
	}
}

func TestCopilotAGUIHandlerBranches(t *testing.T) {
	app := newCopilotHandlerApp(t)
	callBehaviorHandler(t, app.copilotAGUI, http.MethodPost, "/api/copilot/agui", `[1,2]`, nil, http.StatusBadRequest, "请求体格式错误")
	callBehaviorHandler(t, app.copilotAGUI, http.MethodPost, "/api/copilot/agui", `{}`, nil, http.StatusBadRequest, "缺少 runId")
	cfg := *config.Current()
	srv := *cfg.Server
	srv.MaxUploadSize = 1024
	cfg.Server = &srv
	config.Publish(&cfg)
	big := `{"runId":"r1","padding":"` + strings.Repeat("x", 4096) + `"}`
	callBehaviorHandler(t, app.copilotAGUI, http.MethodPost, "/api/copilot/agui", big, nil, http.StatusRequestEntityTooLarge, "请求体过大")
	callBehaviorHandler(t, app.copilotAGUI, http.MethodPost, "/api/copilot/agui", `{"runId":"r1","threadId":"t1"}`, nil, http.StatusOK, "RUN_ERROR")
}
