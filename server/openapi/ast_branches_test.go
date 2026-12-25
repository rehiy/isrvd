package openapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

func openapiExpr(t *testing.T, source string) ast.Expr {
	t.Helper()
	expr, err := parser.ParseExpr(source)
	if err != nil {
		t.Fatal(err)
	}
	return expr
}

func openapiCall(t *testing.T, source string) *ast.CallExpr {
	t.Helper()
	call, ok := openapiExpr(t, source).(*ast.CallExpr)
	if !ok {
		t.Fatalf("%q is not a call", source)
	}
	return call
}

func openapiGenerator(t *testing.T) *generator {
	t.Helper()
	return newGenerator(t.TempDir(), &ProjectConfig{})
}

func TestAnalyzeTextResponseBranches(t *testing.T) {
	r := &RouteDef{}
	analyzeTextResponse(openapiCall(t, `c.Data(200)`), r)
	analyzeTextResponse(openapiCall(t, `c.Data(http.StatusTeapot, "text/plain", data)`), r)
	analyzeTextResponse(openapiCall(t, `c.Data("200", "text/plain", data)`), r)
	analyzeTextResponse(openapiCall(t, `c.Data(http.StatusOK, "application/json", data)`), r)
	analyzeTextResponse(openapiCall(t, `c.Data(http.StatusOK, "bad;;media", data)`), r)
	if r.RawContentType != "" {
		t.Fatalf("unexpected raw content type %q", r.RawContentType)
	}
	analyzeTextResponse(openapiCall(t, `c.Data(http.StatusOK, "text/plain; charset=utf-8", data)`), r)
	if r.RawContentType != "text/plain" {
		t.Fatalf("raw content type = %q", r.RawContentType)
	}
	analyzeTextResponse(openapiCall(t, `c.Data(200, "text/plain; charset=utf-8", data)`), r)
}

func TestExtractParamBranches(t *testing.T) {
	r := &RouteDef{}
	extractDefaultQueryParam(openapiCall(t, `c.DefaultQuery("page")`), r)
	extractDefaultQueryParam(openapiCall(t, `c.DefaultQuery(page, "1")`), r)
	extractDefaultQueryParam(openapiCall(t, `c.DefaultQuery("page", 10)`), r)
	extractDefaultQueryParam(openapiCall(t, `c.DefaultQuery("size", "20")`), r)
	if len(r.QueryParams) != 2 || r.QueryParams[0].Type != "integer" || r.QueryParams[1].Type != "string" {
		t.Fatalf("query params = %+v", r.QueryParams)
	}
	extractQueryParam(openapiCall(t, `c.Query()`), r, "string", false)
	extractQueryParam(openapiCall(t, `c.Query(page)`), r, "string", false)
	extractQueryParam(openapiCall(t, `c.Query("q")`), r, "string", true)
	if len(r.QueryParams) != 3 || !r.QueryParams[2].Required {
		t.Fatalf("query params = %+v", r.QueryParams)
	}
	extractFormField(openapiCall(t, `c.PostForm()`), r, "string")
	extractFormField(openapiCall(t, `c.PostForm(key)`), r, "string")
	extractFormField(openapiCall(t, `c.PostForm("name")`), r, "string")
	extractFormField(openapiCall(t, `c.PostForm("name")`), r, "string")
	if len(r.FormFields) != 1 || r.FormFields[0].Name != "name" {
		t.Fatalf("form fields = %+v", r.FormFields)
	}
	if !hasParam(r.FormFields, "name") || hasParam(r.FormFields, "missing") {
		t.Fatal("hasParam mismatch")
	}
}

