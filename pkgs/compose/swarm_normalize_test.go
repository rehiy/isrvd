package compose

import (
	"reflect"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
)

func TestDropDefaultDeployValues(t *testing.T) {
	one := 1
	three := 3
	one64 := uint64(1)
	zero := types.Duration(0)
	maxZero := uint64(0)
	maxThree := uint64(3)
	fiveSeconds := types.Duration(5 * time.Second)
	tenSeconds := types.Duration(10 * time.Second)
	threeSeconds := types.Duration(3 * time.Second)
	// 与 docker service inspect 对未声明滚动更新参数返回的默认值一致。
	swarmDefaultUpdateConfig := func() *types.UpdateConfig {
		return &types.UpdateConfig{Parallelism: &one64, FailureAction: "pause", Monitor: fiveSeconds, Order: "stop-first"}
	}

	tests := []struct {
		name      string
		in        *types.DeployConfig
		want      *types.DeployConfig
		wantEmpty bool
	}{
		{
			name:      "nil 视为空",
			in:        nil,
			want:      nil,
			wantEmpty: true,
		},
		{
			name: "只声明了镜像时剥掉全部默认值",
			in: &types.DeployConfig{
				Mode:         "replicated",
				Replicas:     &one,
				EndpointMode: "vip",
				Resources: types.Resources{
					Limits:       &types.Resource{},
					Reservations: &types.Resource{},
				},
				RestartPolicy: &types.RestartPolicy{Condition: "any", Delay: &zero, MaxAttempts: &maxZero, Window: &zero},
			},
			want:      &types.DeployConfig{},
			wantEmpty: true,
		},
		{
			name: "global 模式保留",
			in:   &types.DeployConfig{Mode: "global"},
			want: &types.DeployConfig{Mode: "global"},
		},
		{
			name: "副本数非默认时只保留副本数",
			in:   &types.DeployConfig{Mode: "replicated", Replicas: &three, EndpointMode: "vip"},
			want: &types.DeployConfig{Replicas: &three},
		},
		{
			name: "dnsrr 路由模式保留",
			in:   &types.DeployConfig{Mode: "replicated", Replicas: &one, EndpointMode: "dnsrr"},
			want: &types.DeployConfig{EndpointMode: "dnsrr"},
		},
		{
			name: "显式资源限制保留",
			in: &types.DeployConfig{Resources: types.Resources{
				Limits:       &types.Resource{NanoCPUs: 0.5, MemoryBytes: 64 * 1024 * 1024},
				Reservations: &types.Resource{},
			}},
			want: &types.DeployConfig{Resources: types.Resources{
				Limits: &types.Resource{NanoCPUs: 0.5, MemoryBytes: 64 * 1024 * 1024},
			}},
		},
		{
			name: "非默认重启策略保留",
			in:   &types.DeployConfig{RestartPolicy: &types.RestartPolicy{Condition: "on-failure", MaxAttempts: &maxThree}},
			want: &types.DeployConfig{RestartPolicy: &types.RestartPolicy{Condition: "on-failure", MaxAttempts: &maxThree}},
		},
		{
			name: "默认条件配非默认重试次数时只保留重试次数",
			in:   &types.DeployConfig{RestartPolicy: &types.RestartPolicy{Condition: "any", Delay: &zero, MaxAttempts: &maxThree, Window: &zero}},
			want: &types.DeployConfig{RestartPolicy: &types.RestartPolicy{MaxAttempts: &maxThree}},
		},
		{
			name: "默认滚动更新配置整体剥离",
			in: &types.DeployConfig{
				UpdateConfig:   swarmDefaultUpdateConfig(),
				RollbackConfig: swarmDefaultUpdateConfig(),
			},
			want:      &types.DeployConfig{},
			wantEmpty: true,
		},
		{
			name: "非默认滚动更新字段保留，同段里的默认值仍剥离",
			in: &types.DeployConfig{
				UpdateConfig:   &types.UpdateConfig{Parallelism: &one64, FailureAction: "pause", Monitor: fiveSeconds, Order: "start-first", Delay: threeSeconds, MaxFailureRatio: 0.5},
				RollbackConfig: &types.UpdateConfig{Parallelism: &maxThree, FailureAction: "continue", Monitor: tenSeconds, Order: "stop-first"},
			},
			want: &types.DeployConfig{
				UpdateConfig:   &types.UpdateConfig{Order: "start-first", Delay: threeSeconds, MaxFailureRatio: 0.5},
				RollbackConfig: &types.UpdateConfig{Parallelism: &maxThree, FailureAction: "continue", Monitor: tenSeconds},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DropDefaultDeployValues(tt.in); got != tt.wantEmpty {
				t.Fatalf("empty = %v, want %v", got, tt.wantEmpty)
			}
			if !reflect.DeepEqual(tt.in, tt.want) {
				t.Fatalf("got %+v, want %+v", tt.in, tt.want)
			}
		})
	}
}
