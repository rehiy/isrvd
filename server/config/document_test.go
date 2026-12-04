package config

import (
	"path/filepath"
	"testing"
)

func TestConfigForStorage(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	containers := filepath.Join(root, "containers")
	home := filepath.Join(root, "home")
	snapshot := &Snapshot{
		Server: &ServerConfig{RootDirectory: root},
		Docker: &DockerConfig{ContainerRoot: containers},
		Members: map[string]*MemberConfig{
			"zoe":   {Username: "zoe", HomeDirectory: outside},
			"alice": {Username: "alice", HomeDirectory: home},
			"nil":   nil,
		},
	}

	stored := configForStorage(snapshot)
	if got, want := stored.Docker.ContainerRoot, "."+string(filepath.Separator)+"containers"; got != want {
		t.Fatalf("stored container root = %q, want %q", got, want)
	}
	if len(stored.Members) != 2 || stored.Members[0].Username != "alice" || stored.Members[1].Username != "zoe" {
		t.Fatalf("members not filtered and sorted: %+v", stored.Members)
	}
	if got, want := stored.Members[0].HomeDirectory, "."+string(filepath.Separator)+"home"; got != want {
		t.Fatalf("stored home directory = %q, want %q", got, want)
	}
	if got := stored.Members[1].HomeDirectory; got != outside {
		t.Fatalf("stored path outside the data root = %q, want %q", got, outside)
	}
	if snapshot.Docker.ContainerRoot != containers || snapshot.Members["alice"].HomeDirectory != home || snapshot.Members["zoe"].HomeDirectory != outside {
		t.Fatal("storage projection changed runtime paths")
	}
}
