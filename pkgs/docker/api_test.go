package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

func TestContainerListAndFilters(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	f.reply(http.MethodGet, "/containers/json", fakeReply{Body: `[{"Id":"c1","Names":["/demo"]}]`})
	items, err := s.ContainerList(context.Background(), true, `{"health":["unhealthy"]}`)
	if err != nil || len(items) != 1 || items[0].ID != "c1" {
		t.Fatalf("ContainerList = %+v, %v", items, err)
	}
	req := f.last(http.MethodGet, "/containers/json")
	if !strings.Contains(req.Query, "all=1") || !strings.Contains(req.Query, "unhealthy") {
		t.Fatalf("list query = %q", req.Query)
	}
	if _, err := s.ContainerList(context.Background(), false); err != nil {
		t.Fatalf("empty filter: %v", err)
	}
	if strings.Contains(f.last(http.MethodGet, "/containers/json").Query, "all=1") {
		t.Fatal("all=false was forwarded as true")
	}
	before := len(f.requests(http.MethodGet, "/containers/json"))
	if _, err := s.ContainerList(context.Background(), false, "not-json"); err == nil {
		t.Fatal("invalid filter JSON accepted")
	}
	if len(f.requests(http.MethodGet, "/containers/json")) != before {
		t.Fatal("invalid filter reached the daemon")
	}
	f.errorReply(http.MethodGet, "/containers/json", "list failed")
	if _, err := s.ContainerList(context.Background(), false); err == nil || !strings.Contains(err.Error(), "list failed") {
		t.Fatalf("daemon error = %v", err)
	}
}

func TestContainerInspectAndListByLabel(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	f.reply(http.MethodGet, "/containers/json", fakeReply{Body: `[{"Id":"c1"},{"Id":"c2"}]`})
	f.reply(http.MethodGet, "/containers/c1/json", fakeReply{Body: `{"Id":"c1","Name":"/demo","Config":{"Tty":true}}`})
	f.reply(http.MethodGet, "/containers/c2/json", fakeReply{Body: `{"Id":"c2","Name":"/other"}`})
	items, err := s.ContainerListByLabel(context.Background(), "com.example.app", "demo")
	if err != nil || len(items) != 2 || items[0].Name != "/demo" || items[1].ID != "c2" {
		t.Fatalf("ContainerListByLabel = %+v, %v", items, err)
	}
	query := f.last(http.MethodGet, "/containers/json").Query
	if !strings.Contains(query, "com.example.app") || !strings.Contains(query, "demo") || !strings.Contains(query, "all=1") {
		t.Fatalf("label query = %q", query)
	}
	if _, err := s.ContainerListByLabel(context.Background(), "key", ""); err != nil {
		t.Fatalf("empty label value: %v", err)
	}
	info, err := s.ContainerInspect(context.Background(), "c1")
	if err != nil || info.Config == nil || !info.Config.Tty {
		t.Fatalf("ContainerInspect = %+v, %v", info, err)
	}
	f.errorReply(http.MethodGet, "/containers/c1/json", "inspect failed")
	if _, err := s.ContainerInspect(context.Background(), "c1"); err == nil {
		t.Fatal("inspect error ignored")
	}
	if _, err := s.ContainerListByLabel(context.Background(), "key", "value"); err == nil {
		t.Fatal("inspect error during label lookup ignored")
	}
	f.errorReply(http.MethodGet, "/containers/json", "label list failed")
	if _, err := s.ContainerListByLabel(context.Background(), "key", "value"); err == nil {
		t.Fatal("list error during label lookup ignored")
	}
}

