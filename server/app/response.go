package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/helper"
	"isrvd/server/i18n"
)

const (
	// maxEditableJSONBytes 是在线编辑请求体的上限；JSON 转义会使内容变长，因此高于文件本身的上限。
	maxEditableJSONBytes int64 = 32 << 20
	// editLimitMessage 是内容超出在线编辑上限时的提示。
	editLimitMessage = "文件超过在线编辑上限，请使用上传功能"
)

// APIResponse 通用API响应结构
type APIResponse struct {
	Success bool   `json:"success"`           // 请求是否成功
	Message string `json:"message,omitempty"` // 提示信息
	Payload any    `json:"payload,omitempty"` // 响应数据负载
}

// respondSuccess 返回成功响应
func respondSuccess(c *gin.Context, message string, data any) {
	c.JSON(http.StatusOK, APIResponse{
		Success: true,
		Message: translateResponse(c, message),
		Payload: data,
	})
}

// respondError 返回错误响应
func respondError(c *gin.Context, statusCode int, message string) {
	respondErrorPayload(c, statusCode, message, nil)
}

// respondErrorPayload 返回携带数据负载的错误响应，message 为空时使用通用提示。
func respondErrorPayload(c *gin.Context, statusCode int, message string, payload any) {
	if message == "" {
		message = "请求失败"
	}
	c.JSON(statusCode, APIResponse{
		Success: false,
		Message: translateResponse(c, message),
		Payload: payload,
	})
}

// respondBindError 把请求体超限映射为 413，其余绑定错误按 400 处理。
func respondBindError(c *gin.Context, err error, tooLargeMessage string) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		respondError(c, http.StatusRequestEntityTooLarge, tooLargeMessage)
		return
	}
	respondError(c, http.StatusBadRequest, err.Error())
}

// editableWriteBody 各文件后端共用的在线编辑写入请求。
type editableWriteBody struct {
	Path    string `json:"path" binding:"required"` // 文件路径
	Content string `json:"content"`                 // 文件内容
}

// bindEditableWrite 解析在线编辑写入请求，请求体或正文超限时已写出错误响应。
func bindEditableWrite(c *gin.Context) (editableWriteBody, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxEditableJSONBytes)
	var req editableWriteBody
	if err := c.ShouldBindJSON(&req); err != nil {
		respondBindError(c, err, editLimitMessage)
		return req, false
	}
	if int64(len(req.Content)) > helper.MaxEditableFileBytes {
		respondError(c, http.StatusRequestEntityTooLarge, editLimitMessage)
		return req, false
	}
	return req, true
}

// queryPath 读取各文件后端共用的必填 path 查询参数，缺失时已写出错误响应。
func queryPath(c *gin.Context) (string, bool) {
	path := c.Query("path")
	if path == "" {
		respondError(c, http.StatusBadRequest, "path 参数不能为空")
		return "", false
	}
	return path, true
}

// respondNotFoundError 把未找到映射为 404，其余按服务端错误处理。
func respondNotFoundError(c *gin.Context, err error, notFound error) {
	if errors.Is(err, notFound) {
		respondError(c, http.StatusNotFound, err.Error())
		return
	}
	respondError(c, http.StatusInternalServerError, err.Error())
}

// respondEditableReadError 处理各文件后端共用的在线编辑错误。
func respondEditableReadError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, helper.ErrTooLarge):
		respondError(c, http.StatusRequestEntityTooLarge, "文件超过在线编辑上限，请使用下载功能")
	case errors.Is(err, helper.ErrBinary):
		respondError(c, http.StatusUnsupportedMediaType, "文件不是文本文件，无法在线编辑")
	default:
		return false
	}
	return true
}

// respondResult 统一处理返回数据的 service 调用结果。
func respondResult(c *gin.Context, data any, err error) {
	respondResultMsg(c, "", data, err)
}

// respondResultMsg 与 respondResult 相同，但成功时携带自定义提示文案；
// 无数据负载的操作类接口 data 传 nil。
func respondResultMsg(c *gin.Context, message string, data any, err error) {
	if err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}
	respondSuccess(c, message, data)
}

// acceptsLogEventStream 匹配 EventSource 的 Accept；其他请求继续返回 JSON。
func acceptsLogEventStream(r *http.Request) bool {
	accept := r.Header.Values("Accept")
	return len(accept) == 1 && strings.EqualFold(strings.TrimSpace(accept[0]), "text/event-stream")
}

// logWriteTimeout 是向日志客户端单次写入的超时，防止慢连接占用资源。
const logWriteTimeout = 5 * time.Second

