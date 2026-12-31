package docker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/rehiy/libgo/logman"
)

// maxLogSnapshotBytes 是一次日志快照的总字节上限。
const maxLogSnapshotBytes int64 = 4 << 20

// errLogSnapshotFull 用于在快照达到上限时中断读取，不会返回给调用方。
var errLogSnapshotFull = errors.New("日志快照已达到上限")

// ContainerLogs 获取容器日志快照。
func (s *DockerService) ContainerLogs(ctx context.Context, id, tail string) ([]string, error) {
	// 获取容器信息以判断是否为 TTY 模式
	info, err := s.client.ContainerInspect(ctx, id)
	if err != nil {
		logman.Error("Inspect container for logs failed", "id", id, "error", err)
		return nil, err
	}

	reader, err := s.client.ContainerLogs(ctx, id, LogOptions(tail, false))
	if err != nil {
		logman.Error("Get container logs failed", "id", id, "error", err)
		return nil, err
	}
	defer reader.Close()

	logs, err := LogSnapshotRead(reader, info.Config != nil && info.Config.Tty)
	if err != nil {
		logman.Error("Read container logs failed", "id", id, "error", err)
		return nil, err
	}
	return logs, nil
}

// logSnapshotWriter 按写入分段收集日志，总量不超过 remaining。
type logSnapshotWriter struct {
	logs      []string
	remaining int64
}

// Write 写满后返回 errLogSnapshotFull 以停止读取。
func (w *logSnapshotWriter) Write(p []byte) (int, error) {
	n := int(min(int64(len(p)), w.remaining))
	if n > 0 {
		w.logs = append(w.logs, string(p[:n]))
		w.remaining -= int64(n)
	}
	if n < len(p) {
		return n, errLogSnapshotFull
	}
	return n, nil
}

// LogSnapshotRead 读取默认大小限制的 Docker 日志快照，供容器与 Swarm 共用。
func LogSnapshotRead(reader io.Reader, tty bool) ([]string, error) {
	return readLogSnapshot(reader, tty, maxLogSnapshotBytes)
}

// ContainerLogsStream 实时转发容器日志到 writer。
// writer 可选实现 WriteEvent 以区分错误事件与普通日志。
func (s *DockerService) ContainerLogsStream(ctx context.Context, w io.Writer, id, tail string) {
	info, err := s.client.ContainerInspect(ctx, id)
	if err != nil {
		if ctx.Err() == nil {
			logman.Error("Inspect container for logs stream failed", "id", id, "error", err)
			LogErrorWrite(w, "获取容器信息失败: "+err.Error())
		}
		return
	}

	reader, err := s.client.ContainerLogs(ctx, id, LogOptions(tail, true))
	if err != nil {
		if ctx.Err() == nil {
			logman.Error("Start container logs stream failed", "id", id, "error", err)
			LogErrorWrite(w, "获取容器日志失败: "+err.Error())
		}
		return
	}
	if err := LogStream(ctx, w, reader, info.Config != nil && info.Config.Tty, id); err != nil {
		logman.Warn("Container logs stream stopped with error", "id", id, "error", err)
	}
}

// logEventWriter 由支持带事件名推送的响应写入器实现。
type logEventWriter interface {
	WriteEvent(event, data string) error
}