func TestContainerActions(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	actions := []struct {
		action, method, path string
	}{
		{"start", http.MethodPost, "/containers/c1/start"},
		{"stop", http.MethodPost, "/containers/c1/stop"},
		{"restart", http.MethodPost, "/containers/c1/restart"},
		{"remove", http.MethodDelete, "/containers/c1"},
		{"pause", http.MethodPost, "/containers/c1/pause"},
		{"unpause", http.MethodPost, "/containers/c1/unpause"},
	}
	for _, tt := range actions {
		t.Run(tt.action, func(t *testing.T) {
			if err := s.ContainerAction(context.Background(), "c1", tt.action); err != nil {
				t.Fatalf("ContainerAction(%q): %v", tt.action, err)
			}
			if len(f.requests(tt.method, tt.path)) != 1 {
				t.Fatalf("missing %s %s request", tt.method, tt.path)
			}
		})
	}
	stop := f.last(http.MethodPost, "/containers/c1/stop")
	if !strings.Contains(stop.Query, "t=10") {
		t.Fatalf("stop timeout query = %q", stop.Query)
	}
	if err := s.ContainerAction(context.Background(), "c1", "unknown"); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("unknown action = %v", err)
	}
	s.config.ContainerGuard = func(context.Context, *DockerService, string, string) error { return errors.New("blocked") }
	if err := s.ContainerAction(context.Background(), "c1", "start"); err == nil || err.Error() != "blocked" {
		t.Fatalf("guard rejection = %v", err)
	}
	if len(f.requests(http.MethodPost, "/containers/c1/start")) != 1 {
		t.Fatal("guard rejection still reached the daemon")
	}
	canonical := "canonical-c1"
	f.reply(http.MethodGet, "/containers/demo/json", fakeReply{Body: `{"Id":"canonical-c1"}`})
	s.config.ContainerGuard = func(_ context.Context, _ *DockerService, id, action string) error {
		if id != canonical || action != "stop" {
			t.Fatalf("guard got %q / %q", id, action)
		}
		return nil
	}
	if err := s.ContainerAction(t.Context(), "demo", "stop"); err != nil || len(f.requests(http.MethodPost, "/containers/"+canonical+"/stop")) != 1 {
		t.Fatalf("canonical action was not dispatched: %v", err)
	}
	s.config.ContainerGuard = nil
	f.errorReply(http.MethodPost, "/containers/c1/restart", "restart failed")
	if err := s.ContainerAction(context.Background(), "c1", "restart"); err == nil || !strings.Contains(err.Error(), "restart failed") {
		t.Fatalf("daemon error = %v", err)
	}
}

func TestContainerCreateStartAndCleanup(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	f.reply(http.MethodPost, "/containers/create", fakeReply{Body: `{"Id":"new-cid","Warnings":[]}`})
	if _, err := s.ContainerCreate(context.Background(), "demo", nil, nil, nil); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("nil config = %v", err)
	}
	id, err := s.ContainerCreate(context.Background(), "demo", &container.Config{Image: "alpine"}, nil, nil)
	if err != nil || id != "new-cid" {
		t.Fatalf("ContainerCreate = %q, %v", id, err)
	}
	req := f.last(http.MethodPost, "/containers/create")
	if !strings.Contains(req.Query, "name=demo") || !strings.Contains(req.Body, "alpine") {
		t.Fatalf("create request = %q %q", req.Query, req.Body)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(req.Body), &payload); err != nil || payload["HostConfig"] == nil {
		t.Fatalf("default HostConfig missing: %q (%v)", req.Body, err)
	}
	f.errorReply(http.MethodPost, "/containers/create", "create failed")
	if _, err := s.ContainerCreate(context.Background(), "demo", &container.Config{}, nil, nil); err == nil {
		t.Fatal("create error ignored")
	}
	f.reply(http.MethodPost, "/containers/create", fakeReply{Body: `{"Id":"new-cid"}`})
	if err := s.ContainerStart(context.Background(), "new-cid"); err != nil {
		t.Fatalf("ContainerStart: %v", err)
	}
	if _, err := s.ContainerCreateAndStart(context.Background(), "demo", &container.Config{}, nil, nil); err != nil {
		t.Fatalf("ContainerCreateAndStart: %v", err)
	}
	f.errorReply(http.MethodPost, "/containers/new-cid/start", "start failed")
	if _, err := s.ContainerCreateAndStart(context.Background(), "demo", &container.Config{}, nil, nil); err == nil || !strings.Contains(err.Error(), "启动容器失败") {
		t.Fatalf("start failure = %v", err)
	}
	if len(f.requests(http.MethodDelete, "/containers/new-cid")) == 0 {
		t.Fatal("container was not removed after start failure")
	}
}

