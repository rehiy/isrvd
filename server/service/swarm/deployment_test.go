package swarm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dockerswarm "github.com/docker/docker/api/types/swarm"
	"github.com/docker/docker/client"

	pkgSwarm "isrvd/pkgs/swarm"
	"isrvd/server/internal/swarmrollout"
)

func TestDeploymentStatus(t *testing.T) {
	old := time.Unix(100, 0).UTC()
	fresh := old.Add(time.Minute)
	cases := []struct {
		name         string
		token        string
		wait         bool
		global       bool
		running      uint64
		desired      uint64
		update       dockerswarm.UpdateState
		startedAt    *time.Time
		previousSpec string
		state        string
		reason       string
	}{
		{name: "old running replicas are not success", token: "current", wait: true, running: 2, desired: 2, state: "submitted"},
		{name: "old completed update is ignored", token: "current", wait: true, running: 2, desired: 2, update: dockerswarm.UpdateStateCompleted, startedAt: &old, state: "submitted"},
		{name: "start first with extra replicas", token: "current", wait: true, running: 3, desired: 2, update: dockerswarm.UpdateStateUpdating, startedAt: &fresh, state: "rolling"},
		{name: "completed but counts not converged", token: "current", wait: true, running: 1, desired: 2, update: dockerswarm.UpdateStateCompleted, startedAt: &fresh, state: "rolling"},
		{name: "current update completed", token: "current", wait: true, running: 2, desired: 2, update: dockerswarm.UpdateStateCompleted, startedAt: &fresh, state: "succeeded"},
		{name: "first deployment converged", token: "current", running: 2, desired: 2, state: "succeeded"},
		{name: "configuration only change with stale paused state", token: "current", running: 2, desired: 2, update: dockerswarm.UpdateStatePaused, startedAt: &old, state: "succeeded"},
		{name: "failed update despite old replicas", token: "current", wait: true, running: 2, desired: 2, update: dockerswarm.UpdateStatePaused, startedAt: &fresh, state: "failed", reason: "paused"},
		{name: "automatic rollback clears previous spec", token: "old", wait: true, running: 2, desired: 2, update: dockerswarm.UpdateStateRollbackCompleted, startedAt: &fresh, state: "failed", reason: "rollback"},
		{name: "unrelated release superseded receipt", token: "later", wait: true, running: 2, desired: 2, state: "unknown", reason: "superseded"},
		{name: "manual Docker change kept the label", token: "current", wait: true, running: 2, desired: 2, previousSpec: "current", state: "unknown", reason: "superseded"},
		{name: "scaled to zero", token: "current", wait: true, state: "succeeded"},
		{name: "global has no eligible node", token: "current", global: true, state: "rolling"},
		{name: "global on eligible nodes", token: "current", global: true, running: 2, desired: 2, state: "succeeded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mode := dockerswarm.ServiceMode{Replicated: &dockerswarm.ReplicatedService{}}
			if tc.global {
				mode = dockerswarm.ServiceMode{Global: &dockerswarm.GlobalService{}}
			}
			service := dockerswarm.Service{
				Spec: dockerswarm.ServiceSpec{
					Annotations: dockerswarm.Annotations{Labels: map[string]string{swarmrollout.TokenLabel: tc.token}},
					Mode:        mode,
				},
				ServiceStatus: &dockerswarm.ServiceStatus{RunningTasks: tc.running, DesiredTasks: tc.desired},
			}
			if tc.update != "" {
				service.UpdateStatus = &dockerswarm.UpdateStatus{State: tc.update, StartedAt: tc.startedAt}
			}
			if tc.previousSpec != "" {
				service.PreviousSpec = &dockerswarm.ServiceSpec{
					Annotations: dockerswarm.Annotations{Labels: map[string]string{swarmrollout.TokenLabel: tc.previousSpec}},
				}
			}
			got := deploymentStatus(service, DeploymentQuery{
				Token: "current", WaitForUpdate: tc.wait,
				PreviousUpdate: old.Format(time.RFC3339Nano), PreviousToken: "old",
			})
			if got.State != tc.state || got.Reason != tc.reason || got.Running != tc.running || got.Desired != tc.desired {
				t.Fatalf("status = %+v, want %s/%s (%d/%d)", got, tc.state, tc.reason, tc.running, tc.desired)
			}
		})
	}
}

