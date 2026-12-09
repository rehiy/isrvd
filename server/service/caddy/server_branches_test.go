package caddy

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"isrvd/pkgs/caddy"
)

func boolPtr(v bool) *bool { return &v }

func TestNormalizeServerFormBranches(t *testing.T) {
	for _, tt := range []struct {
		name string
		form ServerForm
		want string
	}{
		{name: "empty listen", form: ServerForm{}, want: "至少需要一个监听地址"},
		{name: "blank listen", form: ServerForm{Listen: []string{"  "}}, want: "监听地址不能为空"},
		{name: "duplicate listen", form: ServerForm{Listen: []string{":80", ":80"}}, want: "重复"},
		{name: "invalid protocol", form: ServerForm{Listen: []string{":80"}, Protocols: []string{"h9"}}, want: "不支持协议"},
		{name: "duplicate protocol", form: ServerForm{Listen: []string{":80"}, Protocols: []string{"h1", "h1"}}, want: "重复"},
		{name: "h2 without h1", form: ServerForm{Listen: []string{":80"}, Protocols: []string{"h2"}}, want: "h2 依赖 h1"},
		{name: "h2c without h1", form: ServerForm{Listen: []string{":80"}, Protocols: []string{"h2c"}}, want: "h2c 依赖 h1"},
		{name: "negative max header", form: ServerForm{Listen: []string{":80"}, MaxHeaderBytes: -1}, want: "不能为负数"},
		{name: "negative strict", form: ServerForm{Listen: []string{":80"}, TrustedProxiesStrict: -1}, want: "不能为负数"},
		{name: "strict without proxies", form: ServerForm{Listen: []string{":80"}, TrustedProxiesStrict: 1}, want: "必须先配置可信代理地址"},
		{name: "non-static source", form: ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "dynamic"}}, want: "仅支持 static"},
		{name: "invalid range", form: ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"nonsense"}}}, want: "无效的可信代理"},
		{name: "zoned range", form: ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"fe80::1%eth0"}}}, want: "无效的可信代理"},
		{name: "all addresses", form: ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"0.0.0.0/0"}}}, want: "不允许信任全部"},
		{name: "duplicate range", form: ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"10.0.0.1", "10.0.0.1/32"}}}, want: "重复"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := normalizeServerForm(tt.form)
			if err == nil || !strings.Contains(err.Error(), tt.want) || !errors.Is(err, ErrServerConfigInvalid) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
	tooMany := make([]string, 257)
	for i := range tooMany {
		tooMany[i] = "10.0.0.1"
	}
	if _, err := normalizeServerForm(ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: tooMany}}); err == nil || !strings.Contains(err.Error(), "不能超过 256") {
		t.Fatalf("too many ranges = %v", err)
	}

	form, err := normalizeServerForm(ServerForm{
		Listen:         []string{" :80 "},
		Protocols:      []string{" h1 ", "h3"},
		TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"10.0.0.5/24"}},
	})
	if err != nil || form.Listen[0] != ":80" || form.Protocols[0] != "h1" || form.TrustedProxies.Ranges[0] != "10.0.0.0/24" {
		t.Fatalf("normalized = %+v (%v)", form, err)
	}
	empty, err := normalizeServerForm(ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static"}, TrustedProxiesStrict: 2})
	if err != nil || empty.TrustedProxies != nil || empty.TrustedProxiesStrict != 0 {
		t.Fatalf("empty proxies = %+v (%v)", empty, err)
	}
	if _, err := normalizeServerForm(ServerForm{Listen: []string{":80"}}); err != nil {
		t.Fatalf("minimal form = %v", err)
	}
}