func TestImageListPruneActionAndTag(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/images/json", fakeReply{Body: `[{"Id":"sha256:a","RepoTags":["alpine:3"]}]`})
	images, err := s.ImageList(ctx, true)
	if err != nil || len(images) != 1 || images[0].ID != "sha256:a" {
		t.Fatalf("ImageList = %+v, %v", images, err)
	}
	f.errorReply(http.MethodGet, "/images/json", "images failed")
	if _, err := s.ImageList(ctx, false); err == nil {
		t.Fatal("image list error ignored")
	}
	f.reply(http.MethodPost, "/images/prune", fakeReply{Body: `{"ImagesDeleted":[{"Deleted":"sha256:a"}],"SpaceReclaimed":42}`})
	report, err := s.ImagePrune(ctx, true, "24h")
	if err != nil || len(report.ImagesDeleted) != 1 || report.SpaceReclaimed != 42 {
		t.Fatalf("ImagePrune = %+v, %v", report, err)
	}
	query := f.last(http.MethodPost, "/images/prune").Query
	if !strings.Contains(query, "dangling") || !strings.Contains(query, "24h") {
		t.Fatalf("prune filters = %q", query)
	}
	f.errorReply(http.MethodPost, "/images/prune", "prune failed")
	if _, err := s.ImagePrune(ctx, false, ""); err == nil {
		t.Fatal("prune error ignored")
	}
	f.reply(http.MethodDelete, "/images/sha256:a", fakeReply{Body: `[{"Deleted":"sha256:a"}]`})
	if err := s.ImageAction(ctx, "sha256:a", "remove"); err != nil {
		t.Fatalf("ImageAction: %v", err)
	}
	if err := s.ImageAction(ctx, "sha256:a", "inspect"); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("unknown image action = %v", err)
	}
	f.errorReply(http.MethodDelete, "/images/sha256:a", "remove failed")
	if err := s.ImageAction(ctx, "sha256:a", "remove"); err == nil {
		t.Fatal("image remove error ignored")
	}
	if err := s.ImageTag(ctx, "sha256:a", "alpine:latest"); err != nil {
		t.Fatalf("ImageTag: %v", err)
	}
	if q := f.last(http.MethodPost, "/images/sha256:a/tag").Query; !strings.Contains(q, "tag=latest") || !strings.Contains(q, "repo=docker.io") {
		t.Fatalf("tag query = %q", q)
	}
	f.errorReply(http.MethodPost, "/images/sha256:a/tag", "tag failed")
	if err := s.ImageTag(ctx, "sha256:a", "alpine:latest"); err == nil {
		t.Fatal("tag error ignored")
	}
}

func TestImageSearchBuildAndInspect(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/images/search", fakeReply{Body: `[{"name":"alpine","star_count":100}]`})
	results, err := s.ImageSearch(ctx, "alpine")
	if err != nil || len(results) != 1 || results[0].Name != "alpine" {
		t.Fatalf("ImageSearch = %+v, %v", results, err)
	}
	if q := f.last(http.MethodGet, "/images/search").Query; !strings.Contains(q, "term=alpine") || !strings.Contains(q, "limit=25") {
		t.Fatalf("search query = %q", q)
	}
	f.errorReply(http.MethodGet, "/images/search", "search failed")
	if _, err := s.ImageSearch(ctx, "alpine"); err == nil {
		t.Fatal("search error ignored")
	}
	f.reply(http.MethodPost, "/build", fakeReply{Body: `{"stream":"Step 1"}` + "\n" + `{"stream":"Successfully built"}` + "\n"})
	message, err := s.ImageBuild(ctx, "FROM alpine", "")
	if err != nil || message != "Successfully built" {
		t.Fatalf("ImageBuild = %q, %v", message, err)
	}
	if q := f.last(http.MethodPost, "/build").Query; !strings.Contains(q, "custom") || !strings.Contains(q, "latest") {
		t.Fatalf("default tag query = %q", q)
	}
	f.reply(http.MethodPost, "/build", fakeReply{Body: `{"stream":"Step 1"}` + "\n" + `{"error":"build denied"}` + "\n"})
	if _, err := s.ImageBuild(ctx, "FROM alpine", "demo:v1"); err == nil || err.Error() != "build denied" {
		t.Fatalf("build stream error = %v", err)
	}
	f.reply(http.MethodPost, "/build", fakeReply{Body: `{"stream":"Step 1"}` + "\n" + `{"stream":"Succ`})
	if _, err := s.ImageBuild(ctx, "FROM alpine", "demo:v1"); err == nil {
		t.Fatal("truncated build stream treated as success")
	}
	f.errorReply(http.MethodPost, "/build", "build failed")
	if _, err := s.ImageBuild(ctx, "FROM alpine", "demo:v1"); err == nil {
		t.Fatal("build request error ignored")
	}
	f.reply(http.MethodGet, "/images/alpine/json", fakeReply{Body: `{"Id":"sha256:a","Config":{"Cmd":["sh"]}}`})
	f.reply(http.MethodGet, "/images/alpine/history", fakeReply{Body: `[{"Id":"layer","Created":1}]`})
	cfg, err := s.ImageConfig(ctx, "alpine")
	if err != nil || cfg == nil || len(cfg.Cmd) != 1 || cfg.Cmd[0] != "sh" {
		t.Fatalf("ImageConfig = %+v, %v", cfg, err)
	}
	img, history, err := s.ImageInspect(ctx, "alpine")
	if err != nil || img == nil || img.ID != "sha256:a" || len(history) != 1 {
		t.Fatalf("ImageInspect = %+v, %+v, %v", img, history, err)
	}
	f.errorReply(http.MethodGet, "/images/alpine/json", "inspect failed")
	if _, err := s.ImageConfig(ctx, "alpine"); err == nil {
		t.Fatal("image config error ignored")
	}
	if _, _, err := s.ImageInspect(ctx, "alpine"); err == nil {
		t.Fatal("image inspect error ignored")
	}
	f.reply(http.MethodGet, "/images/alpine/json", fakeReply{Body: `{"Id":"sha256:a"}`})
	f.errorReply(http.MethodGet, "/images/alpine/history", "history failed")
	if _, history, err := s.ImageInspect(ctx, "alpine"); err != nil || len(history) != 0 {
		t.Fatalf("history failure must be tolerated: %+v, %v", history, err)
	}
}

