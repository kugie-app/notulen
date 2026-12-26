package reimbursements

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// There is no tool to approve, return, reject or pay: those are a person's
// decisions. Creating one needs its receipts, which are uploaded in the app.
func init() {
	read := func(name, desc string) app.MCPTool {
		return app.MCPTool{Name: name, Description: desc, Module: tenancy.ModReimbursements, Action: tenancy.View}
	}
	app.RegisterMCPTool(app.MCPToolOf(read("list_reimbursements",
		"List employee reimbursements, newest first. scope: mine (default), approvals (waiting for your decision), decided (you decided), all (needs access to expenses). status approved means it still has to be paid. Approving, rejecting and paying is only possible in Notulen itself."),
		func(ctx context.Context, d *app.Deps, in struct {
			Scope  string `json:"scope,omitempty" jsonschema:"mine, approvals, decided or all"`
			Status string `json:"status,omitempty" jsonschema:"draft, waiting, returned, rejected, approved or paid"`
			Query  string `json:"query,omitempty" jsonschema:"Text in the number, purpose or name of the person"`
			Limit  int    `json:"limit,omitempty" jsonschema:"At most this many, 50 by default, 200 at most"`
			Offset int    `json:"offset,omitempty"`
		}) (map[string]any, error) {
			if in.Limit <= 0 || in.Limit > 200 {
				in.Limit = 50
			}
			rows, err := List(ctx, d.Pool, ListFilter{Scope: in.Scope, Status: in.Status, Query: in.Query, Limit: in.Limit, Offset: in.Offset})
			for i := range rows {
				rows[i].Payout = Payout{} // bank accounts are for the payment screen
			}
			return map[string]any{"reimbursements": rows}, err
		}))
	app.RegisterMCPTool(app.MCPToolOf(read("get_reimbursement",
		"Get one reimbursement by id or number (e.g. RMB/2026/12/0001): receipts, approval steps with notes, effect on the budget, journal and payment."),
		func(ctx context.Context, d *app.Deps, in struct {
			ID     string `json:"id,omitempty" jsonschema:"Id of the reimbursement"`
			Number string `json:"number,omitempty" jsonschema:"Number, when the id is not known"`
		}) (View, error) {
			id, err := uuid.Parse(in.ID)
			if err != nil {
				err := d.Pool.QueryRow(ctx, `SELECT id FROM reimbursements WHERE business_id = $1 AND number = $2 AND number <> ''`, tenancy.From(ctx).ID, strings.TrimSpace(in.Number)).Scan(&id)
				if dbx.IsNoRows(err) {
					return View{}, httpjson.ErrNotFound
				}
				if err != nil {
					return View{}, err
				}
			}
			v, err := Get(ctx, d.Pool, id)
			v.Payout = Payout{}
			if v.Payment != nil {
				v.Payment.PayoutBank, v.Payment.PayoutAccount = "", ""
			}
			return v, err
		}))
}
