package reimbursements

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/email"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Tx is the transaction a change and its emails share.
type Tx = pgx.Tx

func init() {
	both := func(key string, id, en email.Template) {
		email.Templates[key] = map[string]email.Template{"id": id, "en": en}
	}
	both("reimbursement_waiting",
		email.Template{Subject: "{{.Name}} mengajukan reimburse Rp {{.Amount}}", Body: `<p>{{.Name}} mengajukan <b>{{.Title}}</b> ({{.Number}}) sebesar Rp {{.Amount}} di {{.Business}}.</p>{{button .URL "Lihat dan putuskan"}}`, Text: "{{.Name}} mengajukan {{.Title}} ({{.Number}}) sebesar Rp {{.Amount}} di {{.Business}}.\n\nLihat dan putuskan: {{.URL}}"},
		email.Template{Subject: "{{.Name}} asks to be reimbursed Rp {{.Amount}}", Body: `<p>{{.Name}} sent <b>{{.Title}}</b> ({{.Number}}) for Rp {{.Amount}} at {{.Business}}.</p>{{button .URL "Review it"}}`, Text: "{{.Name}} sent {{.Title}} ({{.Number}}) for Rp {{.Amount}} at {{.Business}}.\n\nReview it: {{.URL}}"})
	both("reimbursement_approved",
		email.Template{Subject: "{{.Number}} disetujui", Body: `<p><b>{{.Title}}</b> sebesar Rp {{.Amount}} disetujui. Anda dikabari lagi saat uangnya dibayar.</p>{{button .URL "Lihat"}}`, Text: "{{.Title}} sebesar Rp {{.Amount}} disetujui. Anda dikabari lagi saat uangnya dibayar.\n\n{{.URL}}"},
		email.Template{Subject: "{{.Number}} was approved", Body: `<p><b>{{.Title}}</b> for Rp {{.Amount}} was approved. We'll let you know when it's paid.</p>{{button .URL "Open"}}`, Text: "{{.Title}} for Rp {{.Amount}} was approved. We'll let you know when it's paid.\n\n{{.URL}}"})
	both("reimbursement_returned",
		email.Template{Subject: "{{.Number}} perlu diperbaiki", Body: `<p>{{.Name}} mengembalikan <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Perbaiki dan kirim ulang"}}`, Text: "{{.Name}} mengembalikan {{.Title}}:\n\n{{.Note}}\n\nPerbaiki dan kirim ulang: {{.URL}}"},
		email.Template{Subject: "{{.Number}} needs a fix", Body: `<p>{{.Name}} returned <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Fix and send again"}}`, Text: "{{.Name}} returned {{.Title}}:\n\n{{.Note}}\n\nFix and send again: {{.URL}}"})
	both("reimbursement_rejected",
		email.Template{Subject: "{{.Number}} ditolak", Body: `<p>{{.Name}} menolak <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Lihat"}}`, Text: "{{.Name}} menolak {{.Title}}:\n\n{{.Note}}\n\n{{.URL}}"},
		email.Template{Subject: "{{.Number}} was rejected", Body: `<p>{{.Name}} rejected <b>{{.Title}}</b>:</p><p>{{.Note}}</p>{{button .URL "Open"}}`, Text: "{{.Name}} rejected {{.Title}}:\n\n{{.Note}}\n\n{{.URL}}"})
	both("reimbursement_paid",
		email.Template{Subject: "Reimburse Rp {{.Amount}} sudah dibayar", Body: `<p>{{.Business}} sudah membayar {{.Number}} sebesar Rp {{.Amount}}.</p>{{button .URL "Lihat"}}`, Text: "{{.Business}} sudah membayar {{.Number}} sebesar Rp {{.Amount}}.\n\n{{.URL}}"},
		email.Template{Subject: "Your reimbursement of Rp {{.Amount}} was paid", Body: `<p>{{.Business}} paid {{.Number}}, Rp {{.Amount}}.</p>{{button .URL "Open"}}`, Text: "{{.Business}} paid {{.Number}}, Rp {{.Amount}}.\n\n{{.URL}}"})
}

// notifyApprovers emails everyone who can take the waiting step.
func notifyApprovers(ctx context.Context, d *app.Deps, tx Tx, h head) error {
	who, err := approvals.Waiting(ctx, tx, Source, h.ID)
	if err != nil {
		return err
	}
	for _, p := range who {
		if err := approvals.Send(ctx, d, tx, "reimbursement_waiting", p, approvals.Mail{Name: h.UserName, Title: h.Title, Number: h.Number, Amount: approvals.Rupiah(h.Total, p.Locale)}, "/approvals?id="+h.ID.String()); err != nil {
			return err
		}
	}
	return nil
}

func notifySubmitter(ctx context.Context, d *app.Deps, tx Tx, h head, decision, note string) error {
	p, err := approvals.Member(ctx, tx, h.UserID)
	if err != nil {
		return err
	}
	return approvals.Send(ctx, d, tx, "reimbursement_"+decision, p, approvals.Mail{Name: tenancy.From(ctx).UserName, Title: h.Title, Number: h.Number, Note: note, Amount: approvals.Rupiah(h.Total, p.Locale)}, "/reimbursements/"+h.ID.String())
}

func notifyPaid(ctx context.Context, d *app.Deps, tx Tx, user *uuid.UUID, _ uuid.UUID, numbers string, total money.D) error {
	p, err := approvals.Member(ctx, tx, user)
	if err != nil {
		return err
	}
	return approvals.Send(ctx, d, tx, "reimbursement_paid", p, approvals.Mail{Number: numbers, Amount: approvals.Rupiah(total, p.Locale)}, "/reimbursements")
}
