package docker

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"isrvd/server/config"
)

func TestImageServiceMethods(t *testing.T) {
	s, f := newEngineFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/images/json", `[{"Id":"sha256:abcdefghijklmnop","RepoTags":["alpine:3"],"Size":42,"Created":100},{"Id":"sha256:untagged"}]`)
	images, err := s.ImageList(ctx, false)
	if err != nil || len(images) != 1 || images[0].RepoTags[0] != "alpine:3" || len(images[0].ShortID) > 12 {
		t.Fatalf("ImageList = %+v, %v", images, err)
	}
	if all, err := s.ImageList(ctx, true); err != nil || len(all) != 2 {
		t.Fatalf("ImageList(all) = %+v, %v", all, err)
	}
	f.errorReply(http.MethodGet, "/images/json", "images failed")
	if _, err := s.ImageList(ctx, true); err == nil || !strings.Contains(err.Error(), "获取镜像列表失败") {
		t.Fatalf("ImageList error = %v", err)
	}
	f.clearError(http.MethodGet, "/images/json")
	for _, tt := range []struct {
		req  ActionRequest
		want string
	}{
		{ActionRequest{}, "镜像ID不能为空"},
		{ActionRequest{ID: "alpine:3"}, "操作类型不能为空"},
	} {
		if err := s.ImageAction(ctx, tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("ImageAction(%+v) = %v", tt.req, err)
		}
	}
	f.reply(http.MethodDelete, "/images/alpine:3", `[{"Deleted":"sha256:abcdefghijklmnop"}]`)
	f.errorReply(http.MethodDelete, "/images/alpine:3", "action failed")
	if err := s.ImageAction(ctx, ActionRequest{ID: "alpine:3", Action: "remove"}); err == nil || !strings.Contains(err.Error(), "镜像操作 remove 失败") {
		t.Fatalf("ImageAction error = %v", err)
	}
	f.clearError(http.MethodDelete, "/images/alpine:3")
	if err := s.ImageAction(ctx, ActionRequest{ID: "alpine:3", Action: "remove"}); err != nil {
		t.Fatalf("ImageAction: %v", err)
	}
	for _, req := range []ImageTagRequest{{}, {ID: "alpine:3"}} {
		if err := s.ImageTag(ctx, req); err == nil {
			t.Fatal("incomplete tag accepted")
		}
	}
	if err := s.ImageTag(ctx, ImageTagRequest{ID: "alpine:3", RepoTag: "my/alpine:latest"}); err != nil {
		t.Fatalf("ImageTag: %v", err)
	}
	f.errorReply(http.MethodPost, "/images/alpine:3/tag", "tag failed")
	if err := s.ImageTag(ctx, ImageTagRequest{ID: "alpine:3", RepoTag: "my/alpine:latest"}); err == nil || !strings.Contains(err.Error(), "镜像打标签失败") {
		t.Fatalf("ImageTag error = %v", err)
	}
	f.clearError(http.MethodPost, "/images/alpine:3/tag")
	if _, err := s.ImageSearch(ctx, ""); err == nil {
		t.Fatal("empty search term accepted")
	}
	f.reply(http.MethodGet, "/images/search", `[{"name":"alpine","description":"tiny","is_official":true,"star_count":100}]`)
	results, err := s.ImageSearch(ctx, "alpine")
	if err != nil || len(results) != 1 || !results[0].IsOfficial || results[0].StarCount != 100 {
		t.Fatalf("ImageSearch = %+v, %v", results, err)
	}
	f.errorReply(http.MethodGet, "/images/search", "search failed")
	if _, err := s.ImageSearch(ctx, "alpine"); err == nil || !strings.Contains(err.Error(), "搜索镜像失败") {
		t.Fatalf("ImageSearch error = %v", err)
	}
	f.clearError(http.MethodGet, "/images/search")
	for _, req := range []ImageBuildRequest{{}, {Tag: "demo:1"}} {
		if _, err := s.ImageBuild(ctx, req); err == nil {
			t.Fatal("incomplete build accepted")
		}
	}
	f.reply(http.MethodPost, "/build", `{"stream":"Successfully built"}`+"\n")
	defaulted, err := s.ImageBuild(ctx, ImageBuildRequest{Dockerfile: "FROM alpine"})
	if err != nil || defaulted["tag"] != "custom:latest" {
		t.Fatalf("ImageBuild default tag = %+v, %v", defaulted, err)
	}
	built, err := s.ImageBuild(ctx, ImageBuildRequest{Tag: "demo:1", Dockerfile: "FROM alpine"})
	if err != nil || built["tag"] != "demo:1" || built["message"] == "" {
		t.Fatalf("ImageBuild = %+v, %v", built, err)
	}
	f.errorReply(http.MethodPost, "/build", "build failed")
	if _, err := s.ImageBuild(ctx, ImageBuildRequest{Tag: "demo:1", Dockerfile: "FROM alpine"}); err == nil || !strings.Contains(err.Error(), "构建镜像失败") {
		t.Fatalf("ImageBuild error = %v", err)
	}
	f.clearError(http.MethodPost, "/build")
	f.reply(http.MethodPost, "/images/prune", `{"ImagesDeleted":[{"Untagged":"alpine:3","Deleted":"sha256:a"}],"SpaceReclaimed":42}`)
	report, err := s.ImagePrune(ctx, ImagePruneRequest{All: true, Until: "24h"})
	if err != nil || report == nil || report.SpaceReclaimed != 42 || len(report.ImagesDeleted) != 1 {
		t.Fatalf("ImagePrune = %+v, %v", report, err)
	}
	f.errorReply(http.MethodPost, "/images/prune", "prune failed")
	if _, err := s.ImagePrune(ctx, ImagePruneRequest{}); err == nil || !strings.Contains(err.Error(), "清理镜像失败") {
		t.Fatalf("ImagePrune error = %v", err)
	}
	f.clearError(http.MethodPost, "/images/prune")
	if _, err := s.ImageInspect(ctx, ""); err == nil {
		t.Fatal("empty inspect id accepted")
	}
	f.reply(http.MethodGet, "/images/alpine:3/json", `{"Id":"sha256:abcdefghijklmnop","RepoTags":["alpine:3"],"Config":{"Cmd":["sh"],"Env":["A=1"],"WorkingDir":"/app","Labels":{"a":"b"},"ExposedPorts":{"80/tcp":{}}},"RootFS":{"Type":"layers","Layers":["sha256:l1","sha256:l2"]}}`)
	f.reply(http.MethodGet, "/images/alpine:3/history", `[{"Created":1,"CreatedBy":"/bin/sh -c #(nop) CMD [\"sh\"]","Size":0},{"Created":2,"CreatedBy":"/bin/sh -c echo hi","Size":10}]`)
	detail, err := s.ImageInspect(ctx, "alpine:3")
	if err != nil || detail == nil || detail.Layers != 2 || len(detail.LayerDetails) != 2 || detail.Cmd[0] != "sh" || len(detail.ExposedPorts) != 1 {
		t.Fatalf("ImageInspect = %+v, %v", detail, err)
	}
	if imageDetail(nil, nil) != nil || imageLayerDetails(nil, nil) != nil {
		t.Fatal("nil image produced a detail")
	}
	f.errorReply(http.MethodGet, "/images/alpine:3/json", "inspect failed")
	if _, err := s.ImageInspect(ctx, "alpine:3"); err == nil || !strings.Contains(err.Error(), "获取镜像详情失败") {
		t.Fatalf("ImageInspect error = %v", err)
	}
	f.clearError(http.MethodGet, "/images/alpine:3/json")
}