// respondLogStream 以 SSE 输出日志流，写入失败时取消 stream 的 context。
func respondLogStream(c *gin.Context, stream func(context.Context, io.Writer)) {
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	// Gin 的 Flush 不返回底层错误；写入仍经过 Gin，以保留响应状态。
	raw := http.ResponseWriter(c.Writer)
	if wrapper, ok := raw.(interface{ Unwrap() http.ResponseWriter }); ok {
		raw = wrapper.Unwrap()
	}
	w := &logEventWriter{writer: c.Writer, control: http.NewResponseController(raw), ctx: ctx, cancel: cancel}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	if w.send("") == nil {
		stream(ctx, w)
	}
}

// logEventWriter 把日志输出转换为 SSE 事件，可并发写入。
type logEventWriter struct {
	mu      sync.Mutex
	writer  gin.ResponseWriter
	control *http.ResponseController
	ctx     context.Context
	cancel  context.CancelFunc
	pending []byte
}

// Write 推送一段日志，末尾被截断的 UTF-8 字符留到下次写入。
func (w *logEventWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	if len(w.pending) != 0 {
		p = append(w.pending, p...)
	}
	end := len(p)
	// JSON 编码前只保留末尾尚未读完的 UTF-8 字符，最多三个字节。
	for i := end - 1; i >= 0 && end-i < utf8.UTFMax; i-- {
		if utf8.RuneStart(p[i]) {
			if !utf8.FullRune(p[i:]) {
				end = i
			}
			break
		}
	}
	if end != 0 {
		if err := w.sendText(p[:end]); err != nil {
			return 0, err
		}
	}
	w.pending = append(w.pending[:0], p[end:]...)
	return n, nil
}

// WriteEvent 发送具名事件；结束或出错前先输出尚未写出的残留字节。
func (w *logEventWriter) WriteEvent(event, data string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if (event == "end" || event == "error") && len(w.pending) != 0 {
		if err := w.sendText(w.pending); err != nil {
			return err
		}
		w.pending = nil
	}
	return w.send("event: " + event + "\ndata: " + data + "\n\n")
}

// sendText 将文本编码为一条 SSE data 帧。
func (w *logEventWriter) sendText(p []byte) error {
	data, _ := json.Marshal(string(p))
	return w.send("data: " + string(data) + "\n\n")
}

// send 写出并刷新一帧，失败时取消整个日志流。
func (w *logEventWriter) send(frame string) (err error) {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			w.cancel()
		}
	}()
	if err := w.control.SetWriteDeadline(time.Now().Add(logWriteTimeout)); err == nil {
		defer w.control.SetWriteDeadline(time.Time{})
	} else if !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := w.writer.WriteString(frame); err != nil {
		return err
	}
	return w.control.Flush()
}

// respondFileDownload 只在尚未提交响应时返回 JSON。部分传输保留长度，
// 由 HTTP 客户端检测响应体中断。
func respondFileDownload(c *gin.Context, name string, src io.ReadCloser, size int64, errorStatus int) {
	defer src.Close()
	if name != "" {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Length", strconv.FormatInt(size, 10))
	if err := copyDownload(c.Writer, src, size); err != nil {
		if c.Writer.Written() {
			logman.Warn("file download interrupted", "error", err)
			return
		}
		c.Header("Content-Length", "")
		c.Header("Content-Type", "")
		c.Header("Content-Disposition", "")
		respondError(c, errorStatus, err.Error())
	}
}

// ─── 辅助函数 ───

// translateResponse 按请求语言翻译响应文案，无请求时使用默认语言。
func translateResponse(c *gin.Context, message string) string {
	if c == nil || c.Request == nil {
		return i18n.Translate(i18n.Default, message)
	}
	return i18n.TC(c.Request.Context(), message)
}

// copyDownload 向客户端写出恰好 size 字节，源数据不足时返回错误。
func copyDownload(dst io.Writer, src io.Reader, size int64) error {
	if size == 0 {
		return nil
	}
	if stream, ok := src.(io.WriterTo); ok {
		// 保留 SFTP 的并发读取，同时遵守响应已经声明的长度。
		bounded := &downloadWriter{dst: dst, remaining: size}
		_, err := stream.WriteTo(bounded)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if bounded.remaining != 0 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	_, err := io.CopyN(dst, src, size)
	return err
}

// downloadWriter 最多写出 remaining 字节，避免下载期间文件增长导致超出 Content-Length。
type downloadWriter struct {
	dst       io.Writer
	remaining int64
}

// Write 写满后返回 io.EOF 以结束复制。
func (w *downloadWriter) Write(p []byte) (int, error) {
	if w.remaining == 0 {
		return 0, io.EOF
	}
	n, err := w.dst.Write(p[:min(int64(len(p)), w.remaining)])
	w.remaining -= int64(n)
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}
