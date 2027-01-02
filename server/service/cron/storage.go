package cron

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rehiy/libgo/jsonl"

	"isrvd/pkgs/cstore"
	"isrvd/server/config"
)

const (
	// cronLogRetainDays 日志保留天数
	cronLogRetainDays = 3
	// cronLogChannel 异步写入队列长度
	cronLogChannel = 256
	// maxStoredJobOutputBytes 单条任务输出的最大持久化字节数
	maxStoredJobOutputBytes = 4 << 20
	// jobOutputTruncatedMark 输出超限时追加的截断标记
	jobOutputTruncatedMark = "\n[output truncated]\n"
)

// cronLogNaming 日志文件命名规则：YYYY-MM-DD.jsonl
var cronLogNaming = jsonl.Naming{Suffix: ".jsonl"}

// JobLog 任务执行日志。
type JobLog struct {
	RunID     string    `json:"runId"`           // 执行 ID
	JobID     string    `json:"jobId"`           // 所属任务 ID
	JobName   string    `json:"jobName"`         // 任务名称（冗余，便于展示）
	StartTime time.Time `json:"startTime"`       // 开始时间
	EndTime   time.Time `json:"endTime"`         // 结束时间
	Duration  int64     `json:"duration"`        // 耗时（毫秒）
	Success   bool      `json:"success"`         // 是否执行成功
	Output    string    `json:"output"`          // 标准输出与标准错误合并
	Error     string    `json:"error,omitempty"` // 错误信息（失败时非空）
}

// Store 负责计划任务配置和执行日志的存储。
//
// 任务配置：cron-list.yml（yaml，存储后端见 config.OpenData）
// 执行日志：rootDirectory/cron/YYYY-MM-DD.jsonl （所有任务合并、按天滚动）
type Store struct {
	ts       *cstore.TypedStore[[]*Job]
	rootDir  string // 创建该服务代际时的根目录
	database string // 持久化任务库身份
	dataDir  string // 创建该服务代际时解析出的日志目录，同时用作共享日志键

	runtime   *Runtime
	logStore  *jsonl.Store
	closeOnce sync.Once
	closeErr  error
}

// taskFile 是任务定义在数据目录中的文件名。
const taskFile = "cron-list.yml"

// newStore 打开任务存储与执行日志。
func newStore(rootDir string, runtime *Runtime) *Store {
	ts, database, err := config.OpenDataWithIdentityAt[[]*Job](taskFile, rootDir)
	if err != nil {
		logger.Warn("Cron config store init failed", "dir", rootDir, "error", err)
	}
	s := &Store{
		ts:       ts,
		rootDir:  rootDir,
		database: database,
		runtime:  runtime,
	}
	logDir := filepath.Join(rootDir, "cron")
	s.dataDir, err = cstore.CanonicalDirectory(logDir)
	if err == nil {
		s.logStore, err = runtime.acquireLogs(s.dataDir)
	}
	if err != nil {
		logger.Warn("Cron log store init failed", "dir", logDir, "error", err)
	}
	return s
}

// sharedLogStore 是带引用计数的日志存储，供同一数据库的多个服务实例共用。
type sharedLogStore struct {
	store   *jsonl.Store
	refs    int
	closing chan struct{}
}

// acquireLogs 获取目录共享的日志存储并增加引用，正在关闭时等待其完成后重新打开。
func (r *Runtime) acquireLogs(dir string) (*jsonl.Store, error) {
	r.logsMu.Lock()
	for shared := r.logs[dir]; shared != nil; shared = r.logs[dir] {
		if shared.closing != nil {
			closing := shared.closing
			r.logsMu.Unlock()
			<-closing
			r.logsMu.Lock()
			continue
		}
		shared.refs++
		r.logsMu.Unlock()
		return shared.store, nil
	}
	defer r.logsMu.Unlock()
	store, err := jsonl.New(dir, cronLogNaming,
		jsonl.WithBufferSize(4096),
		jsonl.WithFlushInterval(time.Second),
		jsonl.WithAsync(cronLogChannel),
	)
	if err != nil {
		return nil, err
	}
	if r.logs == nil {
		r.logs = make(map[string]*sharedLogStore)
	}
	r.logs[dir] = &sharedLogStore{store: store, refs: 1}
	return store, nil
}