func TestAnalyzeMultipartIndexBranches(t *testing.T) {
	r := &RouteDef{}
	for _, source := range []string{
		`c.Request.Other.File["f"]`,
		`c.Request.MultipartForm.Other["f"]`,
		`c.Request.MultipartForm.File[key]`,
	} {
		analyzeMultipartIndex(openapiExpr(t, source).(*ast.IndexExpr), r)
	}
	analyzeMultipartIndex(openapiExpr(t, `c.Request.MultipartForm.File["upload"]`).(*ast.IndexExpr), r)
	analyzeMultipartIndex(openapiExpr(t, `c.Request.MultipartForm.File["upload"]`).(*ast.IndexExpr), r)
	analyzeMultipartIndex(openapiExpr(t, `c.Request.MultipartForm.Value["tag"]`).(*ast.IndexExpr), r)
	if !r.FormData || len(r.FormFields) != 2 || r.FormFields[0].Type != "files" || r.FormFields[1].Type != "string" {
		t.Fatalf("multipart fields = %+v", r)
	}
}

func TestStringConstantBranches(t *testing.T) {
	if got := stringConstant(&ast.BasicLit{Kind: token.STRING, Value: `"value"`}, 17); got != "" {
		t.Fatalf("depth limit = %q", got)
	}
	if got := stringConstant(&ast.BasicLit{Kind: token.INT, Value: "1"}, 0); got != "" {
		t.Fatalf("integer literal = %q", got)
	}
	if got := stringConstant(&ast.BasicLit{Kind: token.STRING, Value: `"\q"`}, 0); got != "" {
		t.Fatalf("invalid literal = %q", got)
	}
	if got := stringConstant(&ast.ParenExpr{X: &ast.BasicLit{Kind: token.STRING, Value: `"paren"`}}, 0); got != "paren" {
		t.Fatalf("paren = %q", got)
	}
	if got := stringConstant(&ast.Ident{Name: "variable"}, 0); got != "" {
		t.Fatalf("unresolved ident = %q", got)
	}
	if got := stringConstant(&ast.Ident{Name: "variable", Obj: &ast.Object{Kind: ast.Var}}, 0); got != "" {
		t.Fatalf("var ident = %q", got)
	}
	lit := &ast.BasicLit{Kind: token.STRING, Value: `"const"`}
	ident := &ast.Ident{Name: "key", Obj: &ast.Object{Kind: ast.Con, Decl: &ast.ValueSpec{
		Names: []*ast.Ident{{Name: "key"}}, Values: []ast.Expr{lit},
	}}}
	if got := stringConstant(ident, 0); got != "const" {
		t.Fatalf("const ident = %q", got)
	}
	ident.Obj.Decl = &ast.ValueSpec{Names: []*ast.Ident{{Name: "other"}}, Values: []ast.Expr{lit}}
	if got := stringConstant(ident, 0); got != "" {
		t.Fatalf("mismatched const ident = %q", got)
	}
}

func TestAliasAndTypeExprHelpers(t *testing.T) {
	for alias, want := range map[string]string{
		"": "", "svcAccount": "account", "pkgCompose": "compose", "libHelper": "helper",
		"svc": "svc", "SIMPLE": "simple", "account": "account",
	} {
		if got := normalizeAliasToDir(alias); got != want {
			t.Fatalf("normalizeAliasToDir(%q) = %q, want %q", alias, got, want)
		}
	}
	aliases := map[string]string{}
	collectTypeAlias(&ast.TypeSpec{Name: ast.NewIdent("Sel"), Type: &ast.SelectorExpr{
		X: ast.NewIdent("pkg"), Sel: ast.NewIdent("Type"),
	}}, aliases)
	collectTypeAlias(&ast.TypeSpec{Name: ast.NewIdent("Local"), Type: ast.NewIdent("Base")}, aliases)
	collectTypeAlias(&ast.TypeSpec{Name: ast.NewIdent("Other"), Type: &ast.ArrayType{Elt: ast.NewIdent("byte")}}, aliases)
	if aliases["Sel"] != "pkg.Type" || aliases["Local"] != "Base" || len(aliases) != 2 {
		t.Fatalf("aliases = %+v", aliases)
	}
	if got := fullSelName(&ast.SelectorExpr{X: &ast.CallExpr{}, Sel: ast.NewIdent("Field")}); got != "Field" {
		t.Fatalf("fullSelName = %q", got)
	}
	for _, tt := range []struct {
		expr ast.Expr
		want string
	}{
		{&ast.StarExpr{X: ast.NewIdent("T")}, "*T"},
		{&ast.ArrayType{Elt: &ast.SelectorExpr{X: ast.NewIdent("pkg"), Sel: ast.NewIdent("T")}}, "[]pkg.T"},
		{&ast.MapType{Key: ast.NewIdent("string"), Value: ast.NewIdent("int")}, "map[string]int"},
		{&ast.SelectorExpr{X: ast.NewIdent("pkg"), Sel: ast.NewIdent("T")}, "pkg.T"},
	} {
		if got := typeExprToString(tt.expr); got != tt.want {
			t.Fatalf("typeExprToString = %q, want %q", got, tt.want)
		}
	}
}

