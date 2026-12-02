package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/filer"
)

func TestFilerHomeRootGuard(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{"member": {HomeDirectory: t.TempDir()}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	app := &App{serviceGeneration: &serviceGeneration{filerSvc: filer.NewService()}}
	for _, path := range []string{".", "/", "nested/..", "/nested/.."} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodDelete, "/?path="+path, nil)
			c.Set("username", "member")
			app.filerFileDelete(c)
			if w.Code != http.StatusForbidden {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
		})
	}
}
