package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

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
