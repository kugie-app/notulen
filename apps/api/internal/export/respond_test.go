package export_test

import (
	"net/http/httptest"
	"testing"

	"github.com/kugie-app/notulen/apps/api/internal/export"
)

func TestRespondHeaders(t *testing.T) {
	for format, ct := range map[string]string{"xlsx": export.ContentTypes[export.XLSX], "csv": export.ContentTypes[export.CSV], "pdf": export.ContentTypes[export.PDF]} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/x?format="+format, nil)
		if err := export.Respond(w, r, sample()); err != nil {
			t.Fatal(err)
		}
		if got := w.Header().Get("Content-Disposition"); got != `attachment; filename="Neraca_2026-12-31.`+format+`"` {
			t.Fatalf("disposition %q", got)
		}
		if w.Header().Get("Content-Type") != ct || w.Body.Len() == 0 {
			t.Fatalf("%s: content type %q", format, w.Header().Get("Content-Type"))
		}
	}
	w := httptest.NewRecorder()
	if err := export.Respond(w, httptest.NewRequest("GET", "/x", nil), sample()); err != nil || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("json: %v", err)
	}
}
