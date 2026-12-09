package compose

import (
	"reflect"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/docker-image-spec/specs-go/v1"
)

func imageConfig() *v1.DockerOCIImageConfig {
	cfg := &v1.DockerOCIImageConfig{}
	cfg.Cmd = []string{"nginx", "-g", "daemon off;"}
	cfg.Entrypoint = []string{"/entrypoint.sh"}
	cfg.Env = []string{"PATH=/usr/bin", "LANG=C"}
	cfg.WorkingDir = "/app"
	cfg.User = "app"
	cfg.StopSignal = "SIGTERM"
	cfg.Labels = map[string]string{"maintainer": "team"}
	cfg.ExposedPorts = map[string]struct{}{"80/tcp": {}}
	return cfg
}

func TestDiffCmdKeepsOnlyContainerOverrides(t *testing.T) {
	cmd := []string{"sh", "-c", "echo hi"}
	if got := diffCmd(cmd, nil); !reflect.DeepEqual(got, cmd) {
		t.Fatalf("diffCmd without image config = %v", got)
	}
	if got := diffCmd(cmd, imageConfig()); !reflect.DeepEqual(got, cmd) {
		t.Fatalf("diffCmd with override = %v, want %v", got, cmd)
	}
	defaults := imageConfig().Cmd
	if got := diffCmd(defaults, imageConfig()); got != nil {
		t.Fatalf("diffCmd for image default = %v, want nil", got)
	}
}

func TestDiffEnvDropsImageDefaults(t *testing.T) {
	env := []string{"PATH=/usr/bin", "LANG=zh_CN", "EXTRA=1"}
	if got := diffEnv(env, nil); !reflect.DeepEqual(got, env) {
		t.Fatalf("diffEnv without image config = %v", got)
	}
	want := []string{"LANG=zh_CN", "EXTRA=1"}
	if got := diffEnv(env, imageConfig()); !reflect.DeepEqual(got, want) {
		t.Fatalf("diffEnv = %v, want %v", got, want)
	}
	if got := diffEnv([]string{"PATH=/usr/bin"}, imageConfig()); got != nil {
		t.Fatalf("diffEnv with only image defaults = %v, want nil", got)
	}
}

func TestDiffLabelsDropsGeneratedAndInherited(t *testing.T) {
	input := map[string]string{
		"maintainer":               "team",
		"tier":                     "backend",
		ComposeProjectLabel:        "demo",
		"com.docker.swarm.service": "demo",
	}
	want := map[string]string{"tier": "backend", "maintainer": "ops"}
	input["maintainer"] = "ops"
	if got := diffLabels(input, imageConfig()); !reflect.DeepEqual(got, want) {
		t.Fatalf("diffLabels = %v, want %v", got, want)
	}
	if got := diffLabels(nil, imageConfig()); got != nil {
		t.Fatalf("diffLabels(nil) = %v, want nil", got)
	}
	if got := diffLabels(map[string]string{ComposeProjectLabel: "demo"}, imageConfig()); got != nil {
		t.Fatalf("generated-only labels leaked: %v", got)
	}
	if got := diffLabels(input, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("diffLabels without image config = %v, want %v", got, want)
	}
}

func TestIgnoreGeneratedDockerLabel(t *testing.T) {
	for _, key := range []string{ComposeProjectLabel, "com.docker.compose.oneoff", "com.docker.swarm.node"} {
		if !ignoreGeneratedDockerLabel(key) {
			t.Fatalf("%q should be ignored", key)
		}
	}
	for _, key := range []string{"", "maintainer", "com.docker.composeX"} {
		if ignoreGeneratedDockerLabel(key) {
			t.Fatalf("%q should be kept", key)
		}
	}
}

