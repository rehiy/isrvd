package compose

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/docker/docker/api/types/swarm"
)

// SwarmDeployment 指向本次实际创建或更新的服务，不包含未变更或已移除的服务。
type SwarmDeployment struct {
	Services []SwarmDeploymentService `json:"services"` // 空列表表示没有需要观察的服务
}

type SwarmDeploymentService struct {
	ID             string `json:"id"`                       // 完整服务 ID
	Name           string `json:"name"`                     // 服务名称
	Token          string `json:"token"`                    // 变更关联标识，不是访问凭据
	WaitForUpdate  bool   `json:"waitForUpdate,omitempty"`  // 任务模板变化，必须观察新一轮滚动更新
	PreviousToken  string `json:"previousToken,omitempty"`  // 更新前的关联标识，用于识别 Swarm 自动回滚
	PreviousUpdate string `json:"previousUpdate,omitempty"` // 上一轮更新开始时间，用于排除旧状态
}

func newSwarmDeployment() *SwarmDeployment {
	return &SwarmDeployment{Services: []SwarmDeploymentService{}}
}

func swarmDeploymentToken(spec *swarm.ServiceSpec) (string, error) {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", fmt.Errorf("生成更新标识失败: %w", err)
	}
	token := hex.EncodeToString(data[:])
	if spec.Labels == nil {
		spec.Labels = make(map[string]string)
	}
	spec.Labels[swarmUpdateTokenLabel] = token
	return token, nil
}
