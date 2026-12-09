package docker

import (
	"archive/tar"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func TestRegistryHost(t *testing.T) {
	for _, tt := range []struct {
		in, want string
	}{
		{"https://registry.example.invalid", "registry.example.invalid"},
		{"http://registry.example.invalid/v2/", "registry.example.invalid"},
		{"registry.example.invalid:5000", "registry.example.invalid:5000"},
		{"", ""},
	} {
		if got := registryHost(tt.in); got != tt.want {
			t.Fatalf("registryHost(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestConsumeImageStream(t *testing.T) {
	message, err := consumeImageStream(json.NewDecoder(strings.NewReader(
		`{"status":"Pulling"}` + "\n" + `{"status":"Done"}` + "\n")))
	if err != nil || message != "Done" {
		t.Fatalf("last message = %q (%v)", message, err)
	}
	if message, err := consumeImageStream(json.NewDecoder(strings.NewReader(`{"status":"Pulling"}` + "\n" + `{"error":"denied"}` + "\n" + `{"status":"Done"}`))); err == nil || err.Error() != "denied" || message != "" {
		t.Fatalf("error message = %q (%v)", message, err)
	}
	if message, err := consumeImageStream(json.NewDecoder(strings.NewReader("not-json\n"))); err == nil || message != "" {
		t.Fatalf("malformed stream = %q (%v), want decode error", message, err)
	}
	if message, err := consumeImageStream(json.NewDecoder(strings.NewReader(`{"status":"Pulling"}` + "\n" + `{"status":"Do`))); err == nil || message != "" {
		t.Fatalf("truncated stream = %q (%v), want error", message, err)
	}
	if message, err := consumeImageStream(json.NewDecoder(strings.NewReader(""))); err != nil || message != "" {
		t.Fatalf("empty stream = %q (%v), want clean EOF", message, err)
	}
}

func TestBuildDockerfileTar(t *testing.T) {
	content := "FROM alpine:3\nRUN echo hi\n"
	buf, err := buildDockerfileTar(content)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(buf)
	hdr, err := reader.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != "Dockerfile" || hdr.Mode != 0644 || hdr.Size != int64(len(content)) {
		t.Fatalf("tar header = %+v", hdr)
	}
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != content {
		t.Fatalf("tar content = %q (%v)", data, err)
	}
	if _, err := reader.Next(); err != io.EOF {
		t.Fatalf("unexpected extra tar entry: %v", err)
	}
}

func TestIsRemoteHost(t *testing.T) {
	original := os.Getenv("DOCKER_HOST")
	t.Cleanup(func() { _ = os.Setenv("DOCKER_HOST", original) })
	if err := os.Setenv("DOCKER_HOST", "tcp://docker-proxy:2375"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		host string
		want bool
	}{
		{"", true},
		{"  ", true},
		{"unix:///var/run/docker.sock", false},
		{"npipe:////./pipe/docker_engine", false},
		{"tcp://localhost:2375", false},
		{"tcp://127.0.0.1:2375", false},
		{"tcp://[::1]:2375", false},
		{"tcp://192.168.1.10:2375", true},
		{"tcp://[2001:db8::1]:2375", true},
		{"tcp://docker-proxy:2375", true},
		{"tcp://bad-scheme", true},
	} {
		if got := isRemoteHost(tt.host); got != tt.want {
			t.Fatalf("isRemoteHost(%q) = %v, want %v", tt.host, got, tt.want)
		}
	}
}

func TestDockerServiceConfigAccessors(t *testing.T) {
	cfg := &DockerConfig{
		Host:          "unix:///var/run/docker.sock",
		ContainerRoot: "/srv/containers",
		Registries: []*RegistryConfig{
			{Name: "hub", URL: "https://registry.example.invalid", Password: "secret"},
		},
	}
	s, err := NewDockerService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if s.Remote() || s.ContainerRoot() != "/srv/containers" || s.Client() == nil {
		t.Fatalf("accessors = %v / %q / %v", s.Remote(), s.ContainerRoot(), s.Client())
	}
	registries := s.Registries()
	if len(registries) != 1 || registries[0] == cfg.Registries[0] || registries[0].Password != "secret" {
		t.Fatalf("registries = %+v", registries)
	}
	registries[0].Password = "changed"
	if cfg.Registries[0].Password != "secret" {
		t.Fatal("Registries exposed the original config")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close is not idempotent: %v", err)
	}

	remote, err := NewDockerService(&DockerConfig{Host: "tcp://docker-proxy:2375"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = remote.Close() })
	if !remote.Remote() || remote.ContainerRoot() != "" {
		t.Fatal("remote detection or empty container root failed")
	}
	var nilService *DockerService
	if nilService.Remote() || nilService.ContainerRoot() != "" {
		t.Fatal("nil service should be handled safely")
	}
}
