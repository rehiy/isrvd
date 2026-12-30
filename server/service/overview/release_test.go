package overview

import (
	"context"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestLookupUpdate(t *testing.T) {
	previousTransport, previousVersion := http.DefaultTransport, config.Version
	t.Cleanup(func() { http.DefaultTransport, config.Version = previousTransport, previousVersion })
	config.Version = "v2.9.9"

	const (
		github = "https://github.com/rehiy/isrvd/releases"
		cnb    = "https://cnb.cool/rehiy/isrvd/-/releases"
		latest = "v2.10.0"
	)
	archive := "/download/" + latest + "/isrvd-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	type step struct {
		url      string
		status   int
		location string
	}
	githubLatest := step{github + "/latest", http.StatusFound, github + "/tag/" + latest}
	cnbLatest := step{cnb + "/latest", http.StatusTemporaryRedirect, "/rehiy/isrvd/-/releases/tag/" + latest}
	githubPackage := step{github + archive, http.StatusOK, ""}
	cnbPackage := step{cnb + archive, http.StatusOK, ""}
	denied := step{github + "/latest", http.StatusForbidden, ""}

	for _, tt := range []struct {
		name    string
		china   bool
		steps   []step
		source  string
		version string
	}{
		{"global", false, []step{githubLatest, githubPackage}, github, latest},
		{"China", true, []step{cnbLatest, cnbPackage}, cnb, latest},
		{"current", false, []step{
			{github + "/latest", http.StatusFound, github + "/tag/v2.9.9"},
		}, github, "v2.9.9"},
		{"lagging mirror", false, []step{
			{github + "/latest", http.StatusFound, github + "/tag/v2.9.8"},
			cnbLatest, cnbPackage,
		}, cnb, latest},
		{"forbidden", false, []step{denied, cnbLatest, cnbPackage}, cnb, latest},
		{"CNB unauthorized", true, []step{
			{cnb + "/latest", http.StatusUnauthorized, ""}, githubLatest, githubPackage,
		}, github, latest},
		{"invalid tag", false, []step{
			{github + "/latest", http.StatusFound, github + "/tag/v2.10.0-rc.1"},
			cnbLatest, cnbPackage,
		}, cnb, latest},
		{"foreign redirect", false, []step{
			{github + "/latest", http.StatusFound, "https://example.invalid/rehiy/isrvd/releases/tag/v2.10.0"},
			cnbLatest, cnbPackage,
		}, cnb, latest},
		{"missing package", true, []step{
			cnbLatest, {cnb + archive, http.StatusNotFound, ""}, githubLatest, githubPackage,
		}, github, latest},
		{"legacy fallback", false, []step{
			denied, {cnb + "/latest", http.StatusBadGateway, ""}, {upgradeServer, http.StatusOK, ""},
		}, github, "v2.9.9"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			http.DefaultTransport = releaseTransport(func(req *http.Request) (*http.Response, error) {
				if calls >= len(tt.steps) {
					t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
				}
				want := tt.steps[calls]
				calls++
				res := &http.Response{StatusCode: want.status, Header: make(http.Header), Body: http.NoBody, Request: req}
				if want.url == upgradeServer {
					if req.Method != http.MethodGet || req.URL.Host != "isrvd.rehiy.com" || req.URL.Path != "/update/" || req.URL.Query().Get("ver") != config.Version {
						t.Fatalf("unexpected legacy request: %s %s", req.Method, req.URL)
					}
					res.Body = io.NopCloser(strings.NewReader(`{"version":"v2.9.9","release":"https://github.com/rehiy/isrvd/releases/tag/v2.9.9"}`))
				} else if req.Method != http.MethodHead || req.URL.String() != want.url {
					t.Fatalf("got %s %s, want HEAD %s", req.Method, req.URL, want.url)
				}
				if want.location != "" {
					res.Header.Set("Location", want.location)
				}
				return res, nil
			})
			info, err := lookupUpdate(t.Context(), tt.china)
			wantPackage := ""
			if tt.version == latest {
				wantPackage = tt.source + archive
			}
			if err != nil || calls != len(tt.steps) || info.Version != tt.version || info.Release != tt.source+"/tag/"+tt.version || info.Package != wantPackage {
				t.Fatalf("lookupUpdate = %+v, %v, requests = %d, want %d", info, err, calls, len(tt.steps))
			}
		})
	}

	t.Run("cancel stops fallback", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		calls := 0
		http.DefaultTransport = releaseTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			cancel()
			return nil, req.Context().Err()
		})
		if _, err := lookupUpdate(ctx, false); !errors.Is(err, context.Canceled) || calls != 1 {
			t.Fatalf("canceled lookup = %v, requests = %d", err, calls)
		}
	})
}

func TestReleaseCacheExpiresWithoutUsableSource(t *testing.T) {
	f := installOverviewTransport(t, "US", updateCheckBody("https://pkg.example.invalid/bundle.tar.gz"), http.StatusOK, nil)
	if info := NewService().CheckVersion(t.Context()); !info.HasUpdate {
		t.Fatalf("expected update before expiration: %+v", info)
	}
	versionCacheMu.Lock()
	cacheTime = time.Time{}
	versionCacheMu.Unlock()
	f.checkBody = "invalid"
	if info := NewService().CheckVersion(t.Context()); info.Latest != "" || info.HasUpdate {
		t.Fatalf("expired release should not be offered: %+v", info)
	}
	f.checkBody = `{"version":"v9.9.9","error":"unsupported platform","package":"https://example.invalid"}`
	if info := NewService().CheckVersion(t.Context()); info.Latest != "v9.9.9" || info.HasUpdate {
		t.Fatalf("unsupported platform: %+v", info)
	}
}
