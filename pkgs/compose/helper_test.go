package compose

import (
	"reflect"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/docker/api/types/container"
)

func TestProjectNetworksUsesActiveServiceReferences(t *testing.T) {
	project := &types.Project{
		Networks: types.Networks{
			"used":   {Name: "shared", External: true},
			"unused": {Name: "missing-network", External: true},
			"idle":   {Name: "idle-network"},
		},
		Services: types.Services{
			"app":   {Networks: map[string]*types.ServiceNetworkConfig{"used": {}}},
			"host":  {NetworkMode: "host"},
			"named": {NetworkMode: "existing-network"},
		},
	}
	networks := ProjectNetworks(project)
	if len(networks) != 2 || !networks["shared"].External || !networks["existing-network"].External {
		t.Fatalf("unexpected network references: %#v", networks)
	}
}

func TestProjectNetworksIgnoresDisabledProfiles(t *testing.T) {
	project, err := ProjectLoadContent(t.Context(), `
name: network-test
services:
  app:
    image: alpine
    network_mode: none
  disabled:
    image: alpine
    profiles: [optional]
    networks: [unused]
networks:
  unused:
    external: true
    name: missing-network
  idle: {}
`, t.TempDir(), "network-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Networks) == 0 {
		t.Fatal("test must retain top-level unused network declarations")
	}
	if networks := ProjectNetworks(project); len(networks) != 0 {
		t.Fatalf("unused network still collected: %#v", networks)
	}
}

func TestHealthConfigFromService(t *testing.T) {
	if h, err := healthConfigFromService(types.ServiceConfig{}); err != nil || h != nil {
		t.Fatalf("未声明 healthcheck 应返回 nil：%#v, %v", h, err)
	}

	src := []string{"CMD", "true"}
	h, err := healthConfigFromService(types.ServiceConfig{
		HealthCheck: &types.HealthCheckConfig{Test: src},
	})
	if err != nil || h == nil || !reflect.DeepEqual(h.Test, src) {
		t.Fatalf("Test 未透传：%#v, %v", h, err)
	}
	h.Test[0] = "MUTATED"
	if src[0] != "CMD" {
		t.Fatal("结果切片与源配置共享底层数组")
	}
}

func TestHealthConfigFromServiceFields(t *testing.T) {
	duration := func(v time.Duration) *types.Duration {
		d := types.Duration(v)
		return &d
	}
	retries := uint64(7)
	h, err := healthConfigFromService(types.ServiceConfig{
		HealthCheck: &types.HealthCheckConfig{
			Test:          []string{"CMD", "check"},
			Disable:       true,
			Interval:      duration(2 * time.Second),
			Timeout:       duration(3 * time.Second),
			StartPeriod:   duration(4 * time.Second),
			StartInterval: duration(5 * time.Second),
			Retries:       &retries,
		},
	})
	if err != nil || h == nil {
		t.Fatalf("转换失败：%#v, %v", h, err)
	}
	if !reflect.DeepEqual(h.Test, []string{"NONE"}) {
		t.Fatalf("Disable 应置为 NONE：%#v", h.Test)
	}
	want := &container.HealthConfig{
		Test:          []string{"NONE"},
		Interval:      2 * time.Second,
		Timeout:       3 * time.Second,
		StartPeriod:   4 * time.Second,
		StartInterval: 5 * time.Second,
		Retries:       7,
	}
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("健康检查配置不符：%#v", h)
	}
}

func TestHealthConfigFromServiceOmitsUnsetFields(t *testing.T) {
	h, err := healthConfigFromService(types.ServiceConfig{
		HealthCheck: &types.HealthCheckConfig{Test: []string{"CMD", "true"}},
	})
	if err != nil || h == nil {
		t.Fatalf("转换失败：%#v, %v", h, err)
	}
	if h.Interval != 0 || h.Timeout != 0 || h.StartPeriod != 0 || h.StartInterval != 0 || h.Retries != 0 {
		t.Fatalf("未声明字段应为零值：%#v", h)
	}
}

func TestHealthConfigFromServiceRejectsRetriesOverflow(t *testing.T) {
	huge := ^uint64(0)
	if _, err := healthConfigFromService(types.ServiceConfig{
		HealthCheck: &types.HealthCheckConfig{Retries: &huge},
	}); err == nil {
		t.Fatal("retries 溢出应返回错误")
	}
}

func TestHealthConfigFromServiceRetriesBoundary(t *testing.T) {
	maxInt := uint64(^uint(0) >> 1)
	atLimit := maxInt
	h, err := healthConfigFromService(types.ServiceConfig{
		HealthCheck: &types.HealthCheckConfig{Retries: &atLimit},
	})
	if err != nil || h == nil || h.Retries != int(maxInt) {
		t.Fatalf("上限值不应被判为溢出：%#v, %v", h, err)
	}

	overLimit := maxInt + 1
	if _, err := healthConfigFromService(types.ServiceConfig{
		HealthCheck: &types.HealthCheckConfig{Retries: &overLimit},
	}); err == nil {
		t.Fatal("超过上限应返回错误")
	}
}
