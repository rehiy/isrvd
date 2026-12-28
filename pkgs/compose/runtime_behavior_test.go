package compose

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/api/types/swarm"
)

func TestProjectNameAndPersistenceHelpers(t *testing.T) {
	for _, name := range []string{"", "../escape", "a/b", " name", "-bad", "中文"} {
		if err := ProjectNameValidate(name); err == nil {
			t.Fatalf("ProjectNameValidate(%q) accepted", name)
		}
	}
	for _, name := range []string{"a", "demo-1.2_test"} {
		if err := ProjectNameValidate(name); err != nil {
			t.Fatalf("valid name %q rejected: %v", name, err)
		}
	}
	if err := ProjectSave("content", ""); err == nil {
		t.Fatal("empty install dir accepted")
	}
	dir := t.TempDir()
	if err := ProjectSave("name: demo\n", filepath.Join(dir, "project")); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "project", ComposeFileName))
	if err != nil || string(content) != "name: demo\n" {
		t.Fatalf("ProjectSave = %q, %v", content, err)
	}
	if err := ProjectSave("x", filepath.Join(dir, "project", ComposeFileName)); err == nil {
		t.Fatal("compose.yml path accepted as a directory")
	}
	if _, err := ProjectLoad(context.Background(), "", "demo"); err == nil {
		t.Fatal("empty working dir accepted")
	}
	project, err := ProjectLoad(context.Background(), filepath.Join(dir, "project"), "")
	if err != nil || project == nil || project.Name == "" {
		t.Fatalf("ProjectLoad = %+v, %v", project, err)
	}
	if _, err := ProjectLoad(context.Background(), filepath.Join(dir, "missing"), "demo"); err == nil {
		t.Fatal("missing compose.yml accepted")
	}
}

