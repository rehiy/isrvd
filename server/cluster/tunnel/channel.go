package tunnel

import (
	"net/http"
	"strings"
)

const (
	Control          = "control"
	Interactive      = "interactive"
	Business         = "business"
	FeatureChannels  = "channels-v1"
	ChannelHeader    = "X-Isrvd-Channel"
	GenerationHeader = "X-Isrvd-Generation"
)

// HTTPChannel 只划分流量，路由权限仍由网关和本机服务校验。
func HTTPChannel(r *http.Request) string {
	p := r.URL.Path
	if p == AgentInfoPath {
		return Control
	}
	if r.Header.Get("Upgrade") != "" || r.ContentLength > 1<<20 || r.ContentLength < 0 ||
		strings.HasPrefix(p, "/api/filer/") || strings.HasPrefix(p, "/api/remote/sftp/") ||
		strings.HasPrefix(p, "/api/remote/ssh/") || strings.HasPrefix(p, "/api/remote/rdp/") || strings.HasPrefix(p, "/api/remote/vnc/") || p == "/api/shell" ||
		strings.Contains(p, "/file/") || strings.HasSuffix(p, "/logs") ||
		strings.HasSuffix(p, "/exec") || strings.HasSuffix(p, "/history") ||
		strings.HasPrefix(p, "/api/compose/") && r.Method != http.MethodGet {
		return Interactive
	}
	switch p {
	case "/api/docker/image/pull", "/api/docker/image/push", "/api/docker/image/build":
		return Interactive
	}
	return Control
}
