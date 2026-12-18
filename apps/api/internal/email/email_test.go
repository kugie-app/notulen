package email

import (
	"strings"
	"testing"
)

func TestRenderEveryTemplateInBothLocales(t *testing.T) {
	data := map[string]any{"Name": "Sari", "URL": "https://app.notulen.id/x?t=1", "Inviter": "Budi", "Business": "Toko Maju", "Role": "staff"}
	for key, locales := range Templates {
		for _, loc := range []string{"id", "en"} {
			if _, ok := locales[loc]; !ok {
				t.Errorf("%s has no %s version", key, loc)
				continue
			}
			r, err := Render(key, loc, data, "Dibuat dengan Notulen")
			if err != nil {
				t.Fatalf("%s/%s: %v", key, loc, err)
			}
			if r.Subject == "" || !strings.Contains(r.HTML, "Dibuat dengan Notulen") {
				t.Errorf("%s/%s rendered badly", key, loc)
			}
		}
	}
}

func TestButtonEscapesURL(t *testing.T) {
	r, err := Render("magic_link", "en", map[string]any{"URL": `"><script>`}, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.HTML, "<script>") {
		t.Fatal("URL not escaped")
	}
}
