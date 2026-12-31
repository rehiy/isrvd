// Package copilot 提供 Copilot 聊天与接口目录服务。
package copilot

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrOpenAPIUnavailable 嵌入的 OpenAPI 文档缺失或尚未加载
var ErrOpenAPIUnavailable = errors.New("OpenAPI 文档不可用")

// openAPIListLimit 是一次返回给模型的接口数上限。
const openAPIListLimit = 40

// OpenAPIQuery 查阅官方 OpenAPI 的过滤条件；均不传时返回模块目录
type OpenAPIQuery struct {
	Tag    string `form:"tag" json:"tag"`       // 模块标签，如 docker、apisix
	Path   string `form:"path" json:"path"`     // API 路径，如 /docker/containers
	Method string `form:"method" json:"method"` // HTTP 方法：get / post / put / patch / delete
	Q      string `form:"q" json:"q"`           // 关键词，匹配路径、摘要、operationId、tag
}

// openAPISpec 是解析后的接口文档。
type openAPISpec struct {
	schemas map[string]any
	ops     []openAPIOp
}

// openAPIOp 是接口文档中的一个操作。
type openAPIOp struct {
	Method      string
	Path        string
	Summary     string
	Description string
	OperationID string
	Tag         string
	Raw         map[string]any
}

// OpenAPITagInfo 模块目录中的标签与接口数量
type OpenAPITagInfo struct {
	Name  string `json:"name"`  // 模块标签
	Count int    `json:"count"` // 该标签下的接口数量
}

// OpenAPIOpBrief 接口列表中的单条摘要
type OpenAPIOpBrief struct {
	Method                string `json:"method"`                          // HTTP 方法
	Path                  string `json:"path"`                            // 相对于 /api 的路径
	Summary               string `json:"summary"`                         // 中文摘要
	OperationID           string `json:"operationId,omitempty"`           // OpenAPI operationId
	Tag                   string `json:"tag,omitempty"`                   // 模块标签
	ToolUnsupportedReason string `json:"toolUnsupportedReason,omitempty"` // 不支持通用 Copilot 工具调用的原因
}

// OpenAPILookupResult 查阅官方 OpenAPI 的结果，mode 为 catalog / list / detail
type OpenAPILookupResult struct {
	Mode                  string           `json:"mode"`                            // catalog / list / detail
	Hint                  string           `json:"hint,omitempty"`                  // 下一步查阅建议
	Tags                  []OpenAPITagInfo `json:"tags,omitempty"`                  // catalog：模块目录
	Total                 int              `json:"total,omitempty"`                 // list：匹配总数
	Truncated             bool             `json:"truncated,omitempty"`             // list：是否截断
	Operations            []OpenAPIOpBrief `json:"operations,omitempty"`            // list：接口摘要
	Method                string           `json:"method,omitempty"`                // detail：HTTP 方法
	Path                  string           `json:"path,omitempty"`                  // detail：相对于 /api 的路径
	Summary               string           `json:"summary,omitempty"`               // detail：中文摘要
	Description           string           `json:"description,omitempty"`           // detail：补充说明
	OperationID           string           `json:"operationId,omitempty"`           // detail：OpenAPI operationId
	Tag                   string           `json:"tag,omitempty"`                   // detail：模块标签
	Parameters            []map[string]any `json:"parameters,omitempty"`            // detail：路径/查询参数
	RequestBody           any              `json:"requestBody,omitempty"`           // detail：请求体字段（已展开 $ref）
	RequestBodyRequired   bool             `json:"requestBodyRequired,omitempty"`   // detail：是否必须提交请求体
	Response              any              `json:"response,omitempty"`              // detail：200 响应字段（已展开 $ref）
	ToolUnsupportedReason string           `json:"toolUnsupportedReason,omitempty"` // 不支持通用 Copilot 工具调用的原因
}

// OpenAPILoad 解析 OpenAPI 3 文档并建立查阅索引。
func (s *Service) OpenAPILoad(data []byte) error {
	spec, err := parseOpenAPI(data)
	if err != nil {
		return err
	}
	s.spec = spec
	return nil
}

// OpenAPILookup 按模块、路径或关键词查阅官方 OpenAPI。
func (s *Service) OpenAPILookup(q OpenAPIQuery) (*OpenAPILookupResult, error) {
	if s.spec == nil {
		return nil, ErrOpenAPIUnavailable
	}

	tag := strings.TrimSpace(strings.ToLower(q.Tag))
	method := strings.TrimSpace(strings.ToLower(q.Method))
	keyword := strings.TrimSpace(strings.ToLower(q.Q))
	path := normalizeOpenAPIPath(q.Path)

	if tag == "" && method == "" && keyword == "" && path == "" {
		return s.spec.catalog(), nil
	}

	matched := s.spec.filter(tag, method, keyword, path)
	if len(matched) == 1 {
		return s.spec.detail(matched[0]), nil
	}
	return s.spec.list(matched), nil
}

