package overview

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestProbe(t *testing.T) {
	s := NewService()
	got := s.Probe(t.Context(), map[string]func(context.Context) bool{
		"apisix":  func(context.Context) bool { return true },
		"caddy":   func(context.Context) bool { return false },
		"docker":  func(context.Context) bool { return true },
		"swarm":   nil,
		"compose": func(context.Context) bool { return true },
		"unknown": func(context.Context) bool { return true },
	})
	want := &ProbeResponse{Apisix: true, Docker: true, Compose: true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Probe() = %+v, want %+v", got, want)
	}
	if got.Copilot || got.Node || got.ApisixMonitor || got.CaddyMonitor || got.Swarm {
		t.Fatalf("unmapped fields should stay false: %+v", got)
	}
}

func TestProbeTimeoutPassedToChecks(t *testing.T) {
	started := time.Now()
	got := NewService().Probe(t.Context(), map[string]func(context.Context) bool{
		"docker": func(probeCtx context.Context) bool {
			deadline, ok := probeCtx.Deadline()
			return ok && !deadline.Before(started.Add(5*time.Second)) && !deadline.After(time.Now().Add(5*time.Second))
		},
	})
	if !got.Docker {
		t.Fatal("probe should receive a five-second deadline")
	}
}

func TestProbePropagatesCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	called := false
	got := NewService().Probe(ctx, map[string]func(context.Context) bool{
		"caddy": func(probeCtx context.Context) bool {
			called = true
			return probeCtx.Err() == nil
		},
	})
	if !called || got.Caddy {
		t.Fatalf("Probe() = %+v, called %v; want probe called with canceled context", got, called)
	}
}

func TestProbeEmptyProbes(t *testing.T) {
	got := NewService().Probe(t.Context(), nil)
	if !reflect.DeepEqual(got, &ProbeResponse{}) {
		t.Fatalf("Probe(nil) = %+v, want empty response", got)
	}
}