func TestNetworkAndVolumeServiceMethods(t *testing.T) {
	s, f := newEngineFake(t)
	ctx := context.Background()
	f.reply(http.MethodGet, "/networks", `[{"Id":"n1","Name":"bridge","Driver":"bridge","Scope":"local","IPAM":{"Config":[{"Subnet":"172.17.0.0/16"}]}}]`)
	networks, err := s.NetworkList(ctx)
	if err != nil || len(networks) != 1 || networks[0].Subnet != "172.17.0.0/16" {
		t.Fatalf("NetworkList = %+v, %v", networks, err)
	}
	f.errorReply(http.MethodGet, "/networks", "networks failed")
	if _, err := s.NetworkList(ctx); err == nil || !strings.Contains(err.Error(), "获取网络列表失败") {
		t.Fatalf("NetworkList error = %v", err)
	}
	f.clearError(http.MethodGet, "/networks")
	for _, req := range []ActionRequest{{}, {ID: "n1"}} {
		if err := s.NetworkAction(ctx, req); err == nil {
			t.Fatal("incomplete network action accepted")
		}
	}
	f.errorReply(http.MethodDelete, "/networks/n1", "action failed")
	if err := s.NetworkAction(ctx, ActionRequest{ID: "n1", Action: "remove"}); err == nil || !strings.Contains(err.Error(), "网络操作 remove 失败") {
		t.Fatalf("NetworkAction error = %v", err)
	}
	f.clearError(http.MethodDelete, "/networks/n1")
	if err := s.NetworkAction(ctx, ActionRequest{ID: "n1", Action: "remove"}); err != nil {
		t.Fatalf("NetworkAction: %v", err)
	}
	f.reply(http.MethodPost, "/networks/create", `{"Id":"n2"}`)
	created, err := s.NetworkCreate(ctx, NetworkSpec{Name: "demo", Driver: "bridge", Subnet: "10.0.0.0/24"})
	if err != nil || created["name"] != "demo" || created["id"] != "n2" {
		t.Fatalf("NetworkCreate = %+v, %v", created, err)
	}
	f.errorReply(http.MethodPost, "/networks/create", "create failed")
	if _, err := s.NetworkCreate(ctx, NetworkSpec{Name: "demo"}); err == nil {
		t.Fatal("NetworkCreate error ignored")
	}
	f.clearError(http.MethodPost, "/networks/create")
	if _, err := s.NetworkInspect(ctx, ""); err == nil {
		t.Fatal("empty network ID accepted")
	}
	f.reply(http.MethodGet, "/networks/n1", `{"Id":"n1","Name":"bridge","Driver":"bridge","Scope":"local","Internal":true,"EnableIPv6":true,"IPAM":{"Config":[{"Subnet":"172.17.0.0/16","Gateway":"172.17.0.1"}]},"Containers":{"c1":{"Name":"/demo","IPv4Address":"172.17.0.2"},"c2":{"Name":""}}}`)
	detail, err := s.NetworkInspect(ctx, "n1")
	if err != nil || detail == nil || detail.Subnet != "172.17.0.0/16" || detail.Gateway != "172.17.0.1" || len(detail.Containers) != 2 || !detail.Internal {
		t.Fatalf("NetworkInspect = %+v, %v", detail, err)
	}
	f.errorReply(http.MethodGet, "/networks/n1", "inspect failed")
	if _, err := s.NetworkInspect(ctx, "n1"); err == nil || !strings.Contains(err.Error(), "获取网络详情失败") {
		t.Fatalf("NetworkInspect error = %v", err)
	}
	f.clearError(http.MethodGet, "/networks/n1")
	f.reply(http.MethodGet, "/volumes", `{"Volumes":[null,{"Name":"v1","Driver":"local","Mountpoint":"/var/lib/docker/volumes/v1"}],"Warnings":[]}`)
	volumes, err := s.VolumeList(ctx)
	if err != nil || len(volumes) != 1 || volumes[0].Name != "v1" {
		t.Fatalf("VolumeList = %+v, %v", volumes, err)
	}
	f.errorReply(http.MethodGet, "/volumes", "volumes failed")
	if _, err := s.VolumeList(ctx); err == nil || !strings.Contains(err.Error(), "获取数据卷列表失败") {
		t.Fatalf("VolumeList error = %v", err)
	}
	f.clearError(http.MethodGet, "/volumes")
	for _, req := range []ActionRequest{{}, {ID: "v1"}} {
		if err := s.VolumeAction(ctx, req); err == nil {
			t.Fatal("incomplete volume action accepted")
		}
	}
	f.errorReply(http.MethodDelete, "/volumes/v1", "action failed")
	if err := s.VolumeAction(ctx, ActionRequest{ID: "v1", Action: "remove"}); err == nil || !strings.Contains(err.Error(), "数据卷操作 remove 失败") {
		t.Fatalf("VolumeAction error = %v", err)
	}
	f.clearError(http.MethodDelete, "/volumes/v1")
	if err := s.VolumeAction(ctx, ActionRequest{ID: "v1", Action: "remove"}); err != nil {
		t.Fatalf("VolumeAction: %v", err)
	}
	f.reply(http.MethodPost, "/volumes/create", `{"Name":"v2","Mountpoint":"/mnt/v2","Driver":"local"}`)
	if out, err := s.VolumeCreate(ctx, VolumeSpec{Name: "v2"}); err != nil || out["mountpoint"] != "/mnt/v2" {
		t.Fatalf("VolumeCreate = %+v, %v", out, err)
	}
	f.errorReply(http.MethodPost, "/volumes/create", "create failed")
	if _, err := s.VolumeCreate(ctx, VolumeSpec{Name: "v2"}); err == nil {
		t.Fatal("VolumeCreate error ignored")
	}
	f.clearError(http.MethodPost, "/volumes/create")
	if _, err := s.VolumeInspect(ctx, ""); err == nil {
		t.Fatal("empty volume name accepted")
	}
	f.reply(http.MethodGet, "/volumes/v1", `{"Name":"v1","Driver":"local","Mountpoint":"/mnt/v1","Scope":"local","UsageData":{"Size":100,"RefCount":1}}`)
	f.reply(http.MethodGet, "/containers/json", `[{"Id":"c1","Names":["/demo"],"Mounts":[{"Type":"volume","Name":"v1","Destination":"/data","RW":false}]}]`)
	volumeDetail, err := s.VolumeInspect(ctx, "v1")
	if err != nil || volumeDetail == nil || volumeDetail.Size != 100 || volumeDetail.RefCount != 1 || len(volumeDetail.UsedBy) != 1 || !volumeDetail.UsedBy[0].ReadOnly {
		t.Fatalf("VolumeInspect = %+v, %v", volumeDetail, err)
	}
	f.reply(http.MethodGet, "/volumes/v1", `{"Name":"v1"}`)
	if plain, err := s.VolumeInspect(ctx, "v1"); err != nil || plain.Size != -1 || plain.RefCount != -1 {
		t.Fatalf("VolumeInspect without usage = %+v, %v", plain, err)
	}
	f.errorReply(http.MethodGet, "/volumes/v1", "inspect failed")
	if _, err := s.VolumeInspect(ctx, "v1"); err == nil || !strings.Contains(err.Error(), "获取卷详情失败") {
		t.Fatalf("VolumeInspect error = %v", err)
	}
	f.clearError(http.MethodGet, "/volumes/v1")
}