// catalog 按标签汇总接口数量。
func (spec *openAPISpec) catalog() *OpenAPILookupResult {
	counts := map[string]int{}
	for _, op := range spec.ops {
		name := op.Tag
		if name == "" {
			name = "other"
		}
		counts[name]++
	}
	tags := make([]OpenAPITagInfo, 0, len(counts))
	for name, count := range counts {
		tags = append(tags, OpenAPITagInfo{Name: name, Count: count})
	}
	slices.SortFunc(tags, func(a, b OpenAPITagInfo) int { return strings.Compare(a.Name, b.Name) })
	return &OpenAPILookupResult{
		Mode: "catalog",
		Hint: "指定 tag 或 q 查看接口列表，再用准确的 path 与 method 取请求/响应字段。路径均相对于 /api。",
		Tags: tags,
	}
}

// filter 按标签、方法、关键词与路径筛选接口，空条件不参与筛选。
func (spec *openAPISpec) filter(tag, method, keyword, path string) []openAPIOp {
	var out []openAPIOp
	for _, op := range spec.ops {
		if tag != "" && !strings.EqualFold(op.Tag, tag) {
			continue
		}
		if method != "" && op.Method != method {
			continue
		}
		if path != "" && normalizeOpenAPIPath(op.Path) != normalizeOpenAPIPath(path) {
			continue
		}
		if keyword != "" && !op.matchesKeyword(keyword) {
			continue
		}
		out = append(out, op)
	}
	return out
}

// list 返回接口摘要列表，超出上限时截断。
func (spec *openAPISpec) list(ops []openAPIOp) *OpenAPILookupResult {
	result := &OpenAPILookupResult{
		Mode:  "list",
		Total: len(ops),
		Hint:  "对需要调用的接口再查一次，带上 path 与 method，以获取参数和字段定义。",
	}
	if len(ops) == 0 {
		result.Hint = "没有匹配的接口，换 tag 或关键词再试；path 只支持准确匹配。"
		return result
	}
	if len(ops) > openAPIListLimit {
		result.Truncated = true
		ops = ops[:openAPIListLimit]
	}
	result.Operations = make([]OpenAPIOpBrief, 0, len(ops))
	for _, op := range ops {
		result.Operations = append(result.Operations, OpenAPIOpBrief{
			Method:                op.Method,
			Path:                  op.Path,
			Summary:               op.Summary,
			OperationID:           op.OperationID,
			Tag:                   op.Tag,
			ToolUnsupportedReason: op.toolUnsupportedReason(),
		})
	}
	return result
}

// detail 返回单个接口的参数、请求体与响应定义。
func (spec *openAPISpec) detail(op openAPIOp) *OpenAPILookupResult {
	return &OpenAPILookupResult{
		Mode:                  "detail",
		Hint:                  "调用 isrvd_api 时 path 去掉开头的 /（相对于 /api），路径参数把 {name} 换成实际值。",
		Method:                op.Method,
		Path:                  op.Path,
		Summary:               op.Summary,
		Description:           op.Description,
		OperationID:           op.OperationID,
		Tag:                   op.Tag,
		Parameters:            spec.collectParameters(op.Raw),
		RequestBody:           spec.collectRequestBody(op.Raw),
		RequestBodyRequired:   requestBodyRequired(op.Raw),
		Response:              spec.collectResponse(op.Raw),
		ToolUnsupportedReason: op.toolUnsupportedReason(),
	}
}

// toolUnsupportedReason 保留文档可查阅性，但限制通用 JSON 工具不能正确处理的接口。
func (op openAPIOp) toolUnsupportedReason() string {
	switch op.Path {
	case "/swarm/token", "/account/token", "/account/2fa/totp/begin":
		return "密钥或令牌接口不提供 Copilot 调用引用，请由用户在对应页面操作。"
	}
	content, _ := successResponse(op.Raw)["content"].(map[string]any)
	if _, sse := content["text/event-stream"]; sse {
		if _, jsonOK := content["application/json"]; !jsonOK {
			return "通用工具不支持 SSE，请查阅同资源的非流式日志接口或由用户在页面查看。"
		}
	}
	if strings.HasPrefix(op.Description, "[WebSocket]") {
		return "通用工具不支持 WebSocket，请由用户在页面连接。"
	}
	if body, ok := op.Raw["requestBody"].(map[string]any); ok {
		if content, ok := body["content"].(map[string]any); ok {
			if _, jsonOK := content["application/json"]; !jsonOK {
				if _, multipartOK := content["multipart/form-data"]; multipartOK {
					return "通用工具不支持文件上传，请由用户在页面选择文件上传。"
				}
			}
		}
	}
	return ""
}