func TestDiffStringAndDefaults(t *testing.T) {
	getWorkingDir := func(c *v1.DockerOCIImageConfig) string { return c.WorkingDir }
	if got := diffString("/app", imageConfig(), getWorkingDir); got != "" {
		t.Fatalf("image default working dir = %q, want empty", got)
	}
	if got := diffString("/srv", imageConfig(), getWorkingDir); got != "/srv" {
		t.Fatalf("overridden working dir = %q", got)
	}
	if got := diffString("", imageConfig(), getWorkingDir); got != "" {
		t.Fatalf("empty working dir = %q", got)
	}
	if got := diffString("/srv", nil, getWorkingDir); got != "/srv" {
		t.Fatalf("nil image config = %q", got)
	}
	if got := diffDefaultString("private", "private"); got != "" {
		t.Fatalf("default value = %q, want empty", got)
	}
	if got := diffDefaultString("host", "private"); got != "host" {
		t.Fatalf("non-default value = %q", got)
	}
	if got := diffDefaultShmSize(67108864); got != 0 {
		t.Fatalf("default shm size = %d, want 0", got)
	}
	if got := diffDefaultShmSize(1024); got != types.UnitBytes(1024) {
		t.Fatalf("custom shm size = %d", got)
	}
}

func TestEnvSliceRoundTrip(t *testing.T) {
	if got := envToSlice(nil); got != nil {
		t.Fatalf("envToSlice(nil) = %v, want nil", got)
	}
	value, other := "1", "2"
	env := types.MappingWithEquals{"B": &value, "A": &other, "UNSET": nil}
	want := []string{"A=2", "B=1"}
	if got := envToSlice(env); !reflect.DeepEqual(got, want) {
		t.Fatalf("envToSlice = %v, want sorted %v", got, want)
	}
	if got := sliceToEnv(nil); got != nil {
		t.Fatalf("sliceToEnv(nil) = %v, want nil", got)
	}
	converted := sliceToEnv([]string{"", "A=2", "UNSET", "=ignored"})
	if len(converted) != 3 || *converted["A"] != "2" || converted["UNSET"] != nil || converted["=ignored"] != nil {
		t.Fatalf("sliceToEnv = %v", converted)
	}
	if got := envToSlice(converted); !reflect.DeepEqual(got, []string{"A=2"}) {
		t.Fatalf("round trip = %v", got)
	}
}

func TestBuildServiceLabels(t *testing.T) {
	project := &types.Project{Name: "demo"}
	svc := types.ServiceConfig{Name: "api", Labels: types.Labels{"tier": "backend"}}
	got := buildServiceLabels(project, svc, map[string]string{ComposeContainerNumberLabel: "1"})
	if got[ComposeProjectLabel] != "demo" || got[ComposeServiceLabel] != "api" || got["tier"] != "backend" || got[ComposeContainerNumberLabel] != "1" {
		t.Fatalf("labels = %v", got)
	}
	if _, ok := svc.Labels[ComposeProjectLabel]; ok {
		t.Fatal("user label map was mutated")
	}
	bare := buildServiceLabels(nil, svc, nil)
	if _, ok := bare[ComposeProjectLabel]; ok || bare[ComposeServiceLabel] != "api" {
		t.Fatalf("labels without project = %v", bare)
	}
}

func TestNetworkModeHelpers(t *testing.T) {
	for _, mode := range []string{"bridge", "HOST", "none", "default", "container:abc", "service:api"} {
		if !isBuiltinNetworkMode(mode) {
			t.Fatalf("%q should be a builtin network mode", mode)
		}
	}
	for _, mode := range []string{"", "mynet", "containerish"} {
		if isBuiltinNetworkMode(mode) {
			t.Fatalf("%q should not be a builtin network mode", mode)
		}
	}
	project := &types.Project{Networks: types.Networks{"frontend": {Name: "prod-net"}}}
	if got := resolveNetworkName(project, "frontend"); got != "prod-net" {
		t.Fatalf("resolveNetworkName = %q", got)
	}
	if got := resolveNetworkName(project, "missing"); got != "missing" {
		t.Fatalf("fallback name = %q", got)
	}
	if got := resolveNetworkName(nil, "missing"); got != "missing" {
		t.Fatalf("nil project name = %q", got)
	}
}
