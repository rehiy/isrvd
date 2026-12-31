package openapi

import (
	"maps"
	"net/http"
	"slices"
	"strings"
)

// 文档中声明的认证方式名称。
const (
	bearerAuth     = "BearerAuth"
	queryTokenAuth = "QueryTokenAuth"
)

// OpenAPI 是输出文档的根结构。
type OpenAPI struct {
	OpenAPI    string                    `json:"openapi"`
	Info       OpenAPIInfo               `json:"info"`
	Servers    []OpenAPIServer           `json:"servers"`
	Paths      map[string]map[string]any `json:"paths"`
	Security   []map[string][]string     `json:"security"`
	Components OpenAPIComponents         `json:"components"`
}

// OpenAPIInfo 是文档标题与版本。
type OpenAPIInfo struct {
	Title   string `json:"title"`
	Version string `json:"version"`
}

// OpenAPIServer 是接口的基础地址。
type OpenAPIServer struct {
	URL         string `json:"url"`
	Description string `json:"description"`
}

// OpenAPIComponents 是可复用的数据结构与认证方式。
type OpenAPIComponents struct {
	Schemas         map[string]any `json:"schemas"`
	SecuritySchemes map[string]any `json:"securitySchemes"`
}

// buildOpenAPI 汇总路由与 schema，组装 OpenAPI 文档。
func (g *generator) buildOpenAPI() (*OpenAPI, error) {
	oa := &OpenAPI{
		OpenAPI: "3.0.3",
		Info: OpenAPIInfo{
			Title:   g.cfg.Title,
			Version: g.cfg.Version,
		},
		Servers: []OpenAPIServer{
			{URL: g.cfg.ServerURL, Description: g.cfg.ServerDesc},
		},
		Paths:    make(map[string]map[string]any),
		Security: []map[string][]string{{bearerAuth: {}}},
		Components: OpenAPIComponents{
			Schemas: make(map[string]any),
			SecuritySchemes: map[string]any{
				bearerAuth: map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "JWT",
				},
				queryTokenAuth: map[string]any{
					"type": "apiKey",
					"in":   "query",
					"name": "token",
				},
			},
		},
	}

	// 收集所有 schema
	allSchemas := g.collectAllSchemas()
	for name, schema := range allSchemas {
		schemaDef := buildSchemaObject(schema, allSchemas)
		oa.Components.Schemas[name] = schemaDef
	}

	for name, schema := range externalSchemas {
		if _, exists := oa.Components.Schemas[name]; !exists {
			oa.Components.Schemas[name] = schema
		}
	}

	// 按模块分组路由
	modules := make(map[string][]RouteDef)
	for _, r := range g.routes {
		modules[r.Module] = append(modules[r.Module], r)
	}

	// 排序模块名
	for _, mod := range slices.Sorted(maps.Keys(modules)) {
		for _, r := range modules[mod] {
			g.addPathItem(oa, r, allSchemas)
		}
	}

	g.completeBasicAuthContract(oa, allSchemas)
	g.completeMonitorContract(oa)
	completeResourceContract(oa, allSchemas)
	completeConfigContract(oa, allSchemas)
	if err := oa.retainReferencedSchemas(); err != nil {
		return nil, err
	}
	return oa, nil
}

// addPathItem 将路由加入文档，ANY 代理路由跳过。
func (g *generator) addPathItem(oa *OpenAPI, r RouteDef, allSchemas map[string]*SchemaInfo) {
	method := strings.ToLower(r.Method)
	if method == "any" {
		// ANY 路由通常是代理，跳过详细文档
		return
	}

	oapiPath := oapiPath(r.Path)

	if _, exists := oa.Paths[oapiPath]; !exists {
		oa.Paths[oapiPath] = make(map[string]any)
	}

	operation := g.buildOperation(r, allSchemas)
	oa.Paths[oapiPath][method] = operation
}