func TestLogStreamWithJSONSuccessWithoutPayload(t *testing.T) {
	g := openapiGenerator(t)
	var route RouteDef
	var state handlerAnalysisState
	g.analyzeCallExpr(openapiCall(t, `respondLogStream(c, stream)`), &route, &state)
	g.analyzeCallExpr(openapiCall(t, `respondResultMsg(c, "ok", nil, err)`), &route, &state)
	op := g.buildOperation(route, nil)
	response := op["responses"].(map[string]any)["200"].(map[string]any)
	content := response["content"].(map[string]any)
	if route.ResponseBodyType != "" || len(content) != 2 || content["application/json"] == nil || content["text/event-stream"] == nil {
		t.Fatalf("expected JSON without payload and SSE, got %+v and %+v", route, content)
	}
}

func TestBoundSchemaAndHandlerAnalysisBranches(t *testing.T) {
	g := openapiGenerator(t)
	state := &handlerAnalysisState{varTypes: map[string]string{}, localTypes: map[string]string{}, visited: map[*ast.BlockStmt]bool{}}
	if got := g.boundSchema(openapiCall(t, `c.ShouldBindJSON()`), state); got != nil {
		t.Fatalf("no args = %+v", got)
	}
	if got := g.boundSchema(openapiCall(t, `c.ShouldBindJSON(req)`), state); got != nil {
		t.Fatalf("non-unary arg = %+v", got)
	}
	if got := g.boundSchema(openapiCall(t, `c.ShouldBindJSON(-req)`), state); got != nil {
		t.Fatalf("non-address arg = %+v", got)
	}
	if got := g.boundSchema(openapiCall(t, `c.ShouldBindJSON(&pkg.Field)`), state); got != nil {
		t.Fatalf("non-ident arg = %+v", got)
	}
	if got := g.boundSchema(openapiCall(t, `c.ShouldBindJSON(&req)`), state); got != nil {
		t.Fatalf("unknown variable = %+v", got)
	}
	state.varTypes["req"] = "unknown.Type"
	if got := g.boundSchema(openapiCall(t, `c.ShouldBindJSON(&req)`), state); got != nil {
		t.Fatalf("unknown type = %+v", got)
	}
	r := &RouteDef{Module: "demo"}
	g.analyzeRespondSuccess(openapiCall(t, `respondSuccess(c, "ok")`), r, state)
	if r.ResponseBodyType != "" {
		t.Fatalf("response type = %q", r.ResponseBodyType)
	}
	g.analyzeHandler(&RouteDef{Handler: "nodot"})
	fixture := filepath.Join(g.root, "fixture.go")
	if err := os.WriteFile(fixture, []byte("package demo\ntype Local struct{}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	g.inlineFuncs["inline:1"] = &ast.FuncLit{Body: &ast.BlockStmt{}}
	g.analyzeHandler(&RouteDef{Handler: "inline:1", HandlerFile: fixture})
	g.indexAppFile("missing.go")
	if got := extractHandlerName("app.handler"); got != "handler" {
		t.Fatalf("handler name = %q", got)
	}
	if isAppReceiver(&ast.FuncDecl{}) {
		t.Fatal("empty receiver accepted")
	}
	if isAppReceiver(&ast.FuncDecl{Recv: &ast.FieldList{List: []*ast.Field{{Type: &ast.Ident{Name: "App"}}}}}) {
		t.Fatal("value receiver accepted")
	}
}