func TestServiceImageUpdateAndEnvResolution(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	content := "name: demo\nservices:\n  web:\n    image: nginx:1\n    env_file:\n      - .env\n  db:\n    image: postgres:16\n"
	if _, err := ServiceImageUpdate(ctx, "demo", "", "web", "nginx:2", dir); err == nil {
		t.Fatal("empty content accepted")
	}
	if _, err := ServiceImageUpdate(ctx, "demo", content, "web", "nginx:2", ""); err == nil {
		t.Fatal("empty working dir accepted")
	}
	if err := EnvSave(dir, "KEY=value\n"); err != nil {
		t.Fatal(err)
	}
	updated, err := ServiceImageUpdate(ctx, "demo", content, "web", "nginx:2", dir)
	if err != nil || !strings.Contains(updated, "nginx:2") || !strings.Contains(updated, "postgres:16") {
		t.Fatalf("ServiceImageUpdate = %q, %v", updated, err)
	}
	if _, err := ServiceImageUpdate(ctx, "demo", content, "missing", "x", dir); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("unknown service = %v", err)
	}
	if _, err := ServiceImageUpdate(ctx, "demo", "name: demo\n", "web", "x", dir); err == nil || !strings.Contains(err.Error(), "没有定义服务") {
		t.Fatalf("no services = %v", err)
	}
	loaded, err := ProjectLoadContent(ctx, content, dir, "demo", nil)
	if err != nil || loaded == nil {
		t.Fatalf("ProjectLoadContent = %+v, %v", loaded, err)
	}
	env := "KEY=staged\n"
	withEnv, err := ProjectLoadContent(ctx, content, dir, "demo", &env)
	if err != nil || withEnv == nil {
		t.Fatalf("ProjectLoadContent with env = %+v, %v", withEnv, err)
	}
	web := withEnv.Services["web"]
	if got := web.Environment["KEY"]; got == nil || *got != "staged" {
		t.Fatalf("staged env value = %+v", web.Environment)
	}
	for _, file := range web.EnvFiles {
		if filepath.Clean(file.Path) != filepath.Join(dir, EnvFileName) {
			t.Fatalf("env file path was not restored: %q", file.Path)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := resolveProjectEnv(cancelled, loaded, env); err == nil {
		t.Fatal("canceled env resolution accepted")
	}
	if replaceProjectEnvPath(loaded, "missing", "other") {
		t.Fatal("missing env path was replaced")
	}
}

func TestExtractInitArchiveAndCleanup(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entry, err := zw.Create("extra/hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	cleanup, err := ExtractInitArchive(context.Background(), dir, bytes.NewReader(buf.Bytes()), InitArchiveMaxBytes)
	if err != nil || cleanup == nil {
		t.Fatalf("ExtractInitArchive err = %v, cleanup nil = %t", err, cleanup == nil)
	}
	data, err := os.ReadFile(filepath.Join(dir, "extra", "hello.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("extracted content = %q, %v", data, err)
	}
	if err := cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "extra")); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not remove files: %v", err)
	}
	if _, err := ExtractInitArchive(context.Background(), dir, bytes.NewReader(buf.Bytes()), 4); err == nil || !strings.Contains(err.Error(), "超过限制") {
		t.Fatalf("size limit = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ExtractInitArchive(cancelled, dir, bytes.NewReader(buf.Bytes()), InitArchiveMaxBytes); err == nil {
		t.Fatal("canceled extraction accepted")
	}
}

func TestProjectFromSwarmInspectBranches(t *testing.T) {
	if _, err := ProjectFromSwarmInspect(swarm.Service{}, ""); err == nil || !strings.Contains(err.Error(), "数据不完整") {
		t.Fatalf("incomplete service = %v", err)
	}
	base := swarm.Service{
		ID: "svc-id",
		Spec: swarm.ServiceSpec{
			Annotations: swarm.Annotations{Name: "demo", Labels: map[string]string{"app": "demo"}},
			TaskTemplate: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{
				Image: "nginx:1", Env: []string{"A=1"}, Command: []string{"/entry"}, Args: []string{"-g"},
				Dir: "/app", User: "1000", Hostname: "web", Hosts: []string{" 1.2.3.4  host1 ", "bad-line", ""},
				Labels: map[string]string{"com.example": "value"}, ReadOnly: true, StopSignal: "SIGTERM",
				Sysctls: map[string]string{"net.core.somaxconn": "1024"}, CapabilityAdd: []string{"NET_ADMIN"},
				Groups: []string{"staff"}, TTY: true, OpenStdin: true,
			}},
		},
		Endpoint: swarm.Endpoint{Ports: []swarm.PortConfig{{TargetPort: 80, PublishedPort: 8080, Protocol: swarm.PortConfigProtocolTCP, PublishMode: swarm.PortConfigPublishModeIngress}}},
	}
	if got := swarmExtraHostsToMap(nil); got != nil {
		t.Fatalf("empty hosts = %+v", got)
	}
	if got := swarmExtraHostsToMap([]string{"bad"}); got != nil {
		t.Fatalf("invalid hosts = %+v", got)
	}
	if got := swarmExtraHostsToMap([]string{"1.2.3.4 host1"}); got["host1"][0] != "1.2.3.4" {
		t.Fatalf("hosts = %+v", got)
	}
	if swarmUpdateConfigToCompose(nil) != nil {
		t.Fatal("nil update config produced a value")
	}
	parallelism := uint64(2)
	if got := swarmUpdateConfigToCompose(&swarm.UpdateConfig{Parallelism: parallelism, Delay: time.Second, Order: "start-first"}); got == nil || *got.Parallelism != 2 || got.Order != "start-first" {
		t.Fatalf("update config = %+v", got)
	}
	dir := t.TempDir()
	svc := base
	svc.Spec.TaskTemplate.ContainerSpec.Mounts = []mount.Mount{{Type: mount.TypeBind, Source: filepath.Join(dir, "data"), Target: "/data"}}
	svc.UpdateStatus = &swarm.UpdateStatus{State: swarm.UpdateStateCompleted}
	project, err := ProjectFromSwarmInspect(svc, dir)
	if err != nil || project == nil {
		t.Fatalf("ProjectFromSwarmInspect = %+v, %v", project, err)
	}
	composeSvc := project.Services["demo"]
	if composeSvc.Image != "nginx:1" || composeSvc.WorkingDir != "/app" || !composeSvc.ReadOnly || !composeSvc.Tty || composeSvc.ExtraHosts["host1"][0] != "1.2.3.4" {
		t.Fatalf("service conversion = %+v", composeSvc)
	}
	if len(composeSvc.Volumes) != 1 || !strings.Contains(composeSvc.Volumes[0].Source, "data") {
		t.Fatalf("volumes = %+v", composeSvc.Volumes)
	}
	if _, err := ProjectToYAML(project); err != nil {
		t.Fatalf("ProjectToYAML: %v", err)
	}
	withSecrets := base
	withSecrets.Spec.TaskTemplate.ContainerSpec.Secrets = []*swarm.SecretReference{{}}
	if _, err := ProjectFromSwarmInspect(withSecrets, ""); err == nil || !strings.Contains(err.Error(), "secrets") {
		t.Fatalf("secrets = %v", err)
	}
	withConfigs := base
	withConfigs.Spec.TaskTemplate.ContainerSpec.Configs = []*swarm.ConfigReference{{}}
	if _, err := ProjectFromSwarmInspect(withConfigs, ""); err == nil {
		t.Fatal("configs accepted")
	}
	base.Spec.TaskTemplate.ContainerSpec.Mounts = nil
	base.Spec.TaskTemplate.ContainerSpec.Secrets = nil
	base.Spec.TaskTemplate.ContainerSpec.Configs = nil
	unnamed := base
	unnamed.Spec.Name = ""
	if fromID, err := ProjectFromSwarmInspect(unnamed, ""); err != nil || fromID.Services["svc-id"].Image != "nginx:1" {
		t.Fatalf("fallback name = %+v, %v", fromID, err)
	}
}

