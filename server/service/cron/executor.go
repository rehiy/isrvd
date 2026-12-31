package cron

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/docker/docker/api/types/mount"
	"github.com/rehiy/libgo/command"
	"github.com/rehiy/libgo/strutil"
	"github.com/robfig/cron/v3"

	"isrvd/pkgs/docker"
)

// jobOutputBuffer 是有上限的任务输出缓冲。
type jobOutputBuffer struct {
	buf       bytes.Buffer
	truncated bool
}

// Write 超出上限后仍报告写入成功，避免中断任务。
func (b *jobOutputBuffer) Write(p []byte) (int, error) {
	remaining := maxStoredJobOutputBytes - b.buf.Len()
	if remaining > 0 {
		keep := min(len(p), remaining)
		_, _ = b.buf.Write(p[:keep])
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

// String 返回已保留的输出，发生截断时附加标记。
func (b *jobOutputBuffer) String() string {
	value := b.buf.String()
	if b.truncated {
		value += jobOutputTruncatedMark
	}
	return truncateJobOutput(value)
}

// taskKey 标识一个任务；不同数据库中的任务 ID 可能相同。
type taskKey struct {
	database string
	id       string
}

// jobRun 固定任务副本和接受它的执行器，跨代时仍使用原 Docker、日志和通知配置。
type jobRun struct {
	key      taskKey
	job      *Job
	executor *Service
	ctx      context.Context
	cancel   context.CancelFunc
}

// runJob 执行指定调度条目的任务。
func (s *Service) runJob(id string, entryID *cron.EntryID) {
	run, err := s.prepareRun(id, entryID)
	if errors.Is(err, ErrJobRunning) {
		logger.Info("Cron job skipped because previous run is active", "id", id)
		return
	}
	if err == nil {
		run.execute()
	}
}

// prepareRun 接受当前代的任务，并在同一任务库的所有代际间防重。
func (s *Service) prepareRun(id string, entryID *cron.EntryID) (*jobRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fmt.Errorf("cron scheduler stopped")
	}
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	job, ok := s.jobs[id]
	if !ok {
		return nil, fmt.Errorf("job not found: %s", id)
	}
	if entryID != nil && s.entries[id] != *entryID {
		return nil, errors.New("cron entry replaced")
	}
	ctx, cancel := context.WithCancel(s.ctx)
	run := &jobRun{
		key:      taskKey{database: s.store.database, id: id},
		job:      cloneJob(job),
		executor: s,
		ctx:      ctx,
		cancel:   cancel,
	}
	if _, running := s.runtime.active.LoadOrStore(run.key, run); running {
		cancel()
		return nil, ErrJobRunning
	}
	s.workers.Add(1)
	return run, nil
}

// finish 结束本次执行并释放任务占用。
func (run *jobRun) finish() {
	run.cancel()
	s := run.executor
	if s.runtime.active.CompareAndDelete(run.key, run) {
		s.workers.Done()
	}
}

// execute 执行任务并记录日志。
func (run *jobRun) execute() {
	defer run.finish()
	s, ctx, job := run.executor, run.ctx, run.job

	start := time.Now()
	logger.Info("Cron job running", "id", job.ID, "name", job.Name)

	var output string
	var err error

	if job.Type == "DOCKER_TMP" || job.Type == "DOCKER_CTR" {
		output, err = s.runDockerJob(ctx, job)
	} else {
		output, err = runLocalJob(ctx, job)
	}

	end := time.Now()
	serviceCanceled := errors.Is(err, context.Canceled) && s.ctx.Err() != nil

	entry := &JobLog{
		RunID:     strutil.NewString(),
		JobID:     job.ID,
		JobName:   job.Name,
		StartTime: start,
		EndTime:   end,
		Duration:  end.Sub(start).Milliseconds(),
		Success:   err == nil,
		Output:    output,
	}
	if err != nil {
		entry.Error = err.Error()
		logger.Warn("Cron job failed", "id", job.ID, "name", job.Name, "error", err)
	} else {
		logger.Info("Cron job done", "id", job.ID, "name", job.Name, "duration", entry.Duration)
	}

	s.store.AppendJobLog(entry)
	if err != nil && !serviceCanceled {
		s.failureNotify(entry.JobID, entry.JobName, entry.RunID, entry.Duration)
	}
}

// runDockerJob 执行 DOCKER_TMP / DOCKER_CTR 类型任务
func (s *Service) runDockerJob(ctx context.Context, job *Job) (string, error) {
	if s.docker == nil {
		return "", fmt.Errorf("Docker 服务未启用，无法执行该类型任务")
	}
	switch job.Type {
	case "DOCKER_TMP":
		vols := parseVolumeLines(job.Volumes)
		return s.docker.ContainerRunScript(ctx, docker.ScriptRunOptions{
			Image:      job.Image,
			Shell:      "/bin/sh",
			Script:     job.Content,
			Timeout:    job.Timeout,
			Mounts:     vols,
			NamePrefix: "cron",
			ScriptName: "isrvd-cron-script.sh",
		})
	case "DOCKER_CTR":
		return s.docker.ContainerExecRun(ctx, job.Container, "/bin/sh", job.Content, job.Timeout)
	}
	return "", fmt.Errorf("未知的 Docker 任务类型: %s", job.Type)
}

// ─── 辅助函数 ───

// normalizeScriptContent 统一脚本换行符，Windows 使用 CRLF，其余使用 LF。
func normalizeScriptContent(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	if runtime.GOOS == "windows" {
		content = strings.ReplaceAll(content, "\n", "\r\n")
	}
	return content
}

// runLocalJob 在本机执行脚本任务，超时后终止。
func runLocalJob(parent context.Context, job *Job) (string, error) {
	ctx := parent
	var cancel context.CancelFunc
	if job.Timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, time.Duration(job.Timeout)*time.Second)
		defer cancel()
	}

	var bin string
	var args []string
	var scriptPattern string
	switch job.Type {
	case "BAT":
		scriptPattern = "isrvd-cron-*.bat"
		bin, args = command.GetShell("cmd"), []string{"/c", "CALL"}
	case "POWERSHELL":
		scriptPattern = "isrvd-cron-*.ps1"
		bin, args = command.GetShell("powershell"), []string{"-File"}
	case "SHELL":
		if strings.HasPrefix(job.Content, "#!/") {
			scriptPattern = "isrvd-cron-*"
		} else {
			bin, args = command.DefaultShell(), []string{"-c", job.Content}
		}
	case "EXEC":
		fields := strings.Fields(job.Content)
		if len(fields) == 0 {
			return "", fmt.Errorf("执行命令不能为空")
		}
		bin, args = fields[0], fields[1:]
	default:
		return "", fmt.Errorf("unsupported script type: %s", job.Type)
	}

	if scriptPattern != "" {
		path, err := writeTempScript(scriptPattern, job.Content)
		if err != nil {
			return "", err
		}
		defer os.Remove(path)
		if job.Type == "SHELL" {
			if err := os.Chmod(path, 0700); err != nil {
				return "", err
			}
			bin = path
		} else {
			args = append(args, path)
		}
	}

	workDir := job.WorkDir
	if workDir == "" {
		workDir = filepath.Dir(bin)
	}
	cmd := command.NewCommand(ctx, bin, args, workDir)
	cmd.WaitDelay = 5 * time.Second
	output := &jobOutputBuffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	err := cmd.Run()
	if ctx.Err() != nil {
		return output.String(), ctx.Err()
	}
	return output.String(), err
}

// writeTempScript 将脚本写入临时文件并返回路径，由调用方删除。
func writeTempScript(pattern, content string) (string, error) {
	file, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	_, err = file.WriteString(normalizeScriptContent(content))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

// parseVolumeLines 将换行分隔的 /host:/container[:ro] 字符串转为 Docker mount 列表
func parseVolumeLines(s string) []mount.Mount {
	var result []mount.Mount
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 2 {
			continue
		}
		vol := mount.Mount{
			Type:   mount.TypeBind,
			Source: parts[0],
			Target: parts[1],
		}
		if len(parts) == 3 && strings.Contains(parts[2], "ro") {
			vol.ReadOnly = true
		}
		result = append(result, vol)
	}
	return result
}
