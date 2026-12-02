package swarm

import (
	"context"
	"strings"

	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/swarm"

	"isrvd/server/internal/swarmrollout"
)

// DeploymentQuery identifies the Compose submission being observed.
type DeploymentQuery struct {
	Token          string
	WaitForUpdate  bool
	PreviousUpdate string
	PreviousToken  string
}

// DeploymentStatus reports scheduler convergence, not application health.
type DeploymentStatus struct {
	State   string `json:"state"`            // submitted, rolling, succeeded, failed, unknown
	Reason  string `json:"reason,omitempty"` // paused, rollback, task, superseded, unavailable, missing
	Running uint64 `json:"running"`          // Engine's running task count
	Desired uint64 `json:"desired"`          // Engine's expected task count
}

func (s *Service) ServiceDeployment(ctx context.Context, id string, query DeploymentQuery) (*ServiceDetail, error) {
	list, err := s.svc.Client().ServiceList(ctx, swarm.ServiceListOptions{
		Filters: filters.NewArgs(filters.Arg("id", id)),
		Status:  true,
	})
	if err != nil {
		return nil, err
	}
	for _, service := range list {
		if service.ID != id {
			continue
		}
		status := deploymentStatus(service, query)
		// An in-progress rollout can still be running older replicas. Inspect
		// task failures only on startup or after the orchestrator has finished.
		if status.State == "rolling" && status.Running < status.Desired &&
			(!query.WaitForUpdate || service.UpdateStatus != nil && service.UpdateStatus.State == swarm.UpdateStateCompleted) {
			tasks, err := s.svc.TaskList(ctx, service.ID)
			if err != nil {
				return nil, err
			}
			if taskStartupFailed(service, tasks) {
				status.State, status.Reason = "failed", "task"
			}
		}
		result := serviceDetailFromRaw(service, int(status.Running))
		result.Deployment = &status
		return result, nil
	}
	return &ServiceDetail{ID: id, Deployment: &DeploymentStatus{State: "unknown", Reason: "missing"}}, nil
}

func deploymentStatus(service swarm.Service, query DeploymentQuery) DeploymentStatus {
	var out DeploymentStatus
	if counts := service.ServiceStatus; counts != nil {
		out.Running, out.Desired = counts.RunningTasks, counts.DesiredTasks
	}
	update := service.UpdateStatus
	fresh := update != nil && swarmrollout.StartedAt(update) != "" && swarmrollout.StartedAt(update) != query.PreviousUpdate
	rollback := fresh && strings.HasPrefix(string(update.State), "rollback_")
	current := service.Spec.Labels[swarmrollout.TokenLabel]
	if current != query.Token {
		// SwarmKit restores the previous spec and can clear PreviousSpec.
		if rollback && query.WaitForUpdate && current == query.PreviousToken {
			out.State, out.Reason = "failed", "rollback"
		} else {
			out.State, out.Reason = "unknown", "superseded"
		}
		return out
	}
	if service.PreviousSpec != nil && service.PreviousSpec.Labels[swarmrollout.TokenLabel] == query.Token {
		out.State, out.Reason = "unknown", "superseded"
		return out
	}
	if fresh {
		switch update.State {
		case swarm.UpdateStatePaused:
			out.State, out.Reason = "failed", "paused"
			return out
		case swarm.UpdateStateRollbackStarted, swarm.UpdateStateRollbackPaused, swarm.UpdateStateRollbackCompleted:
			out.State, out.Reason = "failed", "rollback"
			return out
		case swarm.UpdateStateUpdating:
			out.State = "rolling"
			return out
		case swarm.UpdateStateCompleted:
		default:
			out.State, out.Reason = "unknown", "unavailable"
			return out
		}
	} else if query.WaitForUpdate && !(service.Spec.Mode.Replicated != nil && service.ServiceStatus != nil && out.Desired == 0 && out.Running == 0) {
		// Replica counts may still include the previous revision.
		out.State = "submitted"
		return out
	}
	if service.ServiceStatus == nil || service.Spec.Mode.Replicated == nil && service.Spec.Mode.Global == nil {
		out.State, out.Reason = "unknown", "unavailable"
	} else if out.Running == out.Desired && (out.Desired > 0 || service.Spec.Mode.Replicated != nil) {
		out.State = "succeeded"
	} else {
		out.State = "rolling"
	}
	return out
}

// Only the latest attempt per slot/node matters. Old terminal tasks commonly
// remain in the Swarm history after the scheduler has already replaced them.
func taskStartupFailed(service swarm.Service, tasks []swarm.Task) bool {
	type taskKey struct {
		slot int
		node string
	}
	latest := make(map[taskKey]swarm.Task)
	for _, task := range tasks {
		if task.ServiceID != service.ID {
			continue
		}
		key := taskKey{slot: task.Slot}
		if service.Spec.Mode.Global != nil {
			key.node = task.NodeID
		}
		if old, ok := latest[key]; !ok || task.CreatedAt.After(old.CreatedAt) ||
			task.CreatedAt.Equal(old.CreatedAt) && task.Version.Index > old.Version.Index {
			latest[key] = task
		}
	}
	for _, task := range latest {
		if task.Status.State == swarm.TaskStateRejected || task.Status.State == swarm.TaskStateFailed {
			return true
		}
	}
	return false
}