// LogStream 转发 Docker 日志，支持事件的 writer 额外收到心跳及结束或错误事件。
// tty 为 true 时直接复制文本，否则使用 Docker 多路复用帧格式解码；上下文取消不作为错误返回。
func LogStream(ctx context.Context, w io.Writer, reader io.ReadCloser, tty bool, id string) error {
	if ctx.Err() != nil {
		_ = reader.Close()
		return nil
	}

	events, _ := w.(logEventWriter)
	var heartbeat <-chan time.Time
	if events != nil {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		heartbeat = ticker.C
	}
	errCh := make(chan error)
	go func() { errCh <- copyLogs(w, reader, tty) }()
	for {
		select {
		case err := <-errCh:
			_ = reader.Close()
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				if events != nil {
					LogErrorWrite(w, err.Error())
				}
				return err
			}
			if events != nil {
				_ = events.WriteEvent("end", "done")
			}
			return nil
		case <-ctx.Done():
			_ = reader.Close()
			// 等复制退出后再返回，避免仍有写操作使用响应。
			<-errCh
			return nil
		case <-heartbeat:
			if ctx.Err() == nil {
				if err := events.WriteEvent("heartbeat", "ping"); err != nil {
					logman.Warn("Failed to send heartbeat", "id", id, "error", err)
				}
			}
		}
	}
}

// Docker 错误可能含有换行，不能将其作为 SSE 字段写入。
var logErrorText = strings.NewReplacer("\r", `\r`, "\n", `\n`)

// LogErrorWrite 将日志读取错误写为 SSE error 事件，普通 writer 使用文本格式。
func LogErrorWrite(w io.Writer, message string) {
	if events, ok := w.(logEventWriter); ok {
		_ = events.WriteEvent("error", logErrorText.Replace(message))
	} else {
		_, _ = io.WriteString(w, "["+message+"]\n")
	}
}

// LogOptions 统一 Docker 容器和 Swarm 服务的日志请求选项。
func LogOptions(tail string, follow bool) container.LogsOptions {
	return container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       cmp.Or(tail, "100"),
		Follow:     follow,
		Timestamps: true,
	}
}

// ─── 辅助函数 ───

// copyLogs 供日志快照和实时流共用：TTY 输出直接复制，非 TTY 输出按 Docker 多路复用帧解码。
// stdcopy.StdCopy 会把不完整的帧当作正常结束，这里显式区分帧边界 EOF 和帧内截断。
func copyLogs(w io.Writer, reader io.Reader, tty bool) error {
	if tty {
		_, err := io.Copy(w, reader)
		return err
	}

	// Docker 帧头共 8 字节：首字节为流类型，最后 4 字节为大端编码的正文长度。
	var header [8]byte
	var frame bytes.Buffer
	for {
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			// 尚未读到新帧头时的 EOF 才是正常结束；读到部分帧头时 ReadFull 返回 ErrUnexpectedEOF。
			if err == io.EOF {
				return nil
			}
			return err
		}
		stream := stdcopy.StdType(header[0])
		switch stream {
		case stdcopy.Stdin, stdcopy.Stdout, stdcopy.Stderr, stdcopy.Systemerr:
		default:
			return fmt.Errorf("unrecognized Docker log stream: %d", stream)
		}

		// 正文读满后才转发，避免输出半帧；缓冲随实际读入的数据增长。
		frame.Reset()
		size := int64(binary.BigEndian.Uint32(header[4:]))
		if _, err := io.CopyN(&frame, reader, size); err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if stream == stdcopy.Systemerr {
			return fmt.Errorf("error from daemon in stream: %s", frame.Bytes())
		}
		if _, err := frame.WriteTo(w); err != nil {
			return err
		}
	}
}

// readLogSnapshot 读取日志，达到 limit 字节后截断并附加提示。
func readLogSnapshot(reader io.Reader, tty bool, limit int64) ([]string, error) {
	if limit < 0 {
		return nil, fmt.Errorf("日志读取上限不能为负数")
	}
	writer := &logSnapshotWriter{remaining: limit}
	err := copyLogs(writer, reader, tty)
	truncated := errors.Is(err, errLogSnapshotFull)
	if err != nil && !truncated {
		return nil, err
	}
	logs := writer.logs
	if tty && len(logs) > 1 {
		logs = []string{strings.Join(logs, "")}
	}
	if truncated {
		logs = append(logs, fmt.Sprintf("\n[output truncated at %d bytes]\n", limit))
	}
	return logs, nil
}
