package docker

// SwarmTaskIdentity 是 Docker 引擎附在 Swarm 任务容器上的标识。
type SwarmTaskIdentity struct {
	ServiceID string `json:"serviceID"`
	TaskID    string `json:"taskID"`
	NodeID    string `json:"nodeID"`
}

// SwarmTaskIdentityFromLabels 提取完整的任务标识。
func SwarmTaskIdentityFromLabels(labels map[string]string) *SwarmTaskIdentity {
	task := SwarmTaskIdentity{
		ServiceID: labels["com.docker.swarm.service.id"],
		TaskID:    labels["com.docker.swarm.task.id"],
		NodeID:    labels["com.docker.swarm.node.id"],
	}
	if task.ServiceID == "" || task.TaskID == "" || task.NodeID == "" {
		return nil
	}
	return &task
}