func TestServiceDeploymentQueriesLiveEngine(t *testing.T) {
	const id = "real-service-id"
	service := dockerswarm.Service{
		ID: id,
		Spec: dockerswarm.ServiceSpec{
			Annotations: dockerswarm.Annotations{Name: "app", Labels: map[string]string{swarmrollout.TokenLabel: "receipt"}},
			Mode:        dockerswarm.ServiceMode{Replicated: &dockerswarm.ReplicatedService{}},
		},
		ServiceStatus: &dockerswarm.ServiceStatus{DesiredTasks: 1},
	}
	created := time.Unix(100, 0)
	failed := dockerswarm.Task{
		ServiceID: id, Slot: 1, Meta: dockerswarm.Meta{CreatedAt: created},
		Status: dockerswarm.TaskStatus{State: dockerswarm.TaskStateRejected},
	}
	newAttempt := dockerswarm.Task{
		ServiceID: id, Slot: 1, Meta: dockerswarm.Meta{CreatedAt: created.Add(time.Second)},
		Status: dockerswarm.TaskStatus{State: dockerswarm.TaskStatePreparing},
	}
	mode := make(chan string, 1)
	mode <- "task"
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := <-mode
		mode <- current
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("API-Version", "1.51")
		var response any
		switch {
		case r.URL.Path == "/_ping":
			return
		case strings.HasSuffix(r.URL.Path, "/services"):
			if r.URL.Query().Get("status") != "true" || !strings.Contains(r.URL.Query().Get("filters"), id) {
				t.Errorf("expected service ID filter and status, query = %s", r.URL.RawQuery)
			}
			observed := service
			if current == "completed-with-failure" {
				observed.UpdateStatus = &dockerswarm.UpdateStatus{State: dockerswarm.UpdateStateCompleted, StartedAt: &created}
			}
			if current == "succeeded" {
				observed.ServiceStatus = &dockerswarm.ServiceStatus{RunningTasks: 1, DesiredTasks: 1}
			}
			response = []dockerswarm.Service{observed}
		case strings.HasSuffix(r.URL.Path, "/tasks"):
			if !strings.Contains(r.URL.Query().Get("filters"), id) {
				t.Errorf("tasks not scoped to service, query = %s", r.URL.RawQuery)
			}
			if current == "retry" {
				response = []dockerswarm.Task{newAttempt, failed}
			} else {
				response = []dockerswarm.Task{failed}
			}
		default:
			t.Errorf("unexpected Engine request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	defer engine.Close()
	dockerClient, err := client.NewClientWithOpts(client.WithHost(strings.Replace(engine.URL, "http://", "tcp://", 1)), client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatal(err)
	}
	defer dockerClient.Close()
	svc := &Service{svc: pkgSwarm.NewSwarmService(dockerClient, nil)}
	for _, tc := range []struct{ mode, state, reason string }{
		{"task", "failed", "task"}, {"retry", "rolling", ""}, {"succeeded", "succeeded", ""},
		{"completed-with-failure", "failed", "task"},
	} {
		<-mode
		mode <- tc.mode
		got, err := svc.ServiceDeployment(t.Context(), id, DeploymentQuery{Token: "receipt", WaitForUpdate: tc.mode == "completed-with-failure"})
		if err != nil || got.Deployment.State != tc.state || got.Deployment.Reason != tc.reason {
			t.Fatalf("mode %s: status = %+v, error = %v", tc.mode, got, err)
		}
	}
}
