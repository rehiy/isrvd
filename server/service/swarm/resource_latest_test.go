package swarm

import (
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
	svcDocker "isrvd/server/service/docker"
)

func TestSwarmResourceConverterLatestSamples(t *testing.T) {
	now := time.Now().Unix()
	labels := func(task string) map[string]string {
		return map[string]string{
			"com.docker.swarm.service.id": "service",
			"com.docker.swarm.node.id":    "worker",
			"com.docker.swarm.task.id":    task,
		}
	}
	running := &LocalTaskSource{NodeID: "worker", Containers: []container.Summary{
		{ID: "replica-a", State: "running", Labels: labels("task-a")},
		{ID: "replica-b", State: "exited", Labels: labels("task-b")},
	}}
	c := NewResourceConverter(running, now, 300)
	if !c.NeedsLatest() || len(c.running) != 1 {
		t.Fatalf("running replicas = %+v", c.running)
	}
	if NewResourceConverter(&LocalTaskSource{NodeID: "worker"}, now, 300).NeedsLatest() {
		t.Fatal("converter without running replicas requested latest samples")
	}

	sample := func(id string, ts int64) svcDocker.ContainerSample {
		return svcDocker.ContainerSample{Ts: ts, ContainerID: id, Data: &container.StatsResponse{
			CPUStats:    container.CPUStats{OnlineCPUs: 4, SystemUsage: 200, CPUUsage: container.CPUUsage{TotalUsage: 40}},
			PreCPUStats: container.CPUStats{SystemUsage: 100, CPUUsage: container.CPUUsage{TotalUsage: 10}},
			MemoryStats: container.MemoryStats{Usage: 120, Limit: 1024},
		}}
	}

	c.LatestSampleAdd(svcDocker.ContainerSample{ContainerID: "replica-a"})
	c.LatestSampleAdd(sample("unknown", now))
	foreign := sample("replica-a", now)
	foreign.Swarm = &docker.SwarmTaskIdentity{ServiceID: "service", TaskID: "task-foreign", NodeID: "worker"}
	c.LatestSampleAdd(foreign)
	if len(c.latest) != 0 {
		t.Fatalf("irrelevant samples were kept: %+v", c.latest)
	}

	matching := sample("replica-a", now)
	matching.Swarm = &docker.SwarmTaskIdentity{ServiceID: "service", TaskID: "task-a", NodeID: "worker"}
	c.LatestSampleAdd(matching)
	c.LatestSampleAdd(sample("replica-a", now-10))
	if len(c.latest) != 1 || c.latest["task-a"].point.Ts != now {
		t.Fatalf("latest samples = %+v", c.latest)
	}
	services := c.Result().Services
	if len(services) != 1 || services[0].ID != "service" || services[0].Latest.CPUSamples != 1 {
		t.Fatalf("result = %+v", services)
	}
}
