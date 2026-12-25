package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/docker/docker/pkg/stdcopy"
	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/httpd"

	pkgdocker "isrvd/pkgs/docker"
	"isrvd/server/config"
	"isrvd/server/service/docker"
	"isrvd/server/service/swarm"
)

func TestLogRoutesNegotiateResponse(t *testing.T) {
	const dockerPath = "/api/docker/container/:id/logs"
	const swarmPath = "/api/swarm/service/:id/logs"
	const eventStream = "text/event-stream"
	const snapshot = "snapshot tail=17"

	var daemon appCluster
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/logs") {
			daemon.serve("docker", w, r)
			return
		}
		query := r.URL.Query()
		mode := "snapshot"
		if query.Get("follow") == "1" {
			mode = "stream"
		}
		_, _ = io.WriteString(stdcopy.NewStdWriter(w, stdcopy.Stdout), mode+" tail="+query.Get("tail"))
		if query.Get("tail") == "18" {
			_, _ = w.Write([]byte{byte(stdcopy.Stderr), 0, 0, 0, 0, 0, 0, 2, 'x'})
		}
	}))
	t.Cleanup(engine.Close)

	app, routes := middlewareApp(t)
	cfg := *config.Current()
	cfg.Members = map[string]*config.MemberConfig{
		"reader": {Username: "reader", Permissions: []string{"GET " + dockerPath, "GET " + swarmPath}},
		"guest":  {Username: "guest"},
	}
	config.Publish(&cfg)
	dockerSvc, err := docker.NewService(&config.DockerConfig{Host: "tcp" + strings.TrimPrefix(engine.URL, "http")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dockerSvc.Raw().Close() })
	app.dockerSvc = dockerSvc
	app.swarmSvc, err = swarm.NewService(t.Context(), dockerSvc.Raw())
	if err != nil {
		t.Fatal(err)
	}
	group := app.Group(APINamespace, app.authMiddleware(routes), app.permMiddleware(routes))
	for _, route := range app.collectRoutes() {
		app.registerRoute(group, route)
	}

	for _, routePath := range []string{dockerPath, swarmPath} {
		path := strings.Replace(routePath, ":id", "sample", 1) + "?tail=17"
		req, w := middlewareRequest(http.MethodGet, path, "guest")
		req.Header.Set("Accept", eventStream)
		app.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s without log permission = %d, want 403: %s", routePath, w.Code, w.Body)
		}

		for _, tt := range []struct {
			name   string
			accept []string
			sse    bool
		}{
			{name: "default JSON"},
			{name: "EventSource", accept: []string{eventStream}, sse: true},
			{name: "quality", accept: []string{eventStream + ";q=0.5"}},
			{name: "parameter", accept: []string{eventStream + ";charset=utf-8"}},
			{name: "mixed types", accept: []string{eventStream + ", application/json"}},
			{name: "multiple headers", accept: []string{eventStream, "application/json"}},
			{name: "wildcard", accept: []string{"text/*"}},
		} {
			t.Run(routePath+"/"+tt.name, func(t *testing.T) {
				req, w := middlewareRequest(http.MethodGet, path, "reader")
				for _, accept := range tt.accept {
					req.Header.Add("Accept", accept)
				}
				app.ServeHTTP(w, req)
				vary := w.Header().Values("Vary")
				if w.Code != http.StatusOK || !slices.Contains(vary, "Accept") {
					t.Fatalf("status = %d, Vary = %v: %s", w.Code, vary, w.Body)
				}
				contentType := w.Header().Get("Content-Type")
				if tt.sse {
					if !strings.HasPrefix(contentType, eventStream) || !w.Flushed || w.Body.String() != "data: \"stream tail=17\"\n\nevent: end\ndata: done\n\n" {
						t.Fatalf("expected flushed SSE, got type %q and body %q", contentType, w.Body.String())
					}
					return
				}
				var body struct {
					Success bool `json:"success"`
					Payload struct {
						Logs []string `json:"logs"`
					} `json:"payload"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); !strings.HasPrefix(contentType, "application/json") || err != nil || !body.Success || !slices.Equal(body.Payload.Logs, []string{snapshot}) {
					t.Fatalf("expected JSON snapshot, got type %q and body %q (decode error: %v)", contentType, w.Body.String(), err)
				}
			})
		}

		t.Run(routePath+"/truncated Docker frame", func(t *testing.T) {
			path := strings.Replace(routePath, ":id", "sample", 1) + "?tail=18"
			req, w := middlewareRequest(http.MethodGet, path, "reader")
			req.Header.Set("Accept", eventStream)
			app.ServeHTTP(w, req)
			const want = "data: \"stream tail=18\"\n\nevent: error\ndata: unexpected EOF\n\n"
			if w.Code != http.StatusOK || !w.Flushed || w.Body.String() != want {
				t.Fatalf("expected complete logs followed by SSE error, got status %d and body %q", w.Code, w.Body.String())
			}
		})
	}
}

func TestLogStreamPreservesTextAcrossWrites(t *testing.T) {
	const text = "first 日\r\n\nlast\rpart"
	resp := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(resp)
	c.Request = httptest.NewRequest(http.MethodGet, "/logs", nil)
	respondLogStream(c, func(_ context.Context, out io.Writer) {
		w := out.(httpd.Writer)
		for i := range len(text) {
			if n, err := w.Write([]byte{text[i]}); n != 1 || err != nil {
				t.Fatalf("write = %d, %v", n, err)
			}
		}
		if err := w.WriteEvent("end", "done"); err != nil {
			t.Fatal(err)
		}
	})
	var got strings.Builder
	for frame := range strings.SplitSeq(resp.Body.String(), "\n\n") {
		if data, ok := strings.CutPrefix(frame, "data: "); ok {
			var fragment string
			if err := json.Unmarshal([]byte(data), &fragment); err != nil {
				t.Fatal(err)
			}
			got.WriteString(fragment)
		}
	}
	if got.String() != text || !strings.HasSuffix(resp.Body.String(), "event: end\ndata: done\n\n") {
		t.Fatalf("reassembled log = %q, want %q and end event", got.String(), text)
	}
}

func TestLogStreamWriteTimeout(t *testing.T) {
	for _, event := range []string{"data", "heartbeat"} {
		t.Run(event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				resp := &logDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
				c, _ := gin.CreateTestContext(resp)
				c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/logs", nil)
				r, pipe := io.Pipe()
				defer pipe.Close()
				wantElapsed := logWriteTimeout + 25*time.Second
				if event == "data" {
					wantElapsed = logWriteTimeout
					go func() { _, _ = io.WriteString(pipe, "sample") }()
				}
				started := time.Now()
				respondLogStream(c, func(ctx context.Context, w io.Writer) {
					if err := pkgdocker.LogStream(ctx, w, r, true, "sample"); err != nil || ctx.Err() == nil {
						t.Fatalf("log stream = %v, context = %v; want cancellation", err, ctx.Err())
					}
				})
				if elapsed := time.Since(started); elapsed != wantElapsed || resp.flushes != 2 || !resp.deadline.IsZero() {
					t.Fatalf("elapsed = %v (want %v), flushes = %d, deadline = %v", elapsed, wantElapsed, resp.flushes, resp.deadline)
				}
				if _, err := io.WriteString(pipe, "after timeout"); !errors.Is(err, io.ErrClosedPipe) {
					t.Fatalf("log reader still open: %v", err)
				}
			})
		})
	}
}

type logDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
	flushes  int
}

func (w *logDeadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func (w *logDeadlineRecorder) FlushError() error {
	w.flushes++
	if w.flushes == 1 {
		w.Flush()
		return nil
	}
	if remaining := time.Until(w.deadline); remaining == logWriteTimeout {
		time.Sleep(remaining)
		return os.ErrDeadlineExceeded
	}
	return errors.New("missing SSE write deadline")
}