func TestServerHelpersBranches(t *testing.T) {
	for _, tt := range []struct {
		name   string
		raw    string
		custom bool
		static bool
	}{
		{name: "empty", raw: ""},
		{name: "null", raw: "null"},
		{name: "invalid json", raw: "[1]", custom: true},
		{name: "empty object", raw: `{}`, custom: true},
		{name: "extra key", raw: `{"source":"static","extra":1}`, custom: true},
		{name: "other source", raw: `{"source":"dynamic"}`, custom: true},
		{name: "bad shape", raw: `{"source":1}`, custom: true},
		{name: "static", raw: `{"source":"static","ranges":["10.0.0.0/8"]}`, static: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			form, custom := serverTrustedProxies(json.RawMessage(tt.raw))
			if custom != tt.custom || (form != nil) != tt.static {
				t.Fatalf("form = %+v, custom = %v", form, custom)
			}
		})
	}

	cfg := &caddy.Config{}
	setServer(cfg, "new", &caddy.HTTPServer{Listen: []string{":80"}})
	if cfg.Apps == nil || cfg.Apps.HTTP == nil || cfg.Apps.HTTP.Servers["new"] == nil {
		t.Fatal("setServer did not initialize the config tree")
	}
	view := serverView("new", cfg.Apps.HTTP.Servers["new"])
	if view.ID != encodeServerID("new") || view.Name != "new" {
		t.Fatalf("view = %+v", view)
	}
	custom := &caddy.HTTPServer{TrustedProxies: json.RawMessage(`{"source":"dynamic"}`), AutomaticHTTPS: &caddy.AutomaticHTTPS{Disable: true}}
	if v := serverView("custom", custom); !v.TrustedProxiesCustom || v.AutomaticHTTPS == nil {
		t.Fatalf("custom view = %+v", v)
	}

	if err := applyServerForm(custom, ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static"}}); !errors.Is(err, ErrServerConfigInvalid) {
		t.Fatalf("custom form = %v", err)
	}
	if err := applyServerForm(custom, ServerForm{Listen: []string{":80"}, TrustedProxiesStrict: 1}); !errors.Is(err, ErrServerConfigInvalid) {
		t.Fatalf("custom strict form = %v", err)
	}
	if err := applyServerForm(custom, ServerForm{Listen: []string{":80"}, StrictSNIHost: boolPtr(true), IdleTimeout: "5s", ReadTimeout: "2s", WriteTimeout: "3s", MaxHeaderBytes: 1024, AutomaticHTTPS: &ServerAutomaticHTTPSForm{}}); err != nil {
		t.Fatalf("apply on custom server = %v", err)
	}
	if custom.StrictSNIHost == nil || !*custom.StrictSNIHost || custom.AutomaticHTTPS != nil {
		t.Fatalf("unexpected server state = %+v", custom)
	}
	plain := &caddy.HTTPServer{Extras: map[string]json.RawMessage{"listen": json.RawMessage(`[]`)}}
	if err := applyServerForm(plain, ServerForm{Listen: []string{":80"}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"10.0.0.0/8"}}, TrustedProxiesStrict: 1, AutomaticHTTPS: &ServerAutomaticHTTPSForm{DisableRedirects: true}}); err != nil {
		t.Fatalf("apply on plain server = %v", err)
	}
	if plain.TrustedProxiesStrict != 1 || plain.AutomaticHTTPS == nil || !plain.AutomaticHTTPS.DisableRedirects || len(plain.Extras) != 0 {
		t.Fatalf("plain server = %+v", plain)
	}
	if err := applyServerForm(plain, ServerForm{Listen: []string{":80"}}); err != nil || plain.TrustedProxies != nil || plain.TrustedProxiesStrict != 0 {
		t.Fatalf("reset proxies = %v, %+v", err, plain)
	}

	if _, err := serverNameFromRef("~!!!"); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("invalid encoded ref = %v", err)
	}
	if name, err := serverNameFromRef(""); err != nil || name != DefaultServerName {
		t.Fatalf("empty ref = %q (%v)", name, err)
	}
	if name, err := serverNameFromRef(encodeServerID("api")); err != nil || name != "api" {
		t.Fatalf("encoded ref = %q (%v)", name, err)
	}
	if _, err := serverNameFromRef(string([]byte{0xff})); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("invalid utf8 = %v", err)
	}
	if cloneBool(nil) != nil || cloneBool(boolPtr(false)) == nil || *cloneBool(boolPtr(true)) != true {
		t.Fatal("cloneBool mismatch")
	}
}

func TestServerServiceBranches(t *testing.T) {
	s, fake := newCaddyAdminFake(t)
	ctx := t.Context()
	if err := s.ServerCreate(ctx, ServerCreateRequest{}); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("empty name = %v", err)
	}
	if err := s.ServerCreate(ctx, ServerCreateRequest{Name: "api"}); !errors.Is(err, ErrServerConfigInvalid) {
		t.Fatalf("missing listen = %v", err)
	}
	form := ServerForm{Listen: []string{":8080"}, Protocols: []string{"h1", "h2"}, AutomaticHTTPS: &ServerAutomaticHTTPSForm{Disable: true}, TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"127.0.0.1"}}}
	if err := s.ServerCreate(ctx, ServerCreateRequest{Name: "api", ServerForm: form}); err != nil {
		t.Fatalf("create = %v", err)
	}
	if err := s.ServerCreate(ctx, ServerCreateRequest{Name: "api", ServerForm: form}); !errors.Is(err, ErrServerExists) {
		t.Fatalf("duplicate create = %v", err)
	}
	if _, err := s.ServerInspect(ctx, encodeServerID("api")); err != nil {
		t.Fatalf("inspect encoded = %v", err)
	}
	if _, err := s.ServerInspect(ctx, "~!!!"); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("invalid ref inspect = %v", err)
	}
	if err := s.ServerUpdate(ctx, encodeServerID("api"), ServerForm{Listen: []string{":9090"}}); err != nil {
		t.Fatalf("update = %v", err)
	}
	if err := s.ServerUpdate(ctx, "~!!!", form); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("invalid ref update = %v", err)
	}
	if err := s.ServerUpdate(ctx, "api", ServerForm{}); !errors.Is(err, ErrServerConfigInvalid) {
		t.Fatalf("invalid update form = %v", err)
	}
	if err := s.ServerDelete(ctx, "~!!!"); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("invalid ref delete = %v", err)
	}
	if err := s.ServerDelete(ctx, "missing"); !errors.Is(err, ErrServerNotFound) {
		t.Fatalf("missing delete = %v", err)
	}
	if err := s.ServerDelete(ctx, DefaultServerName); !errors.Is(err, ErrDefaultServer) {
		t.Fatalf("default delete = %v", err)
	}
	if err := s.ServerDelete(ctx, "api"); err != nil {
		t.Fatalf("delete = %v", err)
	}
	if err := s.ConfigLoad(ctx, json.RawMessage(`{"apps":{"http":{"servers":{"srv0":{}}}}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.ServerDelete(ctx, DefaultServerName); !errors.Is(err, ErrDefaultServer) {
		t.Fatalf("default delete again = %v", err)
	}
	if list, err := s.ServerList(ctx); err != nil || len(list) != 1 {
		t.Fatalf("server list = %v (%v)", list, err)
	}
	if err := s.ConfigLoad(ctx, json.RawMessage(`{"apps":{}}`)); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ServerList(ctx); err != nil || len(list) != 0 {
		t.Fatalf("empty server list = %v (%v)", list, err)
	}
	_ = fake
}
