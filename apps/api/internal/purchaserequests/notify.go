package purchaserequests

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	both := func(key string, id, en email.Template) {
		email.Templates[key] = map[string]email.Template{"id": id, "en": en}
	}
	both("purchase_request_waiting",
		email.Template{Subject: "{{.Name}} minta membeli {{.Title}}, Rp {{.Amount}}", Body: `<p>{{.Name}} minta membeli <b>{{.Title}}</b> ({{.Number}}) sebesar Rp {{.Amount}} di {{.Business}}.</p><p>{{.Note}}</p>{{button .URL "Lihat dan putuskan"}}`, Text: "{{.Name}} minta membeli {{.Title}} ({{.Number}}) sebesar Rp {{.Amount}} di {{.Business}}.\n\n{{.Note}}\n\nLihat dan putuskan: {{.URL}}"},
		email.Template{Subject: "{{.Name}} asks to buy {{.Title}}, Rp {{.Amount}}", Body: `<p>{{.Name}} asks to buy <b>{{.Title}}</b> ({{.Number}}) for Rp {{.Amount}} at {{.Business}}.</p><p>{{.Note}}</p>{{button .URL "Review it"}}`, Text: "{{.Name}} asks to buy {{.Title}} ({{.Number}}) for Rp {{.Amount}} at {{.Business}}.\n\n{{.Note}}\n\nReview it: {{.URL}}"})
	both("purchase_request_approved",
		email.Template{Subject: "{{.Number}} disetujui", Body: `<p><b>{{.Title}}</b> sebesar Rp {{.Amount}} disetujui. PO {{.Number}} siap dikirim ke supplier.</p>{{button .URL "Lihat"}}`, Text: "{{.Title}} sebesar Rp {{.Amount}} disetujui. PO {{.Number}} siap dikirim ke supplier.\n\n{{.URL}}"},
		email.Template{Subject: "{{.Number}} was approved", Body: `<p><b>{{.Title}}</b> for Rp {{.Amount}} was approved. Order {{.Number}} is ready to send to the supplier.</p>{{button .URL "Open"}}`, Text: "{{.Title}} for Rp {{.Amount}} was approved. Order {{.Number}} is ready to send to the supplier.\n\n{{.URL}}"})
	both("purchase_request_returned",
		email.Template{Subject: "{{.Number}} perlu diperbaiki", Body: `<p>{{.Name}} mengembalikan <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Perbaiki dan kirim ulang"}}`, Text: "{{.Name}} mengembalikan {{.Title}}:\n\n{{.Note}}\n\nPerbaiki dan kirim ulang: {{.URL}}"},
		email.Template{Subject: "{{.Number}} needs a fix", Body: `<p>{{.Name}} returned <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Fix and send again"}}`, Text: "{{.Name}} returned {{.Title}}:\n\n{{.Note}}\n\nFix and send again: {{.URL}}"})
	both("purchase_request_rejected",
		email.Template{Subject: "{{.Number}} ditolak", Body: `<p>{{.Name}} menolak <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Lihat"}}`, Text: "{{.Name}} menolak {{.Title}}:\n\n{{.Note}}\n\n{{.URL}}"},
		email.Template{Subject: "{{.Number}} was rejected", Body: `<p>{{.Name}} rejected <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Open"}}`, Text: "{{.Name}} rejected {{.Title}}:\n\n{{.Note}}\n\n{{.URL}}"})
}

// notifyApprovers emails everyone who can take the waiting step.
func notifyApprovers(ctx context.Context, d *app.Deps, tx pgx.Tx, h head) error {
	who, err := approvals.Waiting(ctx, tx, Source, h.ID)
	if err != nil {
		return err
	}
	for _, p := range who {
		if err := approvals.Send(ctx, d, tx, "purchase_request_waiting", p, approvals.Mail{Name: h.UserName, Title: h.Title, Number: h.Number, Note: h.Reason,
			Amount: approvals.Rupiah(h.Total, p.Locale)}, "/approvals?id="+h.ID.String()); err != nil {
			return err
		}
	}
	return nil
}

func notifySubmitter(ctx context.Context, d *app.Deps, tx pgx.Tx, h head, decision, note string) error {
	p, err := approvals.Member(ctx, tx, h.UserID)
	if err != nil {
		return err
	}
	return approvals.Send(ctx, d, tx, "purchase_request_"+decision, p, approvals.Mail{Name: tenancy.From(ctx).UserName, Title: h.Title, Number: h.Number, Note: note,
		Amount: approvals.Rupiah(h.Total, p.Locale)}, "/purchase-requests/"+h.ID.String())
}