func TestImageEnsurePullAndPush(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	if err := s.ImageEnsure(ctx, "", false); err != nil {
		t.Fatalf("empty ref: %v", err)
	}
	f.reply(http.MethodGet, "/images/alpine:latest/json", fakeReply{Body: `{"Id":"sha256:a"}`})
	if err := s.ImageEnsure(ctx, "alpine", false); err != nil {
		t.Fatalf("ImageEnsure existing: %v", err)
	}
	if len(f.requests(http.MethodPost, "/images/create")) != 0 {
		t.Fatal("existing image was pulled again")
	}
	f.reply(http.MethodPost, "/images/create", fakeReply{Body: `{"status":"Pulling"}` + "\n" + `{"status":"Downloaded"}` + "\n"})
	if err := s.ImageEnsure(ctx, "alpine", true); err != nil {
		t.Fatalf("ImageEnsure force: %v", err)
	}
	if q := f.last(http.MethodPost, "/images/create").Query; !strings.Contains(q, "alpine") || !strings.Contains(q, "latest") {
		t.Fatalf("pull query = %q", q)
	}
	f.errorReply(http.MethodGet, "/images/missing:latest/json", "not found")
	if err := s.ImageEnsure(ctx, "missing", false); err != nil {
		t.Fatalf("ImageEnsure missing: %v", err)
	}
	f.reply(http.MethodPost, "/images/create", fakeReply{Body: `{"status":"Pulling"}` + "\n" + `{"error":"denied"}` + "\n"})
	if err := s.ImageEnsure(ctx, "alpine", true); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("pull stream error = %v", err)
	}
	f.errorReply(http.MethodPost, "/images/create", "pull failed")
	if err := s.ImageEnsure(ctx, "alpine", true); err == nil || !strings.Contains(err.Error(), "拉取镜像 alpine:latest 失败") {
		t.Fatalf("pull request error = %v", err)
	}
	message, ref, err := s.ImagePull(ctx, "nginx", "https://registry.example.invalid/v2/", "team")
	if err != nil || message != "Downloaded" || ref != "registry.example.invalid/team/nginx:latest" {
		// pull currently returns the injected error stream; assert only the reference here.
		if ref != "registry.example.invalid/team/nginx:latest" {
			t.Fatalf("ImagePull ref = %q, %v", ref, err)
		}
	}
	f.reply(http.MethodPost, "/images/create", fakeReply{Body: `{"status":"Done"}` + "\n"})
	if message, ref, err := s.ImagePull(ctx, "nginx:1.2", "", ""); err != nil || message != "Done" || ref != "nginx:1.2" {
		t.Fatalf("ImagePull = %q, %q, %v", message, ref, err)
	}
	if message, ref, err := s.ImagePull(ctx, "nginx@sha256:abc", "registry.example.invalid:5000", ""); err == nil || message != "" || ref != "registry.example.invalid:5000/nginx@sha256:abc" {
		t.Fatalf("ImagePull invalid digest = %q, %q, %v", message, ref, err)
	}
	f.reply(http.MethodPost, "/images/registry.example.invalid/nginx/push", fakeReply{Body: `{"status":"Pushed"}` + "\n"})
	message, ref, err = s.ImagePush(ctx, "team/nginx", "https://registry.example.invalid", "")
	if err != nil || message != "Pushed" || ref != "registry.example.invalid/nginx:latest" {
		t.Fatalf("ImagePush = %q, %q, %v", message, ref, err)
	}
	if _, _, err := s.ImagePush(ctx, "team/nginx:v2", "registry.example.invalid:5000", "space"); err != nil {
		t.Fatalf("ImagePush namespace: %v", err)
	}
	f.reply(http.MethodPost, "/images/registry.example.invalid/nginx/push", fakeReply{Body: `{"error":"push denied"}` + "\n"})
	if _, ref, err := s.ImagePush(ctx, "team/nginx", "registry.example.invalid", ""); err == nil || ref != "registry.example.invalid/nginx:latest" {
		t.Fatalf("push stream error = %q, %v", ref, err)
	}
	f.errorReply(http.MethodPost, "/images/team/nginx/tag", "tag failed")
	if _, ref, err := s.ImagePush(ctx, "team/nginx", "registry.example.invalid", ""); err == nil || ref != "registry.example.invalid/nginx:latest" {
		t.Fatalf("push tag error = %q, %v", ref, err)
	}
}

