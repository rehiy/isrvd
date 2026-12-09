package caddy

import (
	"strings"
	"testing"

	"isrvd/pkgs/caddy"
)

func TestBasicAuthHelperBranches(t *testing.T) {
	if got := optionalRevision(nil); got != "" {
		t.Fatalf("empty revision = %q", got)
	}
	if got := optionalRevision([]string{"first", "second"}); got != "first" {
		t.Fatalf("revision = %q", got)
	}
	headersHandler := func(set any) caddy.Handler {
		return caddy.Handler{"handler": "headers", "request": map[string]any{"set": set}}
	}
	for _, tt := range []struct {
		name    string
		handles []caddy.Handler
		want    string
	}{
		{name: "empty"},
		{name: "other handler", handles: []caddy.Handler{{"handler": "static_response"}}},
		{name: "bad request", handles: []caddy.Handler{{"handler": "headers", "request": "bad"}}},
		{name: "bad set", handles: []caddy.Handler{headersHandler("bad")}},
		{name: "any slice", handles: []caddy.Handler{headersHandler(map[string]any{"X-User": []any{"other", authUserIDVar}})}, want: "X-User"},
		{name: "any slice without marker", handles: []caddy.Handler{headersHandler(map[string]any{"X-User": []any{"other"}})}},
		{name: "string slice", handles: []caddy.Handler{headersHandler(map[string]any{"X-Name": []string{authUserIDVar}})}, want: "X-Name"},
		{name: "other value", handles: []caddy.Handler{headersHandler(map[string]any{"X-Name": "text"})}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractForwardHeader(tt.handles); got != tt.want {
				t.Fatalf("extractForwardHeader = %q, want %q", got, tt.want)
			}
		})
	}

	auth := caddy.HandlerBasicAuth("realm", []caddy.BasicAuthAccount{{Username: "alice", Password: "hash"}})
	route := &caddy.Route{Handle: []caddy.Handler{auth}}
	applyForwardHeader(route, "X-Forward-User")
	if got := extractForwardHeader(route.Handle); got != "X-Forward-User" || len(route.Handle) != 2 {
		t.Fatalf("forward header after auth = %q, handles = %d", got, len(route.Handle))
	}
	applyForwardHeader(route, "X-Renamed")
	if got := extractForwardHeader(route.Handle); got != "X-Renamed" || len(route.Handle) != 2 {
		t.Fatalf("renamed forward header = %q, handles = %d", got, len(route.Handle))
	}
	applyForwardHeader(route, "")
	if got := extractForwardHeader(route.Handle); got != "" || len(route.Handle) != 1 {
		t.Fatalf("removed forward header = %q, handles = %d", got, len(route.Handle))
	}
	plain := &caddy.Route{Handle: []caddy.Handler{{"handler": "static_response"}}}
	applyForwardHeader(plain, "X-User")
	if got := extractForwardHeader(plain.Handle); got != "X-User" || plain.Handle[0]["handler"] != "headers" {
		t.Fatalf("forward header without auth = %q, %+v", got, plain.Handle)
	}
	if idx := findAuthIndex(plain); idx != -1 {
		t.Fatalf("auth index without auth = %d", idx)
	}
}