// releaseLogs 释放日志存储引用，最后一个引用释放时关闭。
func (r *Runtime) releaseLogs(dir string) error {
	r.logsMu.Lock()
	shared := r.logs[dir]
	shared.refs--
	if shared.refs > 0 {
		r.logsMu.Unlock()
		return nil
	}
	shared.closing = make(chan struct{})
	r.logsMu.Unlock()

	err := shared.store.Close()
	r.logsMu.Lock()
	delete(r.logs, dir)
	close(shared.closing)
	r.logsMu.Unlock()
	return err
}

// JobLoad 从 cron-list.yml 加载任务列表，WorkDir 转为绝对路径。
func (s *Store) JobLoad(ctx context.Context) ([]*Job, error) {
	if s.ts == nil {
		return nil, fmt.Errorf("cron: 配置存储未初始化")
	}
	raw, err := s.ts.Get(ctx)
	if err != nil || raw == nil {
		return nil, err
	}
	jobs := make([]*Job, 0, len(raw))
	for _, job := range raw {
		if job == nil {
			logger.Warn("Skip nil cron job")
			continue
		}
		cp := *job
		cp.WorkDir = config.PathToAbs(job.WorkDir, s.rootDir)
		jobs = append(jobs, &cp)
	}
	return jobs, nil
}

// JobSave 将任务列表写入 cron-list.yml，WorkDir 还原为相对路径。
func (s *Store) JobSave(ctx context.Context, jobs []*Job) error {
	if s.ts == nil {
		return fmt.Errorf("cron: 配置存储未初始化")
	}

	// 构造副本并还原相对路径，由 service 锁保护业务更新，cstore 检查持久化基线
	snapshot := make([]*Job, 0, len(jobs))
	for _, job := range jobs {
		if job == nil {
			continue
		}
		cp := *job
		cp.WorkDir = config.PathToRel(job.WorkDir, s.rootDir)
		snapshot = append(snapshot, &cp)
	}

	logger.Debug("Save cron jobs", "key", taskFile, "count", len(jobs))
	return s.ts.Set(ctx, snapshot)
}

// AppendJobLog 将任务执行日志追加到 cron/YYYY-MM-DD.jsonl。
func (s *Store) AppendJobLog(entry *JobLog) {
	if entry == nil || entry.JobID == "" {
		return
	}
	if s.logStore == nil {
		return
	}
	snapshot := *entry
	snapshot.Output = truncateJobOutput(snapshot.Output)
	if err := s.logStore.Append(&snapshot); err != nil {
		logger.Warn("写入计划任务日志失败", "error", err)
	}
}

// JobLogLoad 按 jobID 倒序读取最近 limit 条执行日志。
func (s *Store) JobLogLoad(id string, limit int) []*JobLog {
	if id == "" || limit <= 0 {
		return nil
	}
	if s.logStore == nil {
		return nil
	}

	filter := jsonl.StrEq("jobId", id)
	entries, err := s.logStore.DecodeTailDays[JobLog](cronLogRetainDays, limit, filter)
	if err != nil {
		logger.Warn("读取计划任务日志失败", "error", err)
		return nil
	}
	result := make([]*JobLog, len(entries))
	for i := range entries {
		result[i] = &entries[i]
	}
	return result
}

// CleanOld 清理超过保留天数的日志文件
func (s *Store) CleanOld() {
	if s.logStore == nil {
		return
	}
	if err := jsonl.CleanOlderThan(s.dataDir, cronLogNaming, cronLogRetainDays); err != nil {
		logger.Warn("清理计划任务日志失败", "error", err)
	}
}

// Close 释放本代日志存储引用；最后一个持有者关闭文件并刷盘。
func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		if s.logStore != nil {
			s.closeErr = s.runtime.releaseLogs(s.dataDir)
		}
	})
	return s.closeErr
}

// ─── 辅助函数 ───

// truncateJobOutput 按字节上限截断任务输出，不切断 UTF-8 字符。
func truncateJobOutput(value string) string {
	value = strings.ToValidUTF8(value, "?")
	if len(value) <= maxStoredJobOutputBytes {
		return value
	}
	end := maxStoredJobOutputBytes - len(jobOutputTruncatedMark)
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + jobOutputTruncatedMark
}
