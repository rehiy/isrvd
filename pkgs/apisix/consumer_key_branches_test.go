package apisix

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJSONTimestampBranches(t *testing.T) {
	for _, tt := range []struct {
		name  string
		raw   any
		want  int64
		error bool
	}{
		{name: "nil"},
		{name: "json number integer", raw: json.Number("1700000000"), want: 1700000000},
		{name: "json number float", raw: json.Number("1700000000.75"), want: 1700000000},
		{name: "json number invalid", raw: json.Number("bad"), error: true},
		{name: "float64", raw: float64(123.9), want: 123},
		{name: "int64", raw: int64(456), want: 456},
		{name: "string", raw: "bad", error: true},
		{name: "bool", raw: true, error: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := jsonTimestamp(tt.raw)
			if (err != nil) != tt.error || got != tt.want {
				t.Fatalf("jsonTimestamp = %d (%v), want %d", got, err, tt.want)
			}
		})
	}
}

func TestPluginDisabledAndConsumerKeyBranches(t *testing.T) {
	if disabled, err := pluginDisabled(nil); disabled || err != nil {
		t.Fatalf("nil plugin = %v, %v", disabled, err)
	}
	for _, tt := range []struct {
		name     string
		plugin   map[string]any
		disabled bool
		error    bool
	}{
		{name: "no meta", plugin: map[string]any{}},
		{name: "nil meta", plugin: map[string]any{"_meta": nil}},
		{name: "bad meta", plugin: map[string]any{"_meta": "bad"}, error: true},
		{name: "meta without disable", plugin: map[string]any{"_meta": map[string]any{}}},
		{name: "nil disable", plugin: map[string]any{"_meta": map[string]any{"disable": nil}}},
		{name: "bad disable", plugin: map[string]any{"_meta": map[string]any{"disable": "yes"}}, error: true},
		{name: "disabled", plugin: map[string]any{"_meta": map[string]any{"disable": true}}, disabled: true},
		{name: "enabled", plugin: map[string]any{"_meta": map[string]any{"disable": false}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			disabled, err := pluginDisabled(tt.plugin)
			if disabled != tt.disabled || (err != nil) != tt.error {
				t.Fatalf("pluginDisabled = %v, %v", disabled, err)
			}
		})
	}
	for _, tt := range []struct {
		name  string
		value map[string]any
		error bool
	}{
		{name: "bad username", value: map[string]any{"username": 1}, error: true},
		{name: "bad desc", value: map[string]any{"username": "alice", "desc": 1}, error: true},
		{name: "bad key", value: map[string]any{"username": "alice", "plugins": map[string]any{"key-auth": map[string]any{"key": 1}}}, error: true},
		{name: "bad create time", value: map[string]any{"username": "alice", "plugins": map[string]any{"key-auth": map[string]any{"key": "key"}}, "create_time": "bad"}, error: true},
		{name: "bad update time", value: map[string]any{"username": "alice", "plugins": map[string]any{"key-auth": map[string]any{"key": "key"}}, "update_time": true}, error: true},
		{name: "float timestamps", value: map[string]any{"username": "alice", "desc": "ok", "plugins": map[string]any{"key-auth": map[string]any{"key": "key"}}, "create_time": float64(12), "update_time": int64(34)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := consumerKey(tt.value)
			if (err != nil) != tt.error {
				t.Fatalf("consumerKey = %v", err)
			}
		})
	}
}

func TestConsumerKeyUpdateBranches(t *testing.T) {
	for _, tt := range []struct {
		name       string
		response   string
		status     int
		putStatus  int
		want       error
		wantWrites int
	}{
		{name: "not found creates consumer", status: http.StatusNotFound, wantWrites: 1},
		{name: "bad desc type", response: `{"value":{"username":"alice","desc":1}}`, want: ErrConsumerResponseInvalid},
		{name: "bad plugins type", response: `{"value":{"username":"alice","plugins":"bad"}}`, want: ErrConsumerResponseInvalid},
		{name: "bad key-auth type", response: `{"value":{"username":"alice","plugins":{"key-auth":"bad"}}}`, want: ErrConsumerResponseInvalid},
		{name: "bad disable type", response: `{"value":{"username":"alice","plugins":{"key-auth":{"_meta":{"disable":"yes"}}}}}`, want: ErrConsumerResponseInvalid},
		{name: "put fails", response: `{"value":{"username":"alice","plugins":{"key-auth":{"key":"old"}}}}`, putStatus: http.StatusInternalServerError, wantWrites: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writes := 0
			created := false
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					writes++
					created = true
					_, _ = io.Copy(io.Discard, r.Body)
					if tt.putStatus != 0 {
						w.WriteHeader(tt.putStatus)
					}
					_, _ = io.WriteString(w, `{}`)
					return
				}
				if created {
					_, _ = io.WriteString(w, `{"value":{"username":"alice","plugins":{"key-auth":{"key":"new-key"}}}}`)
					return
				}
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				if tt.response == "" {
					_, _ = io.WriteString(w, `{"value":null}`)
					return
				}
				_, _ = io.WriteString(w, tt.response)
			}))
			defer upstream.Close()
			c := NewClient(upstream.URL, "admin-fixture")
			_, err := c.ConsumerKeyUpdate(t.Context(), "alice", "new-key", nil, false)
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if tt.want == nil && tt.putStatus == 0 && err != nil {
				t.Fatalf("unexpected error = %v", err)
			}
			if tt.putStatus != 0 && err == nil {
				t.Fatal("PUT failure was not reported")
			}
			if writes != tt.wantWrites {
				t.Fatalf("writes = %d, want %d", writes, tt.wantWrites)
			}
		})
	}

	// A rotating key with a description and existing timestamps is fully preserved.
	value := map[string]any{
		"username": "alice", "desc": "old", "create_time": json.Number("1700000000"), "update_time": json.Number("1700000010"),
		"plugins": map[string]any{"key-auth": map[string]any{"key": "old"}, "jwt-auth": map[string]any{"secret": "keep"}},
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if _, ok := body["create_time"]; ok {
				t.Error("create_time was sent")
			}
			if _, ok := body["update_time"]; ok {
				t.Error("update_time was sent")
			}
			value = body
			value["update_time"] = json.Number("1700000099")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": value})
	}))
	defer upstream.Close()
	c := NewClient(upstream.URL, "admin-fixture")
	desc := "new description"
	key, err := c.ConsumerKeyUpdate(t.Context(), "alice", "rotated", &desc, false)
	if err != nil || key.Key != "rotated" || key.Desc != desc || key.CreateTime != 0 || key.UpdateTime != 1700000099 {
		t.Fatalf("rotated key = %+v (%v)", key, err)
	}
	if value["plugins"].(map[string]any)["jwt-auth"].(map[string]any)["secret"] != "keep" {
		t.Fatal("unrelated plugin was dropped")
	}
}
