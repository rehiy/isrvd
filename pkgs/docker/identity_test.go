package docker

import "testing"

func TestShortID(t *testing.T) {
	tests := []struct {
		id   string
		want string
	}{
		{"", ""},
		{"short", "short"},
		{"sha256:abcdef0123456789", "abcdef012345"},
		{"abcdef0123456789", "abcdef012345"},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if got := ShortID(tt.id); got != tt.want {
				t.Fatalf("ShortID(%q) = %q, want %q", tt.id, got, tt.want)
			}
		})
	}
}

func TestSwarmTaskIdentityFromLabels(t *testing.T) {
	full := map[string]string{
		"com.docker.swarm.service.id": "service",
		"com.docker.swarm.task.id":    "task",
		"com.docker.swarm.node.id":    "node",
	}
	t.Run("complete", func(t *testing.T) {
		got := SwarmTaskIdentityFromLabels(full)
		if got == nil || got.ServiceID != "service" || got.TaskID != "task" || got.NodeID != "node" {
			t.Fatalf("SwarmTaskIdentityFromLabels() = %+v", got)
		}
	})
	for _, missing := range []string{"com.docker.swarm.service.id", "com.docker.swarm.task.id", "com.docker.swarm.node.id"} {
		t.Run("missing "+missing, func(t *testing.T) {
			labels := map[string]string{}
			for k, v := range full {
				labels[k] = v
			}
			delete(labels, missing)
			if got := SwarmTaskIdentityFromLabels(labels); got != nil {
				t.Fatalf("incomplete labels = %+v, want nil", got)
			}
		})
	}
	if got := SwarmTaskIdentityFromLabels(nil); got != nil {
		t.Fatalf("nil labels = %+v, want nil", got)
	}
}
