package openapi

import (
	"fmt"
	"go/ast"
	"os"
	"strings"
)

// RouteDef 是从路由表提取的一条接口定义。
type RouteDef struct {
	Method      string // GET/POST/PUT/PATCH/DELETE/ANY
	Path        string // /overview/probe
	Label       string // 中文描述
	Module      string // 模块名
	Anonymous   bool   // AccessAnon
	QueryToken  bool   // 允许从查询参数读取 JWT
	Handler     string // 函数名，如 app.overviewProbe；内联 handler 为 inline:<id>
	HandlerFile string // handler 所在 ctrl 文件

	// 请求信息
	JSONBody    *SchemaInfo // ShouldBindJSON 类型
	QueryType   *SchemaInfo // ShouldBindQuery 类型
	FormData    bool        // multipart/form-data
	FormFields  []ParamDef  // c.PostForm / c.GetPostForm / c.FormFile 字段
	QueryParams []ParamDef  // c.Query / c.DefaultQuery 参数
	IsWS        bool        // WebSocket 路由

	// 响应信息
	NegotiatesSSE    bool   // 默认 JSON，可通过 Accept 协商 SSE
	ResponseBodyType string // 响应类型的 Go 类型字符串（用于 slice/map 等复杂类型）
	RawContentType   string // 非 JSON 封装的文本响应媒体类型
}

// ParamDef 是一个路径、查询或表单参数。
type ParamDef struct {
	Name     string
	Type     string // string, integer, boolean
	Required bool
}

// parseCtrlFile 从控制器文件的 define*Routes 方法中收集路由定义。
func (g *generator) parseCtrlFile(filename string) {
	f := g.parseFile(filename)
	if f == nil {
		fmt.Fprintf(os.Stderr, "解析 %s 失败\n", filename)
		return
	}

	ast.Inspect(f, func(n ast.Node) bool {
		funcDecl, ok := n.(*ast.FuncDecl)
		if !ok || funcDecl.Body == nil {
			return true
		}

		// 匹配 define*Routes() 方法
		if !strings.HasPrefix(funcDecl.Name.Name, "define") || !strings.HasSuffix(funcDecl.Name.Name, "Routes") {
			return true
		}

		// 在函数体中查找返回语句中的 []Route 复合字面量
		ast.Inspect(funcDecl.Body, func(n2 ast.Node) bool {
			retStmt, ok := n2.(*ast.ReturnStmt)
			if !ok {
				return true
			}
			for _, expr := range retStmt.Results {
				composite, ok := expr.(*ast.CompositeLit)
				if !ok {
					continue
				}
				// 检查是否是 []Route
				arrType, ok := composite.Type.(*ast.ArrayType)
				if !ok {
					continue
				}
				sel, ok := arrType.Elt.(*ast.Ident)
				if !ok || sel.Name != "Route" {
					continue
				}

				// 解析数组中的每个 Route 字面量
				for _, elt := range composite.Elts {
					cl, ok := elt.(*ast.CompositeLit)
					if !ok {
						continue
					}
					route := g.parseRouteLiteral(cl)
					route.HandlerFile = filename
					// AG-UI 是 CopilotKit 的内部流式协议，契约见 docs/references/copilot.md。
					// 不加入通用 REST 文档，避免被当作普通 JSON 接口调用。
					if route.Path == "/copilot/agui" {
						continue
					}
					if route.Method != "" {
						g.routes = append(g.routes, route)
					}
				}
			}
			return true
		})
		return true
	})
}

// parseRouteLiteral 将 Route 字面量解析为路由定义。
func (g *generator) parseRouteLiteral(cl *ast.CompositeLit) RouteDef {
	var r RouteDef
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Access":
			if ident, ok := kv.Value.(*ast.Ident); ok {
				r.Anonymous = ident.Name == "AccessAnon"
			}
		case "QueryToken":
			if ident, ok := kv.Value.(*ast.Ident); ok {
				r.QueryToken = ident.Name == "true"
			}
		case "Method":
			if lit, ok := kv.Value.(*ast.BasicLit); ok {
				r.Method = strings.Trim(lit.Value, `"`)
			}
		case "Path":
			if lit, ok := kv.Value.(*ast.BasicLit); ok {
				r.Path = strings.Trim(lit.Value, `"`)
			}
		case "Label":
			if lit, ok := kv.Value.(*ast.BasicLit); ok {
				r.Label = strings.Trim(lit.Value, `"`)
			}
		case "Module":
			if lit, ok := kv.Value.(*ast.BasicLit); ok {
				r.Module = strings.Trim(lit.Value, `"`)
			}
		case "Handler":
			handler := kv.Value
			if call, ok := handler.(*ast.CallExpr); ok {
				handler = call.Fun
			}
			if sel, ok := handler.(*ast.SelectorExpr); ok {
				if x, ok := sel.X.(*ast.Ident); ok {
					r.Handler = x.Name + "." + sel.Sel.Name
					continue
				}
			}
			if fn, ok := kv.Value.(*ast.FuncLit); ok {
				g.inlineSeq++
				id := fmt.Sprintf("inline:%d", g.inlineSeq)
				g.inlineFuncs[id] = fn
				r.Handler = id
			}
		}
	}
	return r
}