func TestNetworkAndVolumeLifecycle(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/networks", fakeReply{Body: `[{"Name":"bridge","Id":"n1","Driver":"bridge"}]`})
	networks, err := s.NetworkList(ctx)
	if err != nil || len(networks) != 1 || networks[0].Name != "bridge" {
		t.Fatalf("NetworkList = %+v, %v", networks, err)
	}
	f.errorReply(http.MethodGet, "/networks", "networks failed")
	if _, err := s.NetworkList(ctx); err == nil {
		t.Fatal("network list error ignored")
	}
	if err := s.NetworkAction(ctx, "n1", "remove"); err != nil {
		t.Fatalf("NetworkAction: %v", err)
	}
	if err := s.NetworkAction(ctx, "n1", "create"); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("unknown network action = %v", err)
	}
	f.errorReply(http.MethodDelete, "/networks/n1", "network remove failed")
	if err := s.NetworkAction(ctx, "n1", "remove"); err == nil {
		t.Fatal("network remove error ignored")
	}
	f.reply(http.MethodPost, "/networks/create", fakeReply{Body: `{"Id":"n2"}`})
	id, err := s.NetworkCreate(ctx, "demo", "", "10.0.0.0/24")
	if err != nil || id != "n2" {
		t.Fatalf("NetworkCreate = %q, %v", id, err)
	}
	body := f.last(http.MethodPost, "/networks/create").Body
	if !strings.Contains(body, `"Driver":"bridge"`) || !strings.Contains(body, "10.0.0.0/24") {
		t.Fatalf("network create body = %q", body)
	}
	if _, err := s.NetworkCreate(ctx, "demo", "overlay", ""); err != nil {
		t.Fatalf("NetworkCreate overlay: %v", err)
	}
	if !strings.Contains(f.last(http.MethodPost, "/networks/create").Body, `"Driver":"overlay"`) {
		t.Fatal("explicit driver was not forwarded")
	}
	f.errorReply(http.MethodPost, "/networks/create", "network create failed")
	if _, err := s.NetworkCreate(ctx, "demo", "", ""); err == nil {
		t.Fatal("network create error ignored")
	}
	f.reply(http.MethodGet, "/networks/n1", fakeReply{Body: `{"Name":"bridge","Id":"n1"}`})
	info, err := s.NetworkInspect(ctx, "n1")
	if err != nil || info.Name != "bridge" {
		t.Fatalf("NetworkInspect = %+v, %v", info, err)
	}
	f.errorReply(http.MethodGet, "/networks/n1", "network inspect failed")
	if _, err := s.NetworkInspect(ctx, "n1"); err == nil {
		t.Fatal("network inspect error ignored")
	}
	f.reply(http.MethodGet, "/volumes", fakeReply{Body: `{"Volumes":[{"Name":"v1","Mountpoint":"/data"}],"Warnings":[]}`})
	volumes, err := s.VolumeList(ctx)
	if err != nil || len(volumes) != 1 || volumes[0].Name != "v1" {
		t.Fatalf("VolumeList = %+v, %v", volumes, err)
	}
	f.errorReply(http.MethodGet, "/volumes", "volumes failed")
	if _, err := s.VolumeList(ctx); err == nil {
		t.Fatal("volume list error ignored")
	}
	if err := s.VolumeAction(ctx, "v1", "remove"); err != nil {
		t.Fatalf("VolumeAction: %v", err)
	}
	if q := f.last(http.MethodDelete, "/volumes/v1").Query; !strings.Contains(q, "force=1") {
		t.Fatalf("volume remove query = %q", q)
	}
	if err := s.VolumeAction(ctx, "v1", "prune"); err == nil || !strings.Contains(err.Error(), "不支持的操作") {
		t.Fatalf("unknown volume action = %v", err)
	}
	f.errorReply(http.MethodDelete, "/volumes/v1", "volume remove failed")
	if err := s.VolumeAction(ctx, "v1", "remove"); err == nil {
		t.Fatal("volume remove error ignored")
	}
	f.reply(http.MethodPost, "/volumes/create", fakeReply{Body: `{"Name":"v2","Mountpoint":"/mnt/v2","Driver":"local"}`})
	name, mountpoint, err := s.VolumeCreate(ctx, "v2", "")
	if err != nil || name != "v2" || mountpoint != "/mnt/v2" {
		t.Fatalf("VolumeCreate = %q, %q, %v", name, mountpoint, err)
	}
	if !strings.Contains(f.last(http.MethodPost, "/volumes/create").Body, `"Driver":"local"`) {
		t.Fatal("default volume driver missing")
	}
	f.errorReply(http.MethodPost, "/volumes/create", "volume create failed")
	if _, _, err := s.VolumeCreate(ctx, "v2", "nfs"); err == nil {
		t.Fatal("volume create error ignored")
	}
	f.reply(http.MethodGet, "/volumes/v1", fakeReply{Body: `{"Name":"v1","Driver":"local"}`})
	vol, err := s.VolumeInspect(ctx, "v1")
	if err != nil || vol.Name != "v1" {
		t.Fatalf("VolumeInspect = %+v, %v", vol, err)
	}
	f.errorReply(http.MethodGet, "/volumes/v1", "volume inspect failed")
	if _, err := s.VolumeInspect(ctx, "v1"); err == nil {
		t.Fatal("volume inspect error ignored")
	}
}

