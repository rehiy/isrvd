package swarm

import (
	"slices"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
	svcDocker "isrvd/server/service/docker"
)

func TestSwarmResourceHistoryUsesLatestSamplePerReplica(t *testing.T) {
	now := time.Now().Truncate(time.Minute).Add(40 * time.Second).Unix()
	bucket := now / 60 * 60
	sample := func(id string, ts int64, cpu, memory uint64) svcDocker.ContainerSample {
		return svcDocker.ContainerSample{Ts: ts, ContainerID: id, Data: &container.StatsResponse{
			CPUStats:    container.CPUStats{OnlineCPUs: 4, SystemUsage: 200, CPUUsage: container.CPUUsage{TotalUsage: cpu}},
			PreCPUStats: container.CPUStats{SystemUsage: 100, CPUUsage: container.CPUUsage{TotalUsage: 10}},
			MemoryStats: container.MemoryStats{Usage: memory, Limit: 1024, Stats: map[string]uint64{"inactive_file": 20}},
		}}
	}
	retired := sample("deleted-container", bucket-10, 20, 100)
	retired.Swarm = &docker.SwarmTaskIdentity{ServiceID: "service", TaskID: "task-old", NodeID: "worker"}
	foreign := sample("replica-a", bucket-8, 40, 200)
	foreign.Swarm = &docker.SwarmTaskIdentity{ServiceID: "service", TaskID: "task-foreign", NodeID: "foreign"}
	samples := []svcDocker.ContainerSample{
		retired,
		foreign,
		sample("replica-a", bucket+5, 20, 100),
		sample("replica-b", bucket+8, 10, 200),
		sample("replica-a", bucket+15, 35, 120),
		sample("other-service", bucket+20, 15, 999),
	}
	source := &LocalTaskSource{NodeID: "worker", Containers: []container.Summary{
		{ID: "replica-a", Labels: map[string]string{"com.docker.swarm.service.id": "service", "com.docker.swarm.node.id": "worker", "com.docker.swarm.task.id": "task-a"}},
		{ID: "replica-b", Labels: map[string]string{"com.docker.swarm.service.id": "service", "com.docker.swarm.node.id": "worker", "com.docker.swarm.task.id": "task-b"}},
	}}
	converter := NewResourceConverter(source, now, 300)
	for index, want := range []bool{true, false, true, true, true, false} {
		sample := samples[index]
		nodeID := ""
		if sample.Swarm != nil {
			nodeID = sample.Swarm.NodeID
		}
		if got := converter.MayMatchHistory(sample.ContainerID, nodeID); got != want {
			t.Errorf("history match for %q: got %v, want %v", sample.ContainerID, got, want)
		}
	}
	for _, sample := range samples {
		converter.HistorySampleAdd(sample)
	}
	services := map[string]*SwarmServiceResources{}
	for _, service := range converter.Result().Services {
		services[service.ID] = &service
	}
	if services["service"] == nil || len(services["service"].History) != 2 {
		t.Fatalf("missing service history: %+v", services)
	}
	for _, point := range services["service"].History {
		switch point.Ts {
		case bucket:
			if point.CPUCores != 1 || point.MemoryBytes != 280 || point.CPUSamples != 2 || point.MemorySamples != 2 ||
				!slices.Equal(point.CPUTasks, []string{"task-a", "task-b"}) || !slices.Equal(point.MemoryTasks, point.CPUTasks) {
				t.Fatalf("latest bucket: %+v", point)
			}
		case bucket - 60:
			if !slices.Equal(point.CPUTasks, []string{"task-old"}) || point.MemoryBytes != 80 {
				t.Fatalf("retired container's history must survive: %+v", point)
			}
		default:
			t.Fatalf("unexpected bucket: %+v", point)
		}
	}
}

func TestSwarmResourceSampleKeepsZeroSeparateFromMissing(t *testing.T) {
	record := svcDocker.ContainerSample{Ts: 10, Data: &container.StatsResponse{MemoryStats: container.MemoryStats{Limit: 100}}}
	point := swarmResourceSample(record)
	if point.CPUSamples != 0 || point.MemorySamples != 1 || point.MemoryBytes != 0 {
		t.Fatalf("missing CPU and known zero memory: %+v", point)
	}
}
