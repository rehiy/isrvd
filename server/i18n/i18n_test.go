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
