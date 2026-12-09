package caddy

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// extrasTypes 覆盖所有带 Extras 透传字段的 Caddy 配置类型。
func extrasTypes() []any {
	return []any{
		&Config{}, &AdminConfig{}, &AdminAutoConfig{}, &LoggingConfig{}, &LogSink{}, &Log{}, &AppsConfig{},
		&HTTPApp{}, &HTTPServer{}, &ServerLogs{}, &HTTPErrors{}, &AutomaticHTTPS{}, &Route{},
		&TLSApp{}, &TLSCerts{}, &TLSLoadFile{}, &TLSLoadPEM{}, &TLSAutomation{}, &TLSPolicy{}, &PKIApp{},
	}
}

func decodeUseNumber(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtrasRoundTripAllConfigTypes(t *testing.T) {
	const doc = `{"unknown":{"nested":true},"big":9007199254740993,"empty_obj":{},"empty_arr":[]}`
	for _, value := range extrasTypes() {
		name := reflect.TypeOf(value).Elem().Name()
		t.Run(name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(doc), value); err != nil {
				t.Fatalf("UnmarshalJSON: %v", err)
			}
			out, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("MarshalJSON: %v", err)
			}
			fields := decodeUseNumber(t, out)
			if !bytes.Equal(fields["unknown"], []byte(`{"nested":true}`)) || string(fields["big"]) != "9007199254740993" {
				t.Fatalf("extras lost or rounded: %s", out)
			}
			if string(fields["empty_obj"]) != "{}" || string(fields["empty_arr"]) != "[]" {
				t.Fatalf("empty extras lost presence: %s", out)
			}
			extras := reflect.ValueOf(value).Elem().FieldByName("Extras")
			if extras.Len() != 4 {
				t.Fatalf("Extras = %v", extras.Interface())
			}
		})
	}
}

func TestExtrasMarshalErrorsAndPrecedence(t *testing.T) {
	for _, value := range extrasTypes() {
		name := reflect.TypeOf(value).Elem().Name()
		t.Run(name, func(t *testing.T) {
			field := reflect.ValueOf(value).Elem().FieldByName("Extras")
			field.Set(reflect.ValueOf(map[string]json.RawMessage{
				"extra": json.RawMessage(`"unclosed`),
			}))
			if _, err := json.Marshal(value); err == nil {
				t.Fatal("invalid Extras raw JSON was emitted without error")
			}
			if err := json.Unmarshal([]byte("{broken"), value); err == nil {
				t.Fatal("malformed JSON accepted")
			}
		})
	}

	cfg := Config{
		Admin: &AdminConfig{Listen: "localhost:2019"},
		Extras: map[string]json.RawMessage{
			"admin": json.RawMessage(`{"listen":"evil:2019"}`),
			"extra": json.RawMessage(`{"keep":1}`),
		},
	}
	out, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fields := decodeUseNumber(t, out)
	if !strings.Contains(string(fields["admin"]), "localhost:2019") || !bytes.Equal(fields["extra"], []byte(`{"keep":1}`)) {
		t.Fatalf("known field must win over Extras: %s", out)
	}

	if got, err := mergeKnownAndExtras(map[string]any{}, map[string]json.RawMessage{"a": json.RawMessage(`1`)}); err != nil || string(got) != `{"a":1}` {
		t.Fatalf("merge with empty known = %s (%v)", got, err)
	}
	if got, err := mergeKnownAndExtras(map[string]any{"x": 1}, nil); err != nil || string(got) != `{"x":1}` {
		t.Fatalf("merge without extras = %s (%v)", got, err)
	}
	if got, err := mergeKnownAndExtras(make(chan int), nil); err == nil || got != nil {
		t.Fatalf("unmarshalable known = %s (%v)", got, err)
	}
	known, extras, err := unmarshalKnownAndExtras[map[string]any]([]byte(`{"a":1,"b":2}`), jsonKeySet("a"))
	if err != nil || known["a"] != json.Number("1") || string(extras["b"]) != "2" || extras["a"] != nil {
		t.Fatalf("known = %v, extras = %v (%v)", known, extras, err)
	}
}
