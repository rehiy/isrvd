package apisix

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rehiy/libgo/logman"
)

// Client Apisix Admin API 客户端
type Client struct {
	baseURL    string
	adminKey   string
	httpClient *http.Client
}

// NewClient 创建 Apisix Admin API 客户端
func NewClient(baseURL, adminKey string) *Client {
	return &Client{
		baseURL:  baseURL,
		adminKey: adminKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// APIError 表示 Apisix Admin API 返回的非 2xx 响应。
// 涉及消费者凭据或证书私钥的请求不保留错误响应体。
type APIError struct {
	StatusCode int
	Body       string
}

// Error 实现 error，响应体为空时只给出状态码。
func (e *APIError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("Apisix 返回错误状态码 %d", e.StatusCode)
	}
	return fmt.Sprintf("Apisix 返回错误状态码 %d: %s", e.StatusCode, e.Body)
}

// doRequest 发送请求到 Apisix Admin API，支持 context 取消和超时
func (c *Client) doRequest(ctx context.Context, method, path string, body any) ([]byte, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("序列化请求体失败: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	rawURL := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("X-API-KEY", c.adminKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		logman.Error("Apisix request failed", "method", method, "path", path, "error", err)
		return nil, err
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		if strings.HasPrefix(path, "/consumers") || path == "/ssls" || strings.HasPrefix(path, "/ssls/") {
			logman.Error("Apisix request error", "method", method, "path", path, "status", resp.StatusCode)
			return nil, &APIError{StatusCode: resp.StatusCode}
		}
		logman.Error("Apisix request error", "method", method, "path", path, "status", resp.StatusCode, "body", string(respData))
		return nil, &APIError{StatusCode: resp.StatusCode, Body: string(respData)}
	}

	return respData, nil
}
