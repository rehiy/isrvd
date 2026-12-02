package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rehiy/libgo/psutil"

	"isrvd/pkgs/docker"
	"isrvd/server/service/local"
)

func TestDisabledCollectorPrunesLocalHistory(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	for _, prefix := range []string{HostPrefix, ContainerPrefix, "apisix", "caddy"} {
		if err := os.WriteFile(filepath.Join(dir, prefix+"_"+old+".jsonl"), []byte("\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := &Collector{dataDir: dir}
	t.Cleanup(c.Stop)
	c.Start(t.Context())
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, host := os.Stat(filepath.Join(dir, HostPrefix+"_"+old+".jsonl"))
		_, container := os.Stat(filepath.Join(dir, ContainerPrefix+"_"+old+".jsonl"))
		if os.IsNotExist(host) && os.IsNotExist(container) {
			for _, prefix := range []string{"apisix", "caddy"} {
				if _, err := os.Stat(filepath.Join(dir, prefix+"_"+old+".jsonl")); err != nil {
					t.Fatalf("local collector touched %s history: %v", prefix, err)
				}
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("disabled collector did not clean local history")
}

func TestHostSamplingContinuesWhileDockerIsBlocked(t *testing.T) {
	listStarted, listFinished := make(chan struct{}), make(chan struct{})
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.51")
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			close(listStarted)
			<-r.Context().Done()
			close(listFinished)
		default:
			http.NotFound(w, r)
		}
	}))
	defer engine.Close()
	client, err := docker.NewDockerService(&docker.DockerConfig{Host: "tcp://" + strings.TrimPrefix(engine.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	dir := t.TempDir()
	collector := &Collector{
		hostMonitor:   newHostMonitor(dir, nil),
		dockerMonitor: newDockerMonitor(dir, client),
		dataDir:       dir,
		interval:      15 * time.Second,
	}
	defer collector.Stop()
	collector.Start(t.Context())
	select {
	case <-listStarted:
	case <-time.After(containerSampleTimeout):
		t.Fatal("Docker list request did not start")
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(containerSampleTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-listFinished:
			t.Fatal("host sample was not available while Docker was blocked")
		case <-ticker.C:
			record, err := collector.LatestHostSample(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if record != nil {
				return
			}
		case <-deadline.C:
			t.Fatal("host sample was not saved before the Docker timeout")
		}
	}
}

func TestLocalMonitorStopWaitsForBothSourcesBeforeClosingHistory(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	collector := &Collector{
		hostMonitor:   newHostMonitor(dir, nil),
		dockerMonitor: newDockerMonitor(dir, nil),
		cancel:        cancel,
	}
	hostCancelled, dockerCancelled := make(chan struct{}), make(chan struct{})
	releaseHost, releaseDocker := make(chan struct{}, 1), make(chan struct{}, 1)
	collector.hostMonitor.wg.Go(func() {
		<-ctx.Done()
		close(hostCancelled)
		<-releaseHost
	})
	collector.dockerMonitor.wg.Go(func() {
		<-ctx.Done()
		close(dockerCancelled)
		<-releaseDocker
	})
	stopped := make(chan struct{})
	go func() {
		collector.Stop()
		close(stopped)
	}()
	defer func() {
		close(releaseHost)
		close(releaseDocker)
		<-stopped
	}()
	for _, cancelled := range []<-chan struct{}{hostCancelled, dockerCancelled} {
		select {
		case <-cancelled:
		case <-time.After(time.Second):
			t.Fatal("stopping local monitor did not cancel both sources")
		}
	}
	releaseHost <- struct{}{}
	collector.hostMonitor.wg.Wait()
	record := &Record{Ts: time.Now().Unix(), Data: []byte("{}")}
	for _, store := range []*HistoryStore{collector.host, collector.ctr} {
		if err := store.Append(t.Context(), record); err != nil {
			t.Fatalf("history closed before all sources exited: %v", err)
		}
	}
	releaseDocker <- struct{}{}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("local monitor did not stop after both sources exited")
	}
	for _, store := range []*HistoryStore{collector.host, collector.ctr} {
		if err := store.Append(t.Context(), record); err != ErrUnavailable {
			t.Fatalf("history remained writable after stopping: %v", err)
		}
	}
	collector.Stop()
	collector.Start(t.Context())
	if collector.cancel != nil {
		t.Fatal("stopped local monitor restarted")
	}
}

func TestHostUsageConsumerPreservesUnknownAndPercentages(t *testing.T) {
	var usages [][3]float64
	collector := &Collector{hostMonitor: hostMonitor{onHost: func(cpu, memory, disk float64) {
		usages = append(usages, [3]float64{cpu, memory, disk})
	}}}
	collector.publishHostUsage(nil)
	collector.publishHostUsage(&local.HostStat{})
	collector.publishHostUsage(&local.HostStat{System: &psutil.DetailStat{}})
	collector.publishHostUsage(&local.HostStat{System: &psutil.DetailStat{
		SummaryStat: &psutil.SummaryStat{CpuPercent: []float64{20, 40}, MemoryUsed: 25, MemoryTotal: 100},
		DiskUsed:    50, DiskTotal: 200,
	}})
	if !reflect.DeepEqual(usages, [][3]float64{{-1, -1, -1}, {30, 25, 25}}) {
		t.Fatalf("unexpected usage consumer values: %v", usages)
	}
	(&Collector{}).publishHostUsage(&local.HostStat{System: &psutil.DetailStat{}})
}