// buildOperation 构建单个接口的 operation 定义。
func (g *generator) buildOperation(r RouteDef, allSchemas map[string]*SchemaInfo) map[string]any {
	contentType := r.RawContentType
	if contentType == "" {
		contentType = "application/json"
	}
	content := map[string]any{
		contentType: map[string]any{"schema": g.buildResponseSchema(r, allSchemas)},
	}

	responses := map[string]any{
		"200": map[string]any{
			"description": "成功",
			"content":     content,
		},
	}
	op := map[string]any{
		"summary":     r.Label,
		"operationId": generateOperationID(r),
		"tags":        []string{r.Module},
		"responses":   responses,
	}

	// 参数
	var parameters []map[string]any

	// 路径参数
	for _, part := range strings.Split(r.Path, "/") {
		if !strings.HasPrefix(part, ":") && !strings.HasPrefix(part, "*") {
			continue
		}
		param := map[string]any{
			"name":     part[1:],
			"in":       "path",
			"required": true,
			"schema": map[string]any{
				"type": "string",
			},
		}
		parameters = append(parameters, param)
	}

	// Query 参数（从 struct + 手动提取）
	if r.QueryType != nil {
		for _, f := range r.QueryType.Fields {
			param := map[string]any{
				"name":     f.Name,
				"in":       "query",
				"required": f.Required,
				"schema":   buildProperty(f.Type),
			}
			parameters = append(parameters, param)
		}
	}
	for _, p := range r.QueryParams {
		// 避免与 QueryType 重复
		if r.QueryType != nil {
			dup := false
			for _, f := range r.QueryType.Fields {
				if f.Name == p.Name {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
		}
		param := map[string]any{
			"name":     p.Name,
			"in":       "query",
			"required": false,
			"schema": map[string]any{
				"type": p.Type,
			},
		}
		parameters = append(parameters, param)
	}

	if len(parameters) > 0 {
		op["parameters"] = parameters
	}

	// Request body（JSON 与 multipart 可同时存在，如 compose 部署两种提交方式都支持）
	if r.JSONBody != nil || r.FormData {
		content := map[string]any{}
		if r.JSONBody != nil {
			name := r.JSONBody.TypeName
			if r.JSONBody.PkgName != "" {
				name = r.JSONBody.PkgName + "." + name
			}
			refName := normalizeSchemaName(name)
			content["application/json"] = map[string]any{
				"schema": map[string]any{
					"$ref": "#/components/schemas/" + refName,
				},
			}
		}
		if r.FormData {
			content["multipart/form-data"] = map[string]any{
				"schema": buildFormDataSchema(r.FormFields),
			}
		}
		op["requestBody"] = map[string]any{
			"required": true,
			"content":  content,
		}
	}

	if r.IsWS {
		op["description"] = "[WebSocket] " + r.Label
	}

	switch {
	case r.Anonymous:
		op["security"] = []map[string][]string{}
	case r.Method == http.MethodGet && (r.QueryToken || r.IsWS):
		op["security"] = []map[string][]string{{bearerAuth: {}}, {queryTokenAuth: {}}}
	}
	if r.NegotiatesSSE {
		content["text/event-stream"] = map[string]any{"schema": map[string]any{"type": "string"}}
		op["description"] = "默认返回 JSON；仅当 Accept 为单一、不带参数的 text/event-stream 时返回 SSE。"
		responses["default"] = map[string]any{
			"description": "请求失败",
			"content": map[string]any{"application/json": map[string]any{
				"schema": map[string]string{"$ref": "#/components/schemas/" + g.cfg.ResponseStruct},
			}},
		}
	}

	return op
}

// buildResponseSchema 根据 RouteDef 生成响应 schema
func (g *generator) buildResponseSchema(r RouteDef, allSchemas map[string]*SchemaInfo) map[string]any {
	if r.RawContentType == "application/octet-stream" {
		return map[string]any{"type": "string", "format": "binary"}
	}
	if r.RawContentType != "" {
		return map[string]any{"type": "string"}
	}
	// 如果没有指定响应类型，使用默认的 ResponseStruct
	if r.ResponseBodyType == "" {
		return map[string]any{"$ref": "#/components/schemas/" + g.cfg.ResponseStruct}
	}

	// 解析响应类型，生成 payload 字段的 schema
	payloadSchema := buildDataSchema(r.ResponseBodyType, allSchemas)

	// 生成完整的响应 schema，与 APIResponse 结构一致
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"success": map[string]any{
				"type":        "boolean",
				"description": "请求是否成功",
			},
			"message": map[string]any{
				"type":        "string",
				"description": "提示信息",
			},
			"payload": payloadSchema,
		},
	}
}