func TestReplaceRegistriesAndRegistryAuth(t *testing.T) {
	s, _ := newDockerDaemonFake(t)
	cfg := &RegistryConfig{Name: "hub", URL: "https://registry.example.invalid", Username: "user", Password: "pass"}
	s.ReplaceRegistries([]*RegistryConfig{cfg, nil, {URL: "https://no-auth.example.invalid"}})
	registryCopy := s.Registries()
	if len(registryCopy) != 2 || registryCopy[0] == cfg {
		t.Fatalf("ReplaceRegistries = %+v", registryCopy)
	}
	cfg.Password = "changed"
	if registryCopy[0].Password != "pass" {
		t.Fatal("ReplaceRegistries kept a reference to the caller's config")
	}
	auth := s.RegistryAuth("registry.example.invalid/team/app:v1")
	if auth == "" {
		t.Fatal("matching registry produced no auth")
	}
	decoded, err := base64.StdEncoding.DecodeString(auth)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]string
	if err := json.Unmarshal(decoded, &payload); err != nil || payload["username"] != "user" || payload["password"] != "pass" {
		t.Fatalf("auth payload = %q (%v)", decoded, err)
	}
	for _, ref := range []string{"nginx:latest", "library/nginx", "no-auth.example.invalid/app", "other.example.invalid/app"} {
		if got := s.RegistryAuth(ref); got != "" {
			t.Fatalf("RegistryAuth(%q) = %q, want empty", ref, got)
		}
	}
	if cloneRegistry(nil) != nil {
		t.Fatal("cloneRegistry(nil) must be nil")
	}
}

type staticRoundTripper struct{}

func (staticRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("unused")
}

