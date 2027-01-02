package compose

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/compose"
	"isrvd/pkgs/docker"
)

// DockerDeploy 部署新的 Docker Compose 项目。
func (s *Service) DockerDeploy(ctx context.Context, req DeployRequest) (*DeployResult, error) {
	if err := s.beginDeployment(ctx); err != nil {
		return nil, err
	}
	defer s.deploymentMu.Unlock()
	result, err := s.projectDeploy(ctx, req, "Restore compose env after failed deploy", func(project *types.Project) (_ []string, resultErr error) {
		specs, err := dockerCreateSpecs(project)
		if err != nil {
			return nil, err
		}
		if err := s.dockerCheckNames(ctx, specs, nil); err != nil {
			return nil, err
		}
		if err := s.imagesEnsure(ctx, project, req.ForcePull); err != nil {
			return nil, err
		}
		networks, err := s.ensureNetworks(ctx, project, "bridge")
		defer s.rollbackNetworks(ctx, networks, &resultErr)
		if err != nil {
			return nil, err
		}
		return s.dockerServicesCreate(ctx, specs)
	})
	if err == nil {
		logman.Info("Compose deployed", "name", result.ProjectName, "dir", result.InstallDir)
		s.historyFinish(ctx, "docker", result.ProjectName, "deploy", true)
	}
	return result, err
}

// DockerInspect 读取项目 Compose 配置；forceRuntime 为 true 时跳过落盘文件，直接从运行态反推。
func (s *Service) DockerInspect(ctx context.Context, name string, forceRuntime bool) (*ConfigDetail, error) {
	if err := compose.ProjectNameValidate(name); err != nil {
		return nil, err
	}
	root := s.docker.ContainerRoot()
	if root == "" {
		return nil, fmt.Errorf("未配置容器数据根目录")
	}

	projectName := s.dockerProjectName(ctx, name, root)
	var standaloneID string
	detail, err := inspectComposeConfig(filepath.Join(root, projectName), projectName, forceRuntime, func(envContent string) (string, error) {
		if content, ok, err := s.dockerProjectContent(ctx, projectName, root, envContent); ok || err != nil {
			return content, err
		}

		info, err := s.docker.ContainerInspect(ctx, name)
		if err != nil {
			return "", fmt.Errorf("compose 文件不存在且读取运行态失败: %w", err)
		}
		compose.DockerOverlayFilter(ctx, s.docker.NetworkInspect, info)
		content, err := compose.DockerInspectYAML(ctx, info, s.docker.ImageConfig, filepath.Join(root, name), envContent)
		if err != nil {
			return "", err
		}
		if info.Config.Labels[compose.ComposeProjectLabel] == "" {
			standaloneID = info.ID
		}
		return generatedHeader + content, nil
	})
	if err == nil {
		detail.standaloneID = standaloneID
	}
	return detail, err
}

// DockerRedeploy 重建 Docker Compose 项目。
// 部分更新：提交哪个字段就改哪个字段，未提交的字段保持不变。
// - ServiceName+Image：仅更新指定服务镜像后重建
// - Content：替换 compose.yml 后重建
// - EnvContent：替换 .env（空串即清空）后重建
func (s *Service) DockerRedeploy(ctx context.Context, name string, req RedeployRequest) (result *DeployResult, resultErr error) {
	if err := s.beginDeployment(ctx); err != nil {
		return nil, err
	}
	defer s.deploymentMu.Unlock()
	if err := compose.ProjectNameValidate(name); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}

	current, err := s.DockerInspect(ctx, name, false)
	if err != nil {
		return nil, err
	}
	name = current.ProjectName
	installDir := filepath.Join(s.docker.ContainerRoot(), name)
	content, project, err := s.resolveRedeployContent(ctx, name, installDir, current.Content, req)
	if err != nil {
		return nil, err
	}
	specs, err := dockerCreateSpecs(project)
	if err != nil {
		return nil, err
	}
	previous, err := s.dockerPreviousContainers(ctx, current)
	if err != nil {
		return nil, err
	}
	if err := s.dockerCheckNames(ctx, specs, previous); err != nil {
		return nil, err
	}
	if err := s.reuseAnonymousVolumes(ctx, specs, previous); err != nil {
		return nil, err
	}
	if err := s.imagesEnsure(ctx, project, req.ForcePull); err != nil {
		return nil, err
	}
	if err := s.historyBegin(ctx, "docker", name, current); err != nil {
		return nil, err
	}
	defer func() { s.historyFinish(ctx, "docker", name, "redeploy", resultErr == nil) }()

	networks, err := s.ensureNetworks(ctx, project, "bridge")
	defer s.rollbackNetworks(ctx, networks, &resultErr)
	if err != nil {
		return nil, err
	}

	removed, err := s.dockerRemovePrevious(ctx, previous)
	if err != nil {
		return nil, wrapRedeployError(ctx, err, rollbackResult(ctx, "容器", s.dockerRestore(ctx, removed)))
	}

	rollback := func(err error) error {
		fileErr, envErr := current.restore(installDir)
		runtimeErr := s.dockerRestore(ctx, removed)
		return wrapRedeployError(ctx, err,
			rollbackResult(ctx, compose.ComposeFileName, fileErr),
			rollbackResult(ctx, compose.EnvFileName, envErr),
			rollbackResult(ctx, "容器", runtimeErr),
		)
	}
	if err := compose.EnvApply(installDir, req.EnvContent); err != nil {
		return nil, rollback(err)
	}
	if err := compose.ProjectSave(content, installDir); err != nil {
		return nil, rollback(err)
	}
	items, err := s.dockerServicesCreate(ctx, specs)
	if err != nil {
		return nil, rollback(err)
	}

	logman.Info("Compose redeployed", "name", name)
	return &DeployResult{ProjectName: name, Items: items, InstallDir: installDir}, nil
}