// ─── 辅助函数 ───

// completeConfigContract 补充系统配置接口无法由源码推断的响应与说明。
func completeConfigContract(oa *OpenAPI, schemas map[string]*SchemaInfo) {
	routes := oa.Paths["/system/config"]
	if get, ok := routes["get"].(map[string]any); ok {
		get["description"] = "默认返回运行中配置。stored=true 且已有持久化配置时返回配置及其已保存、运行版本；两者相等表示该配置已安装。"
		responses := get["responses"].(map[string]any)
		response := responses["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
		response["schema"] = map[string]any{"allOf": []any{
			map[string]any{"$ref": "#/components/schemas/APIResponse"},
			map[string]any{"type": "object", "properties": map[string]any{"payload": map[string]any{"anyOf": []any{
				buildDataSchema("system.ConfigView", schemas),
				buildDataSchema("system.StoredConfigView", schemas),
			}}}},
		}}
	}
	if put, ok := routes["put"].(map[string]any); ok {
		put["description"] = "可选 baseRevision 为编辑前的 savedRevision，空字符串表示尚未持久化。携带该字段时在同一写锁内校验版本，成功返回本次已保存版本。"
		put["responses"].(map[string]any)["409"] = map[string]any{
			"description": "草稿版本冲突（payload.code=revision_conflict），或已有配置等待切换",
			"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
				"allOf": []any{
					map[string]any{"$ref": "#/components/schemas/APIResponse"},
					map[string]any{"type": "object", "properties": map[string]any{"payload": map[string]any{
						"type": "object", "required": []string{"code"}, "properties": map[string]any{
							"code": map[string]any{"type": "string", "enum": []string{"revision_conflict"}},
						},
					}}},
				},
			}}},
		}
	}
}

// buildFormDataSchema 根据表单字段构建 multipart/form-data schema
func buildFormDataSchema(fields []ParamDef) map[string]any {
	props := map[string]any{}
	for _, f := range fields {
		switch f.Type {
		case "file":
			props[f.Name] = map[string]any{"type": "string", "format": "binary"}
		case "files":
			props[f.Name] = map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string", "format": "binary"},
			}
		default:
			props[f.Name] = map[string]any{"type": f.Type}
		}
	}
	return map[string]any{"type": "object", "properties": props}
}

// oapiPath 将 Gin 路径参数转换为 OpenAPI 的 {param} 形式。
func oapiPath(ginPath string) string {
	// Gin 风格的 :param 或 *param 转 OpenAPI 风格 {param}
	// 例如: /account/member/:username -> /account/member/{username}
	parts := strings.Split(ginPath, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
			parts[i] = "{" + part[1:] + "}"
		}
	}
	return strings.Join(parts, "/")
}

// generateOperationID 由路径与方法生成唯一的 operationId。
func generateOperationID(r RouteDef) string {
	// 生成唯一的 operationId
	parts := strings.Split(strings.TrimPrefix(r.Path, "/"), "/")
	var buf strings.Builder
	for i, p := range parts {
		if i > 0 {
			buf.WriteString("_")
		}
		// 移除 :param 和 *param
		p = strings.TrimPrefix(p, ":")
		p = strings.TrimPrefix(p, "*")
		p = strings.ReplaceAll(p, "-", "_")
		buf.WriteString(p)
	}
	return strings.ToLower(r.Method) + "_" + buf.String()
}
