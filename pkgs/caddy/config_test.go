package caddy

import (
	"encoding/json"
	"testing"
)

func TestIDMarshalJSON(t *testing.T) {
	tests := []struct {
		name string
		id   ID
		want string
	}{
		{"empty", nil, "null"},
		{"string", ID(`"route-1"`), `"route-1"`},
		{"large number", ID("9007199254740993"), "9007199254740993"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.id)
			if err != nil || string(got) != tt.want {
				t.Fatalf("json.Marshal(ID) = %s, %v; want %s", got, err, tt.want)
			}
		})
	}
	if _, err := json.Marshal(ID(`"broken`)); err == nil {
		t.Fatal("invalid ID was marshaled without error")
	}
}

func TestIDUnmarshalJSONAndString(t *testing.T) {
	tests := []struct {
		data     string
		wantJSON string
		wantText string
	}{
		{`"route-1"`, `"route-1"`, "route-1"},
		{"9007199254740993", "9007199254740993", "9007199254740993"},
		{"null", "null", ""},
	}
	for _, tt := range tests {
		t.Run(tt.data, func(t *testing.T) {
			var id ID
			if err := json.Unmarshal([]byte(tt.data), &id); err != nil {
				t.Fatalf("UnmarshalJSON: %v", err)
			}
			got, err := json.Marshal(id)
			if err != nil || string(got) != tt.wantJSON || id.String() != tt.wantText {
				t.Fatalf("round trip = %s, %q, %v; want %s, %q", got, id.String(), err, tt.wantJSON, tt.wantText)
			}
		})
	}
	for _, data := range []string{"", `{"a":1}`, "true"} {
		var id ID
		if err := json.Unmarshal([]byte(data), &id); err == nil {
			t.Fatalf("UnmarshalJSON(%q) accepted invalid value", data)
		}
	}
}

func TestDuration(t *testing.T) {
	tests := []struct {
		data     string
		wantJSON string
		wantText string
	}{
		{`"5s"`, `"5s"`, "5s"},
		{"30000000000", "30000000000", "30s"},
		{"null", `""`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.data, func(t *testing.T) {
			var d Duration
			if err := json.Unmarshal([]byte(tt.data), &d); err != nil {
				t.Fatalf("UnmarshalJSON: %v", err)
			}
			got, err := json.Marshal(d)
			if err != nil || string(got) != tt.wantJSON || d.String() != tt.wantText {
				t.Fatalf("round trip = %s, %q, %v; want %s, %q", got, d.String(), err, tt.wantJSON, tt.wantText)
			}
		})
	}
	var d Duration
	if err := json.Unmarshal([]byte("true"), &d); err == nil {
		t.Fatal("UnmarshalJSON accepted boolean duration")
	}
}

func TestStringArrayUnmarshalJSON(t *testing.T) {
	tests := []struct {
		data string
		want StringArray
	}{
		{`"logger"`, StringArray{"logger"}},
		{`["a","b"]`, StringArray{"a", "b"}},
		{"null", nil},
	}
	for _, tt := range tests {
		t.Run(tt.data, func(t *testing.T) {
			var got StringArray
			if err := json.Unmarshal([]byte(tt.data), &got); err != nil {
				t.Fatalf("UnmarshalJSON: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("UnmarshalJSON(%s) = %v, want %v", tt.data, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("UnmarshalJSON(%s) = %v, want %v", tt.data, got, tt.want)
				}
			}
		})
	}
	var got StringArray
	if err := json.Unmarshal([]byte("[1]"), &got); err == nil {
		t.Fatal("UnmarshalJSON accepted numeric array")
	}
}

func TestConfigPreservesExtras(t *testing.T) {
	data := []byte(`{"admin":{"disabled":true,"unknown_admin":{"a":1}},"apps":{},"custom":9007199254740993,"@id":"cfg"}`)
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	if cfg.Admin == nil || !cfg.Admin.Disabled || len(cfg.Admin.Extras) != 1 {
		t.Fatalf("admin = %+v, extras %v", cfg.Admin, cfg.Admin.Extras)
	}
	if cfg.ID.String() != "cfg" || string(cfg.Extras["custom"]) != "9007199254740993" ||
		string(cfg.Admin.Extras["unknown_admin"]) != `{"a":1}` {
		t.Fatalf("known fields = %+v, extras %v, admin extras %v", cfg, cfg.Extras, cfg.Admin.Extras)
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("MarshalJSON() is not JSON: %v", err)
	}
	for key, want := range map[string]string{"custom": "9007199254740993", "apps": "{}", "@id": `"cfg"`} {
		if string(decoded[key]) != want {
			t.Fatalf("MarshalJSON() = %s, %s = %s, want %s", out, key, decoded[key], want)
		}
	}
	var admin map[string]json.RawMessage
	if err := json.Unmarshal(decoded["admin"], &admin); err != nil || string(admin["unknown_admin"]) != `{"a":1}` {
		t.Fatalf("MarshalJSON() admin = %s, %v", decoded["admin"], err)
	}
}

func TestMergeKnownAndExtras(t *testing.T) {
	got, err := mergeKnownAndExtras(struct {
		A string `json:"a"`
	}{A: "x"}, map[string]json.RawMessage{"b": json.RawMessage(`1`), "a": json.RawMessage(`{}`)})
	if err != nil || string(got) != `{"a":"x","b":1}` {
		t.Fatalf("mergeKnownAndExtras() = %s, %v; want known field to win", got, err)
	}
	got, err = mergeKnownAndExtras(struct{}{}, map[string]json.RawMessage{"b": json.RawMessage(`1`)})
	if err != nil || string(got) != `{"b":1}` {
		t.Fatalf("mergeKnownAndExtras() = %s, %v; want no leading comma", got, err)
	}
}

func TestHandlerBasicAuth(t *testing.T) {
	accounts := []BasicAuthAccount{{Username: "u", Password: "p"}}
	h := HandlerBasicAuth("realm", accounts)
	if h["handler"] != "authentication" {
		t.Fatalf("handler = %v", h)
	}
	providers, ok := h["providers"].(map[string]any)
	if !ok {
		t.Fatalf("providers = %v", h["providers"])
	}
	provider, ok := providers["http_basic"].(map[string]any)
	if !ok || provider["realm"] != "realm" {
		t.Fatalf("provider = %v", providers["http_basic"])
	}
	empty, ok := HandlerBasicAuth("", accounts)["providers"].(map[string]any)
	if !ok {
		t.Fatal("empty realm handler has no providers")
	}
	basic, ok := empty["http_basic"].(map[string]any)
	if !ok || basic["realm"] != nil {
		t.Fatal("empty realm should not be emitted")
	}
}

func TestBasicAuthFromHandler(t *testing.T) {
	valid := Handler{
		"handler": "authentication",
		"providers": map[string]any{"http_basic": map[string]any{
			"realm": "realm",
			"accounts": []any{
				map[string]any{"username": "u", "password": "p", "salt": "s"},
				map[string]any{"username": "", "password": "ignored"},
				"invalid",
			},
		}},
	}
	realm, accounts, ok := BasicAuthFromHandler(valid)
	if !ok || realm != "realm" || len(accounts) != 1 || accounts[0].Username != "u" || accounts[0].Salt != "s" {
		t.Fatalf("BasicAuthFromHandler() = %q, %+v, %v", realm, accounts, ok)
	}
	for _, h := range []Handler{{"handler": "static_response"}, {}, {"handler": "authentication"}} {
		if _, _, ok := BasicAuthFromHandler(h); ok {
			t.Fatalf("BasicAuthFromHandler(%v) unexpectedly succeeded", h)
		}
	}
}
