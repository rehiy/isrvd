package prometheus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// MaxPrometheusBodyBytes 限制单次指标响应的大小。
const MaxPrometheusBodyBytes = 16 << 20

// prometheusClient 供全部抓取请求共用，复用连接。
var prometheusClient = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// FetchPrometheus 读取管理员配置的指标端点，不携带管理凭据。
func FetchPrometheus(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("指标端点地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("创建指标请求失败")
	}
	req.Header.Set("Accept", "text/plain;version=0.0.4")
	resp, err := prometheusClient.Do(req)
	if err != nil {
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		return nil, fmt.Errorf("请求指标端点失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("指标端点返回状态码 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxPrometheusBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取指标响应失败: %w", err)
	}
	if len(data) > MaxPrometheusBodyBytes {
		return nil, errors.New("指标响应过大")
	}
	return data, nil
}
