package mcp

import (
	"html/template"
	"net/http"
)

type pageBusiness struct {
	ID, Name, Role string
	Pro, Checked   bool
}

type pageData struct {
	Title, Message string
	// Consent form; empty for message pages.
	Client, RedirectHost, User string
	RequestID, CSRF, Action    string
	Businesses                 []pageBusiness
}

// The consent screen is the only HTML the API serves. It follows Notulen's
// visual language: white surface, ink #0C0A08, highlight #E4F222, Geist.
var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="referrer" content="no-referrer"><meta name="robots" content="noindex">
<title>{{.Title}} · Notulen</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Geist:wght@400;500;600&family=Geist+Mono:wght@400;500&display=swap" rel="stylesheet">
<style>
*{box-sizing:border-box}
body{margin:0;background:#F4F2F0;color:#0C0A08;font-family:Geist,-apple-system,"Segoe UI",Roboto,sans-serif;font-size:14px;line-height:20px;-webkit-font-smoothing:antialiased}
.wrap{min-height:100vh;display:flex;align-items:center;justify-content:center;padding:24px}
.card{width:100%;max-width:440px;background:#fff;border:1px solid #E5E7EB;border-radius:12px;padding:32px}
.brand{display:flex;align-items:center;gap:8px;font-weight:600;font-size:15px;margin-bottom:24px}
.mark{width:22px;height:22px;border-radius:6px;background:#0C0A08;color:#E4F222;display:flex;align-items:center;justify-content:center;font-size:13px;font-weight:600}
h1{font-size:20px;line-height:28px;font-weight:600;margin:0 0 8px;letter-spacing:-.01em}
p{margin:0 0 16px;color:#3B3936}.dim{color:#6D6C6B;font-size:13px}
.hl{background:#E4F222;padding:0 4px;border-radius:3px}
.label{font-size:12px;font-weight:500;color:#6D6C6B;text-transform:uppercase;letter-spacing:.04em;margin:20px 0 8px}
.biz{display:flex;align-items:center;gap:12px;border:1px solid #E5E7EB;border-radius:8px;padding:12px;margin-bottom:8px;cursor:pointer}
.biz:hover{border-color:#0C0A08}.biz input{accent-color:#0C0A08;margin:0}
.biz .n{font-weight:500}.biz .r{color:#6D6C6B;font-size:12px}
.tag{margin-left:auto;font-family:"Geist Mono",monospace;font-size:11px;background:#0C0A08;color:#E4F222;border-radius:4px;padding:1px 6px}
ul{margin:0 0 16px;padding-left:18px;color:#3B3936}li{margin:4px 0}
.row{display:flex;gap:8px;margin-top:24px}
button{flex:1;font:inherit;font-weight:500;border-radius:8px;padding:10px 16px;cursor:pointer;border:1px solid #0C0A08}
.primary{background:#0C0A08;color:#fff}.primary:hover{background:#2A2724}
.secondary{background:#fff;color:#0C0A08;border-color:#E5E7EB}.secondary:hover{border-color:#0C0A08}
.foot{margin-top:20px;font-size:12px;color:#9A9896}
</style></head>
<body><div class="wrap"><div class="card">
<div class="brand"><span class="mark">N</span>Notulen</div>
{{if .RequestID}}
<h1>Hubungkan <span class="hl">{{.Client}}</span> ke Notulen?</h1>
<p>Agen AI ini akan bekerja atas nama <b>{{.User}}</b> di satu usaha yang Anda pilih, dengan hak akses peran Anda di usaha itu.</p>
<ul>
<li>Membaca akun, saldo, jurnal dan laporan.</li>
<li>Membuat dan membalik jurnal hanya untuk usaha dengan paket Pro.</li>
<li>Setiap perubahan tercatat di jejak audit sebagai agen.</li>
</ul>
<form method="post" action="{{.Action}}">
<input type="hidden" name="request_id" value="{{.RequestID}}"><input type="hidden" name="csrf" value="{{.CSRF}}">
{{if .Businesses}}
<div class="label">Pilih usaha</div>
{{range .Businesses}}<label class="biz"><input type="radio" name="business_id" value="{{.ID}}" required{{if .Checked}} checked{{end}}>
<span><span class="n">{{.Name}}</span><br><span class="r">{{.Role}}</span></span>{{if .Pro}}<span class="tag">PRO</span>{{end}}</label>
{{end}}
<div class="row"><button class="secondary" type="submit" name="decision" value="deny" formnovalidate>Tolak</button>
<button class="primary" type="submit" name="decision" value="approve">Izinkan</button></div>
{{else}}
<p class="dim">Anda belum punya usaha di Notulen. Buat usaha dulu, lalu hubungkan ulang.</p>
<div class="row"><button class="secondary" type="submit" name="decision" value="deny">Tutup</button></div>
{{end}}
</form>
<p class="foot">Anda akan diarahkan kembali ke {{.RedirectHost}}. Cabut akses kapan saja di Pengaturan &rsaquo; Agen AI.</p>
{{else}}
<h1>{{.Title}}</h1>
{{if .Message}}<p>{{.Message}}</p>{{end}}
{{end}}
</div></div></body></html>`))

func (o *OAuth) page(w http.ResponseWriter, status int, d pageData) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; form-action 'self' https: http://localhost:* http://127.0.0.1:*; frame-ancestors 'none'; base-uri 'none'")
	w.WriteHeader(status)
	_ = pageTmpl.Execute(w, d)
}