// dockerCheckNames 预检容器名称是否被项目以外的容器占用。
func (s *Service) dockerCheckNames(ctx context.Context, specs []compose.DockerCreateSpec, previous []container.InspectResponse) error {
	owned := make(map[string]bool, len(previous))
	for _, item := range previous {
		owned[strings.TrimPrefix(item.Name, "/")] = true
	}
	for _, spec := range specs {
		if owned[spec.Name] {
			continue
		}
		_, err := s.docker.ContainerInspect(ctx, spec.Name)
		if err == nil {
			return fmt.Errorf("容器名称 %s 已被占用", spec.Name)
		}
		if !errdefs.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// dockerServicesCreate 按已预检的规格创建与启动容器，失败时清理本批创建的容器。
func (s *Service) dockerServicesCreate(ctx context.Context, specs []compose.DockerCreateSpec) (_ []string, resultErr error) {
	var created, items []string
	defer func() {
		if resultErr == nil || len(created) == 0 {
			return
		}
		cleanup, cancel := cleanupContext(ctx)
		defer cancel()
		for _, id := range slices.Backward(created) {
			if err := s.docker.ContainerAction(cleanup, id, "remove"); err != nil && !errdefs.IsNotFound(err) {
				resultErr = errors.Join(resultErr, fmt.Errorf("移除容器 %s 失败: %w", docker.ShortID(id), err))
			}
		}
	}()
	for _, spec := range specs {
		id, err := s.docker.ContainerCreate(ctx, spec.Name, spec.Config, spec.HostConfig, spec.NetworkingConfig)
		if err != nil {
			return nil, fmt.Errorf("创建容器 %s 失败: %w", spec.Name, err)
		}
		created = append(created, id)
		if err := s.docker.ContainerStart(ctx, id); err != nil {
			return nil, err
		}
		items = append(items, fmt.Sprintf("%s (%s)", spec.Name, docker.ShortID(id)))
	}
	return items, nil
}

// dockerProjectName 将容器名/项目名解析为真实 project 名。
// 优先查文件和标签；两者均未命中时，把 name 当容器名 inspect 并读取其 project 标签。
func (s *Service) dockerProjectName(ctx context.Context, name, root string) string {
	if root != "" {
		if _, err := os.Stat(filepath.Join(root, name, compose.ComposeFileName)); err == nil {
			return name
		}
	}
	if infos, err := s.docker.ContainerListByLabel(ctx, compose.ComposeProjectLabel, name); err == nil && len(infos) > 0 {
		return name
	}
	if info, err := s.docker.ContainerInspect(ctx, name); err == nil && info.ContainerJSONBase != nil && info.Config != nil {
		containerName := strings.TrimPrefix(info.Name, "/")
		if containerName == name {
			if projectName := info.Config.Labels[compose.ComposeProjectLabel]; projectName != "" {
				if err := compose.ProjectNameValidate(projectName); err == nil {
					return projectName
				}
				logman.Warn("Ignore invalid compose project label", "container", name, "project", projectName)
			}
		}
	}
	return name
}

// dockerProjectContent 由运行中的容器反推 compose 内容，没有对应容器时返回 false。
func (s *Service) dockerProjectContent(ctx context.Context, projectName, root string, envContent string) (string, bool, error) {
	infos, err := s.docker.ContainerListByLabel(ctx, compose.ComposeProjectLabel, projectName)
	if err != nil {
		return "", false, err
	}
	if len(infos) == 0 {
		return "", false, nil
	}

	compose.DockerOverlayFilter(ctx, s.docker.NetworkInspect, infos...)
	content, err := compose.DockerInspectsYAML(ctx, infos, s.docker.ImageConfig, projectName, filepath.Join(root, projectName), envContent)
	if err != nil {
		return "", true, err
	}
	return generatedHeader + content, true, nil
}

// ─── 辅助函数 ───

// dockerCreateSpecs 生成全部服务的容器创建参数，并拒绝重复的容器名称。
func dockerCreateSpecs(project *types.Project) ([]compose.DockerCreateSpec, error) {
	seen := make(map[string]bool, len(project.Services))
	specs := make([]compose.DockerCreateSpec, 0, len(project.Services))
	for _, svc := range project.Services {
		spec, err := compose.ServiceToDockerSpec(project, svc)
		if err != nil {
			return nil, fmt.Errorf("服务 %s 预检失败: %w", svc.Name, err)
		}
		if seen[spec.Name] {
			return nil, fmt.Errorf("重部署预检失败: 容器名称 %s 重复", spec.Name)
		}
		seen[spec.Name] = true
		specs = append(specs, spec)
	}
	return specs, nil
}
