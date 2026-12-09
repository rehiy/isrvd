package swarm

import (
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"
)

func TestSameUnorderedStrings(t *testing.T) {
	tests := []struct {
		name string
		a, b []string
		want bool
	}{
		{"empty", nil, nil, true},
		{"same order", []string{"a", "b"}, []string{"a", "b"}, true},
		{"different order", []string{"b", "a"}, []string{"a", "b"}, true},
		{"different length", []string{"a"}, []string{"a", "b"}, false},
		{"duplicates", []string{"a", "a", "b"}, []string{"a", "b", "b"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sameUnorderedStrings(tt.a, tt.b); got != tt.want {
				t.Fatalf("sameUnorderedStrings(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestSameUnorderedUlimits(t *testing.T) {
	a := &container.Ulimit{Name: "nofile", Soft: 10, Hard: 20}
	b := &container.Ulimit{Name: "nproc", Soft: 1, Hard: 2}
	tests := []struct {
		name string
		x, y []*container.Ulimit
		want bool
	}{
		{"empty", nil, nil, true},
		{"different order", []*container.Ulimit{a, b}, []*container.Ulimit{b, a}, true},
		{"different length", []*container.Ulimit{a}, []*container.Ulimit{a, b}, false},
		{"different values", []*container.Ulimit{a}, []*container.Ulimit{b}, false},
		{"different nil count", []*container.Ulimit{nil, a}, []*container.Ulimit{a, a}, false},
		{"same nil count", []*container.Ulimit{nil, a}, []*container.Ulimit{a, nil}, true},
		{"duplicates", []*container.Ulimit{a, a, b}, []*container.Ulimit{a, b, b}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sameUnorderedUlimits(tt.x, tt.y); got != tt.want {
				t.Fatalf("sameUnorderedUlimits() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestServiceImageRef(t *testing.T) {
	if got := serviceImageRef(swarm.ServiceSpec{}); got != "" {
		t.Fatalf("empty spec = %q, want empty", got)
	}
	containerSpec := swarm.ServiceSpec{TaskTemplate: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{Image: "nginx:latest"}}}
	if got := serviceImageRef(containerSpec); got != "nginx:latest" {
		t.Fatalf("container spec = %q", got)
	}
	pluginSpec := swarm.ServiceSpec{TaskTemplate: swarm.TaskSpec{PluginSpec: &swarm.RuntimeSpec{Remote: "registry.example.invalid/plugin"}}}
	if got := serviceImageRef(pluginSpec); got != "registry.example.invalid/plugin" {
		t.Fatalf("plugin spec = %q", got)
	}
	containerSpec.TaskTemplate.PluginSpec = pluginSpec.TaskTemplate.PluginSpec
	if got := serviceImageRef(containerSpec); got != "nginx:latest" {
		t.Fatalf("container spec should take priority, got %q", got)
	}
}

func TestServiceRegistryAuth(t *testing.T) {
	called := ""
	s := &SwarmService{registryAuth: func(imageRef string) string {
		called = imageRef
		return "auth-for-" + imageRef
	}}
	spec := swarm.ServiceSpec{TaskTemplate: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{Image: "nginx:latest"}}}
	if got := s.serviceRegistryAuth(spec); got != "auth-for-nginx:latest" || called != "nginx:latest" {
		t.Fatalf("serviceRegistryAuth() = %q, called with %q", got, called)
	}
	if got := s.serviceRegistryAuth(swarm.ServiceSpec{}); got != "" {
		t.Fatalf("empty image ref = %q, want empty", got)
	}
	if got := (&SwarmService{}).serviceRegistryAuth(spec); got != "" {
		t.Fatalf("nil registryAuth = %q, want empty", got)
	}
	opts := s.serviceUpdateOptions(spec)
	if opts.EncodedRegistryAuth != "auth-for-nginx:latest" || opts.RegistryAuthFrom != swarm.RegistryAuthFromSpec || !opts.QueryRegistry {
		t.Fatalf("serviceUpdateOptions() = %+v", opts)
	}
}