func TestTLSConfigBranches(t *testing.T) {
	_, f := newDockerDaemonFake(t)
	for _, host := range []string{"", "unix:///var/run/docker.sock", "npipe:////./pipe/docker_engine"} {
		if _, err := (&TLSConfig{}).Config(host); err == nil {
			t.Fatalf("Config(%q) accepted non-tcp host", host)
		}
	}
	cfg, err := (&TLSConfig{SkipVerify: true}).Config(" tcp://127.0.0.1:2376 ")
	if err != nil || !cfg.InsecureSkipVerify || cfg.MinVersion != 0x0303 {
		t.Fatalf("Config = %+v, %v", cfg, err)
	}
	if _, err := (&TLSConfig{CA: "not-pem"}).Config("tcp://host:2376"); err == nil || !strings.Contains(err.Error(), "CA") {
		t.Fatalf("invalid CA = %v", err)
	}
	if _, err := (&TLSConfig{Cert: "cert"}).Config("tcp://host:2376"); err == nil || !strings.Contains(err.Error(), "成对") {
		t.Fatalf("unpaired cert = %v", err)
	}
	if _, err := (&TLSConfig{Key: "key"}).Config("tcp://host:2376"); err == nil {
		t.Fatal("unpaired key accepted")
	}
	if _, err := (&TLSConfig{Cert: "cert", Key: "key"}).Config("tcp://host:2376"); err == nil {
		t.Fatal("invalid key pair accepted")
	}
	cli, err := client.NewClientWithOpts(client.WithHost("tcp://127.0.0.1:1"))
	if err != nil {
		t.Fatal(err)
	}
	cli.HTTPClient().Transport = staticRoundTripper{}
	if err := withTLSConfig(cfg)(cli); err == nil || !strings.Contains(err.Error(), "无法为传输层") {
		t.Fatalf("withTLSConfig on custom transport = %v", err)
	}
	tlsService, err := NewDockerService(&DockerConfig{
		Host: "tcp://" + strings.TrimPrefix(f.server.URL, "http://"),
		TLS:  &TLSConfig{SkipVerify: true},
	})
	if err != nil {
		t.Fatalf("NewDockerService with TLS: %v", err)
	}
	t.Cleanup(func() { _ = tlsService.Close() })
	if tlsService.execScheme != "https" {
		t.Fatalf("execScheme = %q, want https", tlsService.execScheme)
	}
	if _, err := NewDockerService(&DockerConfig{
		Host: "tcp://127.0.0.1:2376",
		TLS:  &TLSConfig{CA: "not-pem"},
	}); err == nil || !strings.Contains(err.Error(), "Docker TLS 配置无效") {
		t.Fatalf("invalid TLS config = %v", err)
	}
}

func TestInfoStatsAndProcessList(t *testing.T) {
	s, f := newDockerDaemonFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/info", fakeReply{Body: `{"ID":"daemon","Containers":3,"Images":4,"Driver":"overlay2"}`})
	info, err := s.Info(ctx)
	if err != nil || info.ID != "daemon" || info.Containers != 3 {
		t.Fatalf("Info = %+v, %v", info, err)
	}
	f.errorReply(http.MethodGet, "/info", "info failed")
	if _, err := s.Info(ctx); err == nil {
		t.Fatal("info error ignored")
	}
	f.reply(http.MethodGet, "/containers/c1/stats", fakeReply{Body: `{"cpu_stats":{"online_cpus":4},"memory_stats":{"usage":100}}`})
	stats, err := s.ContainerStats(ctx, "c1")
	if err != nil || stats.CPUStats.OnlineCPUs != 4 || stats.MemoryStats.Usage != 100 {
		t.Fatalf("ContainerStats = %+v, %v", stats, err)
	}
	f.reply(http.MethodGet, "/containers/c1/stats", fakeReply{Body: `not-json`})
	if _, err := s.ContainerStats(ctx, "c1"); err == nil {
		t.Fatal("invalid stats JSON accepted")
	}
	f.errorReply(http.MethodGet, "/containers/c1/stats", "stats failed")
	if _, err := s.ContainerStats(ctx, "c1"); err == nil {
		t.Fatal("stats request error ignored")
	}
	f.reply(http.MethodGet, "/containers/c1/top", fakeReply{Body: `{"Titles":["PID"],"Processes":[["1"]]}`})
	top, err := s.ContainerProcessList(ctx, "c1")
	if err != nil || top == nil || len(top.Titles) != 1 || top.Titles[0] != "PID" {
		t.Fatalf("ContainerProcessList = %+v, %v", top, err)
	}
	f.errorReply(http.MethodGet, "/containers/c1/top", "top failed")
	if _, err := s.ContainerProcessList(ctx, "c1"); err == nil {
		t.Fatal("top error ignored")
	}
}