func TestBasicAuthServiceBranches(t *testing.T) {
	s, _ := newCaddyAdminFake(t)
	ctx := t.Context()
	if _, err := s.BasicAuthList(ctx, "!bad"); err == nil {
		t.Fatal("invalid server accepted")
	}
	if _, err := s.BasicAuthList(ctx, "missing"); err == nil {
		t.Fatal("missing server accepted")
	}
	if err := s.BasicAuthUserCreate(ctx, "", 0, "", "pw", "", ""); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("empty username = %v", err)
	}
	if err := s.BasicAuthUserCreate(ctx, "", 0, "user", "", "", ""); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("empty password = %v", err)
	}
	if err := s.BasicAuthUserCreate(ctx, "!bad", 0, "user", "pw", "", ""); err == nil {
		t.Fatal("invalid server create accepted")
	}
	if err := s.BasicAuthUserDelete(ctx, "", 0, "", ""); err == nil || !strings.Contains(err.Error(), "用户名不能为空") {
		t.Fatalf("empty username delete = %v", err)
	}
	if err := s.BasicAuthConfigUpdate(ctx, "!bad", 0, "", ""); err == nil {
		t.Fatal("invalid server config update accepted")
	}

	// A route without authentication hits the "not configured" branches.
	plain := caddy.Route{Group: "plain", Handle: []caddy.Handler{{"handler": "static_response"}}}
	_, _, _ = s.RouteList(ctx, "")
	index, err := s.RouteCreate(ctx, "", plain, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthUserDelete(ctx, "", index, "alice", ""); err == nil || !strings.Contains(err.Error(), "未配置") {
		t.Fatalf("delete without auth = %v", err)
	}
	if err := s.BasicAuthConfigUpdate(ctx, "", index, "realm", ""); err == nil || !strings.Contains(err.Error(), "未配置") {
		t.Fatalf("config update without auth = %v", err)
	}

	// Creating the first account on a plain route installs auth and forward header.
	if err := s.BasicAuthUserCreate(ctx, "", index, "alice", "secret", "new-realm", "X-User", ""); err != nil {
		t.Fatalf("create first user = %v", err)
	}
	snapshot, err := s.BasicAuthSnapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var view *BasicAuthRouteView
	for i := range snapshot.Routes {
		if snapshot.Routes[i].Index == index {
			view = &snapshot.Routes[i]
		}
	}
	if view == nil || view.Realm != "new-realm" || view.ForwardHeader != "X-User" || len(view.Users) != 1 || len(view.Handlers) != 2 {
		t.Fatalf("auth view = %+v", view)
	}
	if err := s.BasicAuthUserCreate(ctx, "", index, "alice", "secret", "", ""); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("duplicate user = %v", err)
	}
	if err := s.BasicAuthUserCreate(ctx, "", index, "bob", "secret", "", "X-New", ""); err != nil {
		t.Fatalf("create second user = %v", err)
	}
	if snapshot, err = s.BasicAuthSnapshot(ctx, ""); err != nil || len(snapshot.Routes) != 1 || len(snapshot.Routes[0].Users) != 2 {
		t.Fatalf("snapshot after second user = %+v (%v)", snapshot, err)
	}
	if list, err := s.BasicAuthList(ctx, ""); err != nil || len(list) != 1 {
		t.Fatalf("basic auth list = %v (%v)", list, err)
	}

	current, err := s.BasicAuthSnapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthConfigUpdate(ctx, "", index, "updated", "X-Updated", BasicAuthConfigOptions{Revision: current.Revision, RemoveUsers: []string{"ghost"}}); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("unknown removal = %v", err)
	}
	current, err = s.BasicAuthSnapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthConfigUpdate(ctx, "", index, "updated", "", BasicAuthConfigOptions{Revision: current.Revision, RemoveUsers: []string{"alice", "bob"}}); err == nil || !strings.Contains(err.Error(), "至少保留一个账号") {
		t.Fatalf("remove all users = %v", err)
	}
	current, err = s.BasicAuthSnapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthConfigUpdate(ctx, "", index, "updated", "X-Updated", BasicAuthConfigOptions{Revision: current.Revision, RemoveUsers: []string{"alice"}}); err != nil {
		t.Fatalf("config update = %v", err)
	}
	if snapshot, err = s.BasicAuthSnapshot(ctx, ""); err != nil || snapshot.Routes[0].Realm != "updated" || snapshot.Routes[0].ForwardHeader != "X-Updated" {
		t.Fatalf("snapshot after config update = %+v (%v)", snapshot, err)
	}
	if err := s.BasicAuthConfigUpdate(ctx, "", index, "plain-realm", ""); err != nil {
		t.Fatalf("config update without options = %v", err)
	}
	if err := s.BasicAuthUserDelete(ctx, "", index, "ghost", ""); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("unknown user delete = %v", err)
	}
	if err := s.BasicAuthUserDelete(ctx, "", index, "bob", ""); err != nil {
		t.Fatalf("delete last user = %v", err)
	}
	if snapshot, err = s.BasicAuthSnapshot(ctx, ""); err != nil || len(snapshot.Routes) != 0 {
		t.Fatalf("snapshot after last user removed = %+v (%v)", snapshot, err)
	}
}
