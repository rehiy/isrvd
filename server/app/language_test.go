package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"

	"isrvd/server/i18n"
)

func TestLanguageMiddleware(t *testing.T) {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Writer.Header().Add("Vary", "Origin")
		c.Next()
	}, languageMiddleware)
	router.GET("/", func(c *gin.Context) {
		if got := i18n.FromContext(c.Request.Context()); got != i18n.Parse("en") {
			t.Errorf("request context language = %q, want en", got)
		}
		respondError(c, http.StatusBadRequest, "请求失败")
	})
	r := httptest.NewRequest(http.MethodGet, "/?lang=en", nil)
	r.Header.Set("Accept-Language", "zh-Hans")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	if got := w.Header().Values("Vary"); !slices.Equal(got, []string{"Origin", "Accept-Language"}) {
		t.Errorf("Vary = %v, want [Origin Accept-Language]", got)
	}
	var response APIResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Message != "request failed" {
		t.Errorf("message = %q, want request failed", response.Message)
	}
}

func TestAPINoRouteLanguage(t *testing.T) {
	app := &App{Engine: gin.New()}
	app.initStaticRoutes(http.FS(fstest.MapFS{"index.html": {Data: []byte("spa entry")}}))
	for _, path := range []string{"/api", "/api/unregistered?lang=en"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if path == "/api" {
			r.Header.Set("Accept-Language", "en")
		} else {
			r.Header.Set("Accept-Language", "ja")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		var response APIResponse
		if w.Code != http.StatusNotFound || w.Header().Get("Vary") != "Accept-Language" || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Success || response.Message != "api not found" {
			t.Fatalf("%s = %d, %v, %q", path, w.Code, w.Header(), w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/apiculture", nil))
	if w.Code != http.StatusOK || w.Body.String() != "spa entry" {
		t.Fatalf("non-API path = %d, %q", w.Code, w.Body.String())
	}
}
