package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/httpd"
	"github.com/rehiy/libgo/websocket"

	"isrvd/pkgs/helper"
	"isrvd/server/cluster/node"
	"isrvd/server/cluster/tunnel"
)

// nodeList 列出全部受管节点。
func (g *gateway) nodeList(w http.ResponseWriter, r *http.Request) {
	success(w, r, "", g.Nodes.NodeList())
}

// nodeCreate 创建待接入节点。
func (g *gateway) nodeCreate(w http.ResponseWriter, r *http.Request) {
	var req node.NodeRequest
	if decode(w, r, &req) {
		resp, err := g.Nodes.NodeCreate(r.Context(), &req)
		reply(w, r, "创建成功", resp, err)
	}
}

// nodeUpdate 更新节点信息。
func (g *gateway) nodeUpdate(w http.ResponseWriter, r *http.Request) {
	var req node.NodeRequest
	if decode(w, r, &req) {
		n, err := g.Nodes.NodeUpdate(r.Context(), r.PathValue("id"), &req)
		reply(w, r, "节点更新成功", n, err)
	}
}

// nodeRevoke 吊销节点令牌。
func (g *gateway) nodeRevoke(w http.ResponseWriter, r *http.Request) {
	reply(w, r, "节点已吊销", nil, g.Nodes.NodeRevoke(r.Context(), r.PathValue("id")))
}

// nodeDelete 删除节点。
func (g *gateway) nodeDelete(w http.ResponseWriter, r *http.Request) {
	reply(w, r, "节点删除成功", nil, g.Nodes.NodeDelete(r.Context(), r.PathValue("id")))
}

// nodePortMapUpdate 整体替换节点的端口转发规则，规则已被他人修改时返回 409。
func (g *gateway) nodePortMapUpdate(w http.ResponseWriter, r *http.Request) {
	var req node.PortMapRequest
	if !decode(w, r, &req) {
		return
	}
	if req.PortMaps == nil {
		fail(w, r, http.StatusBadRequest, "portmaps 必须是数组")
		return
	}
	n, err := g.Nodes.NodePortMapUpdate(r.Context(), r.PathValue("id"), &req)
	if errors.Is(err, node.ErrPortMapConflict) {
		fail(w, r, http.StatusConflict, err.Error())
		return
	}
	reply(w, r, "端口转发已更新", n, err)
}

// nodeConnect 受管机建立隧道的入口。WebSocket 升级与二进制流适配交给 libgo 的 websocket.ServerConfig，
// 这里只做它不负责的两件事：拒绝浏览器发起的连接、校验节点令牌（令牌只经 Authorization 头传递，不进 URL）。
func (g *gateway) nodeConnect() http.Handler {
	r := gin.New()
	r.Use(httpd.Recovery())
	connect := func(c *gin.Context) {
		kind, generation := c.GetHeader(tunnel.ChannelHeader), c.GetHeader(tunnel.GenerationHeader)
		data := c.Request.URL.Path == tunnel.DataPath
		if data != (kind != "") || data != (generation != "") ||
			len(c.Request.Header.Values(tunnel.ChannelHeader)) > 1 ||
			len(c.Request.Header.Values(tunnel.GenerationHeader)) > 1 {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		// 浏览器发起的 WebSocket 必带 Origin；受管机不是浏览器，带 Origin 的一律拒绝，
		// 这样即使令牌泄漏，也无法被跨站页面利用
		if c.GetHeader("Origin") != "" {
			fail(c.Writer, c.Request, http.StatusForbidden, "不接受浏览器发起的隧道连接")
			c.Abort()
			return
		}
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok {
			token = ""
		}
		n, err := g.Nodes.AuthenticateChannel(c.Request.Context(), token, helper.RemoteHost(c.Request), kind, generation)
		if err != nil {
			nodeFail(c.Writer, c.Request, err)
			c.Abort()
			return
		}
		defer g.Nodes.ReleaseChannel(n, kind)
		g.wsConfig.Handler(func(conn *websocket.ServerConn) {
			conn.SetMessageType(websocket.BinaryMessage)
			if kind != "" {
				g.Nodes.ServeData(c.Request.Context(), conn, n, kind, generation)
				return
			}
			g.Nodes.Serve(c.Request.Context(), conn, c.Request.RemoteAddr, n)
		})(c)
	}
	r.GET(tunnel.ConnectPath, connect)
	r.GET(tunnel.DataPath, connect)
	return r
}

// ─── 辅助函数 ───

// decode 解析 JSON 请求体（上限 1 MiB）；失败时已写出 400
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	err := decoder.Decode(v)
	if err == nil {
		var extra json.RawMessage
		err = decoder.Decode(&extra)
		if errors.Is(err, io.EOF) {
			return true
		}
		if err == nil {
			err = errors.New("请求体只能包含一个 JSON 值")
		}
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		fail(w, r, http.StatusRequestEntityTooLarge, "请求体过大")
		return false
	}
	fail(w, r, http.StatusBadRequest, "请求体无效: "+err.Error())
	return false
}

// reply 把节点服务的结果写成统一响应：出错时映射状态码，成功时返回提示与数据
func reply(w http.ResponseWriter, r *http.Request, message string, payload any, err error) {
	if err != nil {
		nodeFail(w, r, err)
		return
	}
	success(w, r, message, payload)
}

// nodeFail 把节点服务错误映射为 HTTP 状态码
func nodeFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, node.ErrNotFound):
		fail(w, r, http.StatusNotFound, err.Error())
	case errors.Is(err, node.ErrAlreadyOnline):
		fail(w, r, http.StatusConflict, err.Error())
	case errors.Is(err, node.ErrRateLimited):
		fail(w, r, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, node.ErrUnauthorized):
		fail(w, r, http.StatusForbidden, err.Error())
	default:
		fail(w, r, http.StatusBadRequest, err.Error())
	}
}