// matchesKeyword 判断路径、摘要、operationId 或标签是否包含小写关键词。
func (op openAPIOp) matchesKeyword(keyword string) bool {
	if strings.Contains(strings.ToLower(op.Path), keyword) {
		return true
	}
	if strings.Contains(strings.ToLower(op.Summary), keyword) {
		return true
	}
	if strings.Contains(strings.ToLower(op.OperationID), keyword) {
		return true
	}
	return strings.Contains(strings.ToLower(op.Tag), keyword)
}

// collectParameters 提取接口参数定义。
func (spec *openAPISpec) collectParameters(op map[string]any) []map[string]any {
	raw, ok := op["parameters"].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		param := map[string]any{
			"name":     m["name"],
			"in":       m["in"],
			"required": m["required"],
		}
		if desc := stringValue(m["description"]); desc != "" {
			param["description"] = desc
		}
		if schema, ok := m["schema"]; ok {
			param["schema"] = spec.resolveSchema(schema, 0)
		}
		out = append(out, param)
	}
	return out
}

// collectRequestBody 提取请求体 schema 并展开引用。
func (spec *openAPISpec) collectRequestBody(op map[string]any) any {
	body, ok := op["requestBody"].(map[string]any)
	if !ok {
		return nil
	}
	schema := mediaSchema(body)
	if schema == nil {
		return nil
	}
	return spec.resolveSchema(schema, 0)
}

// collectResponse 提取成功响应的 schema 并展开引用。
func (spec *openAPISpec) collectResponse(op map[string]any) any {
	schema := mediaSchema(successResponse(op))
	if schema == nil {
		return nil
	}
	return spec.resolveSchema(schema, 0)
}

// resolveSchema 递归展开 $ref，限制深度以避免循环引用。
func (spec *openAPISpec) resolveSchema(node any, depth int) any {
	if depth > 5 {
		return node
	}
	switch typed := node.(type) {
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = spec.resolveSchema(item, depth)
		}
		return out
	case map[string]any:
		if ref, ok := typed["$ref"].(string); ok {
			name := strings.TrimPrefix(ref, "#/components/schemas/")
			target, ok := spec.schemas[name]
			if !ok {
				return typed
			}
			return spec.resolveSchema(target, depth+1)
		}
		out := make(map[string]any, len(typed))
		for key, value := range typed {
			out[key] = spec.resolveSchema(value, depth)
		}
		return out
	default:
		return node
	}
}

// ─── 辅助函数 ───

// parseOpenAPI 解析 OpenAPI 文档并建立接口索引。
func parseOpenAPI(data []byte) (*openAPISpec, error) {
	var doc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析 OpenAPI 文档失败: %w", err)
	}
	if len(doc.Paths) == 0 {
		return nil, fmt.Errorf("OpenAPI 文档不含任何路径")
	}

	spec := &openAPISpec{schemas: doc.Components.Schemas}
	for path, methods := range doc.Paths {
		for name, raw := range methods {
			var op map[string]any
			if err := json.Unmarshal(raw, &op); err != nil {
				continue
			}
			spec.ops = append(spec.ops, openAPIOp{
				Method:      strings.ToLower(name),
				Path:        path,
				Summary:     stringValue(op["summary"]),
				Description: stringValue(op["description"]),
				OperationID: stringValue(op["operationId"]),
				Tag:         firstTag(op["tags"]),
				Raw:         op,
			})
		}
	}
	slices.SortFunc(spec.ops, func(a, b openAPIOp) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.Method, b.Method))
	})
	return spec, nil
}

// successResponse 返回 200 响应定义，不存在时为 nil。
func successResponse(op map[string]any) map[string]any {
	responses, _ := op["responses"].(map[string]any)
	resp, _ := responses["200"].(map[string]any)
	return resp
}

// normalizeOpenAPIPath 统一 /api 前缀与路径参数写法，便于比较。
func normalizeOpenAPIPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = strings.TrimPrefix(path, "/api")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
			parts[i] = "{" + part[1:] + "}"
		}
	}
	return strings.TrimRight(strings.Join(parts, "/"), "/")
}

// mediaSchema 返回 JSON 或表单内容的 schema。
func mediaSchema(node map[string]any) any {
	content, ok := node["content"].(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"application/json", "multipart/form-data"} {
		if media, ok := content[key].(map[string]any); ok {
			if schema, ok := media["schema"]; ok {
				return schema
			}
		}
	}
	return nil
}

// requestBodyRequired 判断请求体是否必填。
func requestBodyRequired(op map[string]any) bool {
	body, ok := op["requestBody"].(map[string]any)
	if !ok {
		return false
	}
	required, _ := body["required"].(bool)
	return required
}

// firstTag 返回接口的第一个标签。
func firstTag(v any) string {
	tags, ok := v.([]any)
	if !ok || len(tags) == 0 {
		return ""
	}
	return stringValue(tags[0])
}

// stringValue 返回字符串值，类型不符时为空。
func stringValue(v any) string {
	s, _ := v.(string)
	return s
}
