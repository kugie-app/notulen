package health

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/buildinfo"
)

func TestReleaseIdentityAndUnconfiguredReadiness(t *testing.T) {
	for _, tc := range []struct {
		path   string
		status int
	}{{"/healthz", 200}, {"/readyz", 503}} {
		w := httptest.NewRecorder()
		Routes(nil).ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status {
			t.Fatalf("%s: status %d", tc.path, w.Code)
		}
		if tc.path == "/healthz" {
			var got map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got["version"] != buildinfo.Version || got["revision"] != buildinfo.Revision {
				t.Fatalf("missing build identity: %v", got)
			}
		}
	}
}
