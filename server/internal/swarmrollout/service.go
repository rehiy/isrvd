// Package swarmrollout shares Compose's deployment marker with the Swarm read path.
package swarmrollout

import (
	"reflect"
	"time"

	"github.com/docker/docker/api/types/swarm"
)

const TokenLabel = "io.isrvd.compose.update-token"

func StartedAt(status *swarm.UpdateStatus) string {
	if status == nil || status.StartedAt == nil {
		return ""
	}
	return status.StartedAt.UTC().Format(time.RFC3339Nano)
}

// RequiresUpdate indicates that existing tasks may be replaced. Scale-only
// changes are verified against the target task count instead.
func RequiresUpdate(before, after swarm.ServiceSpec) bool {
	return !reflect.DeepEqual(before.TaskTemplate, after.TaskTemplate) ||
		!reflect.DeepEqual(before.EndpointSpec, after.EndpointSpec)
}
