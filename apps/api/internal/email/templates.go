package email

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	texttemplate "text/template"
)

// Template is one email in one language. Subject and Text are text/template;
// Body is html/template rendered inside the shared layout.
type Template struct {
	Subject string
	Body    string // HTML fragment
	Text    string
}

// Templates holds every email by key and locale ("id", "en"). Modules add
// their own entries in init() (e.g. sales adds "invoice" and "reminder").
var Templates = map[string]map[string]Template{
	"verify_email": {
		"id": {Subject: "Konfirmasi email Anda", Body: `<p>Halo {{.Name}},</p><p>Klik tombol di bawah untuk mengonfirmasi email Anda di Notulen.</p>{{button .URL "Konfirmasi email"}}<p class="dim">Tautan berlaku 24 jam.</p>`, Text: "Halo {{.Name}},\n\nKonfirmasi email Anda: {{.URL}}\n\nTautan berlaku 24 jam."},
		"en": {Subject: "Confirm your email", Body: `<p>Hi {{.Name}},</p><p>Click the button below to confirm your email for Notulen.</p>{{button .URL "Confirm email"}}<p class="dim">The link is valid for 24 hours.</p>`, Text: "Hi {{.Name}},\n\nConfirm your email: {{.URL}}\n\nThe link is valid for 24 hours."},
	},
	"magic_link": {
		"id": {Subject: "Tautan masuk ke Notulen", Body: `<p>Klik tombol di bawah untuk masuk ke Notulen.</p>{{button .URL "Masuk"}}<p class="dim">Tautan berlaku 15 menit dan hanya bisa dipakai sekali. Abaikan email ini jika Anda tidak memintanya.</p>`, Text: "Masuk ke Notulen: {{.URL}}\n\nTautan berlaku 15 menit."},
		"en": {Subject: "Your Notulen sign-in link", Body: `<p>Click the button below to sign in to Notulen.</p>{{button .URL "Sign in"}}<p class="dim">The link is valid for 15 minutes and works once. Ignore this email if you didn't ask for it.</p>`, Text: "Sign in to Notulen: {{.URL}}\n\nThe link is valid for 15 minutes."},
	},
	"reset_password": {
		"id": {Subject: "Atur ulang kata sandi", Body: `<p>Klik tombol di bawah untuk membuat kata sandi baru.</p>{{button .URL "Atur ulang kata sandi"}}<p class="dim">Tautan berlaku 1 jam.</p>`, Text: "Atur ulang kata sandi: {{.URL}}"},
		"en": {Subject: "Reset your password", Body: `<p>Click the button below to choose a new password.</p>{{button .URL "Reset password"}}<p class="dim">The link is valid for 1 hour.</p>`, Text: "Reset your password: {{.URL}}"},
	},
	"invite": {
		"id": {Subject: "{{.Inviter}} mengundang Anda ke {{.Business}} di Notulen", Body: `<p>{{.Inviter}} mengundang Anda bergabung ke pembukuan <b>{{.Business}}</b> sebagai {{.Role}}.</p>{{button .URL "Terima undangan"}}`, Text: "{{.Inviter}} mengundang Anda ke {{.Business}}: {{.URL}}"},
		"en": {Subject: "{{.Inviter}} invited you to {{.Business}} on Notulen", Body: `<p>{{.Inviter}} invited you to the books of <b>{{.Business}}</b> as {{.Role}}.</p>{{button .URL "Accept invite"}}`, Text: "{{.Inviter}} invited you to {{.Business}}: {{.URL}}"},
	},
}

const layout = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><style>
body{margin:0;background:#F4F2F0;font-family:Geist,-apple-system,Segoe UI,Roboto,sans-serif;color:#0C0A08;font-size:14px;line-height:20px}
.wrap{max-width:560px;margin:0 auto;padding:32px 16px}.card{background:#fff;border:1px solid #E5E7EB;border-radius:12px;padding:32px}
.btn{display:inline-block;background:#0C0A08;color:#fff!important;text-decoration:none;padding:10px 16px;border-radius:8px;font-weight:500;margin:8px 0 16px}
.dim{color:#6D6C6B;font-size:13px}.foot{color:#9A9896;font-size:12px;text-align:center;margin-top:16px}
</style></head><body><div class="wrap"><div class="card">{{.Body}}</div><p class="foot">{{.Footer}}</p></div></body></html>`

var funcs = template.FuncMap{
	"button": func(url, label string) template.HTML {
		return template.HTML(fmt.Sprintf(`<a class="btn" href="%s">%s</a>`, template.HTMLEscapeString(url), template.HTMLEscapeString(label)))
	},
}

// Rendered is a ready-to-send subject and bodies.
type Rendered struct{ Subject, HTML, Text string }

// Render renders key in locale (falls back to "id"). footer is shown under
// the card, e.g. "Dibuat dengan Notulen" on Free plans; empty hides it.
func Render(key, locale string, data any, footer string) (Rendered, error) {
	byLocale, ok := Templates[key]
	if !ok {
		return Rendered{}, fmt.Errorf("email: unknown template %q", key)
	}
	t, ok := byLocale[locale]
	if !ok {
		t = byLocale["id"]
	}
	subject, err := execText(t.Subject, data)
	if err != nil {
		return Rendered{}, err
	}
	text, err := execText(t.Text, data)
	if err != nil {
		return Rendered{}, err
	}
	body, err := template.New("body").Funcs(funcs).Parse(t.Body)
	if err != nil {
		return Rendered{}, err
	}
	var bodyBuf bytes.Buffer
	if err := body.Execute(&bodyBuf, data); err != nil {
		return Rendered{}, err
	}
	var out bytes.Buffer
	if err := template.Must(template.New("layout").Parse(layout)).Execute(&out, map[string]any{
		"Body": template.HTML(bodyBuf.String()), "Footer": footer,
	}); err != nil {
		return Rendered{}, err
	}
	if footer != "" {
		text += "\n\n--\n" + footer
	}
	return Rendered{Subject: strings.TrimSpace(subject), HTML: out.String(), Text: text}, nil
}

func execText(src string, data any) (string, error) {
	t, err := texttemplate.New("t").Parse(src)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}