func TestProjectEnvRestore(t *testing.T) {
	v := func(s string) *string { return &s }
	project := &types.Project{Services: types.Services{
		"web":     {Name: "web", Environment: types.MappingWithEquals{"A": v("1"), "C": v("3"), "B": v("keep")}},
		"partial": {Name: "partial", Environment: types.MappingWithEquals{"A": v("1")}},
		"over":    {Name: "over", Environment: types.MappingWithEquals{"A": v("x"), "C": v("3")}},
		"multi":   {Name: "multi", Environment: types.MappingWithEquals{"A": v("1"), "C": v("3"), "D": v("4")}, EnvFiles: []types.EnvFile{{Path: "extra.env"}}},
	}}
	ProjectEnvRestore(project, "A=1\nC=3\n")
	web := project.Services["web"]
	if len(web.EnvFiles) != 1 || web.EnvFiles[0].Path != ".env" || len(web.Environment) != 1 || web.Environment["B"] == nil {
		t.Fatalf("web = %+v", web)
	}
	if p := project.Services["partial"]; len(p.EnvFiles) != 0 || p.Environment["A"] == nil {
		t.Fatalf("partial file must not be attributed: %+v", p)
	}
	over := project.Services["over"]
	if len(over.EnvFiles) != 1 || over.Environment["A"] == nil || *over.Environment["A"] != "x" || over.Environment["C"] != nil {
		t.Fatalf("override = %+v", over)
	}
	multi := project.Services["multi"]
	if len(multi.EnvFiles) != 1 || multi.EnvFiles[0].Path != "extra.env" || len(multi.Environment) != 3 {
		t.Fatalf("existing env_file changed: %+v", multi)
	}
	ProjectEnvRestore(project, "A=1\nC=3\n")
	if len(project.Services["web"].EnvFiles) != 1 {
		t.Fatal("env_file duplicated")
	}
}

func TestProjectEnvRestoreRoundTrip(t *testing.T) {
	v := func(s string) *string { return &s }
	want := map[string]string{"URL": "http://db.local:5432", "A": "1", "B": "override", "EXTRA": "x", "LITERAL": "$VALUE"}
	env := "URL=http://db.local:5432\nA=1\nB=file\nLITERAL='$VALUE'\n"
	project := &types.Project{Name: "demo", Services: types.Services{
		"web": {Name: "web", Image: "nginx", Environment: types.MappingWithEquals{
			"URL": v(want["URL"]), "A": v("1"), "B": v("override"), "EXTRA": v("x"), "LITERAL": v("$VALUE"),
		}},
	}}
	ProjectEnvRestore(project, env)
	data, err := ProjectToYAML(project)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "env_file") || strings.Contains(string(data), "URL:") {
		t.Fatalf("yaml = %s", data)
	}
	dir := t.TempDir()
	if err := EnvSave(dir, env); err != nil {
		t.Fatal(err)
	}
	loaded, err := ProjectLoadContent(t.Context(), string(data), dir, "demo", nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	got := map[string]string{}
	for key, value := range loaded.Services["web"].Environment {
		got[key] = *value
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("redeployed env = %v, want %v", got, want)
	}
}

func TestProjectEnvRestorePreservesDynamicEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		extra   *string
	}{
		{name: "service interpolation", content: "A=1\nURL=${PORT:-81}\n", extra: new("9090")},
		{name: "inherited variable", content: "A=1\nPORT\n", extra: new("9090")},
		{name: "unset environment value", content: "A=1\n"},
		{name: "literal dollar in environment", content: "A=1\n", extra: new("$PORT")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := types.MappingWithEquals{"A": new("1"), "PORT": tc.extra, "URL": new("81")}
			project := &types.Project{Services: types.Services{
				"web": {Name: "web", Environment: env},
			}}
			ProjectEnvRestore(project, tc.content)
			web := project.Services["web"]
			if len(web.EnvFiles) != 0 || len(web.Environment) != 3 || web.Environment["A"] == nil || *web.Environment["A"] != "1" {
				t.Fatalf("dynamic environment was rewritten: %+v", web)
			}
		})
	}
}
