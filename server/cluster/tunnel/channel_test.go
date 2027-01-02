package tunnel

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPChannel(t *testing.T) {
	for _, path := range []string{"/filer/download", "/filer/upload", "/shell", "/remote/ssh/id", "/remote/rdp/id", "/remote/vnc/id", "/docker/container/id/exec", "/remote/sftp/id/read", "/docker/container/id/file/write", "/swarm/service/id/logs", "/docker/image/build", "/docker/image/pull", "/compose/docker/app/history"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			if HTTPChannel(httptest.NewRequest(method, "/api"+path, nil)) != Interactive {
				t.Error(path)
			}
		}
	}
	for _, path := range []string{"/overview/bootstrap", "/overview/upgrade", "/overview/version", "/docker/containers", "/system/config", "/remote/hosts", "/remote/credentials"} {
		r := httptest.NewRequest(http.MethodPost, "/api"+path, nil)
		if HTTPChannel(r) != Control {
			t.Error(path)
		}
		r.ContentLength = 2 << 20
		if HTTPChannel(r) != Interactive {
			t.Error("large body")
		}
	}
}
