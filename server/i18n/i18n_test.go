package i18n

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestLanguage(t *testing.T) {
	for _, tc := range []struct {
		name, target, accept, want string
	}{
		{"query wins", "/?lang=zh-Hans", "en", "请求失败"},
		{"empty query uses header", "/?lang=", "en-GB", "request failed"},
		{"weighted header", "/", "zh-Hans;q=0.5,en;q=0.8", "request failed"},
		{"unknown query uses default", "/?lang=unknown", "en", "请求失败"},
		{"default", "/", "", "请求失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, tc.target, nil)
			r.Header.Set("Accept-Language", tc.accept)
			if got := TR(r, "请求失败"); got != tc.want {
				t.Errorf("TR = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseQuality(t *testing.T) {
	for _, tc := range []struct {
		name, spec string
		want       Lang
	}{
		{"q zero excluded", "en;q=0", Default},
		{"q zero falls to next", "en;q=0,zh-Hans;q=0.1", Parse("zh-Hans")},
		{"invalid weight excluded", "en;q=abc", Default},
		{"NaN excluded", "en;q=NaN", Default},
		{"Inf excluded", "en;q=Inf", Default},
		{"negative excluded", "en;q=-1", Default},
		{"above one excluded", "en;q=2", Default},
		{"valid weight picks highest", "zh-Hans;q=0.2,en;q=0.9", Parse("en")},
		{"no weight means 1", "en", Parse("en")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Parse(tc.spec); got != tc.want {
				t.Errorf("Parse(%q) = %q, want %q", tc.spec, got, tc.want)
			}
		})
	}
}

func TestContextLanguage(t *testing.T) {
	ctx := context.Background()
	if got := TC(WithLanguage(ctx, Parse("en")), "请求失败"); got != "request failed" {
		t.Errorf("TC with English = %q", got)
	}
	for _, ctx := range []context.Context{nil, ctx, WithLanguage(ctx, "unknown")} {
		if got := TC(ctx, "请求失败"); got != "请求失败" {
			t.Errorf("TC without known context language = %q", got)
		}
	}
}