func TestRegistryServiceMethods(t *testing.T) {
	initDockerConfig(t)
	s, f := newEngineFake(t)
	ctx := context.Background()
	if got := s.RegistryList(); len(got) != 0 {
		t.Fatalf("initial registries = %+v", got)
	}
	for _, req := range []RegistryUpsertRequest{{}, {Name: "hub"}, {URL: "https://hub.example.invalid"}} {
		if err := s.RegistryCreate(context.Background(), req); err == nil {
			t.Fatal("incomplete registry create accepted")
		}
	}
	if err := s.RegistryCreate(context.Background(), RegistryUpsertRequest{Name: "hub", URL: "https://hub.example.invalid", Username: "u", Password: "p", Description: "d"}); err != nil {
		t.Fatalf("RegistryCreate: %v", err)
	}
	if len(s.RegistryList()) != 1 || s.RegistryList()[0].Description != "d" || config.Current().Docker.Registries[0].Password != "p" {
		t.Fatalf("registry after create = %+v", s.RegistryList())
	}
	if err := s.RegistryCreate(context.Background(), RegistryUpsertRequest{Name: "dup", URL: "https://hub.example.invalid"}); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("duplicate registry = %v", err)
	}
	if err := s.RegistryUpdate(context.Background(), "", RegistryUpsertRequest{}); err == nil {
		t.Fatal("empty original URL accepted")
	}
	if err := s.RegistryUpdate(context.Background(), "https://hub.example.invalid", RegistryUpsertRequest{}); err == nil {
		t.Fatal("incomplete update accepted")
	}
	if err := s.RegistryUpdate(context.Background(), "https://missing.example.invalid", RegistryUpsertRequest{Name: "x", URL: "https://x.example.invalid"}); err == nil || !strings.Contains(err.Error(), "仓库不存在") {
		t.Fatalf("missing registry update = %v", err)
	}
	if err := s.RegistryUpdate(context.Background(), "https://hub.example.invalid", RegistryUpsertRequest{Name: "renamed", URL: "https://hub.example.invalid", Description: "updated"}); err != nil {
		t.Fatalf("RegistryUpdate: %v", err)
	}
	if got := s.RegistryList()[0]; got.Name != "renamed" || got.Description != "updated" || config.Current().Docker.Registries[0].Password != "p" {
		t.Fatalf("registry after update = %+v", got)
	}
	if err := s.RegistryDelete(context.Background(), ""); err == nil {
		t.Fatal("empty delete URL accepted")
	}
	if err := s.RegistryDelete(context.Background(), "https://missing.example.invalid"); err == nil || !strings.Contains(err.Error(), "仓库不存在") {
		t.Fatalf("missing registry delete = %v", err)
	}
	if err := s.RegistryDelete(context.Background(), "https://hub.example.invalid"); err != nil {
		t.Fatalf("RegistryDelete: %v", err)
	}
	if len(s.RegistryList()) != 0 {
		t.Fatal("registry was not removed")
	}
	if idx := registryIndex([]*config.DockerRegistry{nil, {URL: "https://x.example.invalid"}}, "https://x.example.invalid"); idx != 1 {
		t.Fatalf("registryIndex = %d", idx)
	}
	f.reply(http.MethodPost, "/images/registry.example.invalid/nginx/push", `{"status":"Pushed"}`+"\n")
	if out, err := s.ImagePush(ctx, ImagePushRequest{Image: "nginx", RegistryURL: "https://registry.example.invalid"}); err != nil || out["image"] != "nginx" {
		t.Fatalf("ImagePush = %+v, %v", out, err)
	}
	f.reply(http.MethodPost, "/images/create", `{"status":"Pulled"}`+"\n")
	if out, err := s.ImagePull(ctx, ImagePullRequest{Image: "alpine"}); err != nil || out["image"] == "" {
		t.Fatalf("ImagePull = %+v, %v", out, err)
	}
	f.errorReply(http.MethodPost, "/images/registry.example.invalid/nginx/push", "push failed")
	if _, err := s.ImagePush(ctx, ImagePushRequest{Image: "nginx", RegistryURL: "https://registry.example.invalid"}); err == nil {
		t.Fatal("push error ignored")
	}
	f.clearError(http.MethodPost, "/images/registry.example.invalid/nginx/push")
	f.errorReply(http.MethodPost, "/images/create", "pull failed")
	if _, err := s.ImagePull(ctx, ImagePullRequest{Image: "alpine"}); err == nil {
		t.Fatal("pull error ignored")
	}
}
