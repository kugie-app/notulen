package purchaserequests

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/approvals"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/reimbursements"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// There is no tool to send, approve, return or reject: those are a person's
// decisions.
func init() {
	read := func(name, desc string) app.MCPTool {
		return app.MCPTool{Name: name, Description: desc, Module: tenancy.ModReimbursements, Action: tenancy.View}
	}
	app.RegisterMCPTool(app.MCPToolOf(read("list_purchase_requests",
		"List purchase requests (employees asking to buy something), newest first. scope: mine (default), approvals (waiting for your decision), decided (you decided), all (needs access to purchases). Approving and rejecting is only possible in Notulen itself."), mcpList))
	app.RegisterMCPTool(app.MCPToolOf(read("get_purchase_request",
		"Get one purchase request by id or number (e.g. PO/2026/12/0001): lines, reason, supplier, approval steps with notes, effect on the budget, and the purchase order it became."), mcpGet))
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "create_purchase_request", Module: tenancy.ModReimbursements, Action: tenancy.Create, Write: true,
		Description: "Draft a purchase request in your name. It is not sent: open it in Notulen to check it and send it for approval. Category names come from the business's expense categories. Needs Notulen Pro."}, mcpCreate))
}

type mcpListIn struct {
	Scope  string `json:"scope,omitempty" jsonschema:"mine, approvals, decided or all"`
	Status string `json:"status,omitempty" jsonschema:"draft, waiting, returned, rejected or approved"`
	Query  string `json:"query,omitempty" jsonschema:"Text in the number, item, supplier or name of the person"`
	Limit  int    `json:"limit,omitempty" jsonschema:"At most this many, 50 by default, 200 at most"`
	Offset int    `json:"offset,omitempty"`
}

func mcpList(ctx context.Context, d *app.Deps, in mcpListIn) (map[string]any, error) {
	if in.Limit <= 0 || in.Limit > 200 {
		in.Limit = 50
	}
	rows, err := List(ctx, d.Pool, ListFilter{Scope: in.Scope, Status: in.Status, Query: in.Query, Limit: in.Limit, Offset: in.Offset})
	return map[string]any{"requests": rows}, err
}

type mcpGetIn struct {
	ID     string `json:"id,omitempty" jsonschema:"Id of the request"`
	Number string `json:"number,omitempty" jsonschema:"Number, when the id is not known"`
}

func mcpGet(ctx context.Context, d *app.Deps, in mcpGetIn) (View, error) {
	id, err := uuid.Parse(in.ID)
	if err != nil {
		err := d.Pool.QueryRow(ctx, `SELECT id FROM purchase_requests WHERE business_id = $1 AND number = $2 AND number <> ''`, tenancy.From(ctx).ID, strings.TrimSpace(in.Number)).Scan(&id)
		if dbx.IsNoRows(err) {
			return View{}, httpjson.ErrNotFound
		}
		if err != nil {
			return View{}, err
		}
	}
	return Get(ctx, d.Pool, id)
}

type mcpCreateIn struct {
	Supplier   string `json:"supplier" jsonschema:"Name of the supplier; an existing one is matched by name"`
	Department string `json:"department,omitempty" jsonschema:"Department name; yours when empty"`
	NeededBy   string `json:"needed_by,omitempty" jsonschema:"YYYY-MM-DD"`
	Reason     string `json:"reason" jsonschema:"Why it is needed; approvers read this first"`
	PPN        string `json:"ppn,omitempty" jsonschema:"none, excluded (added to the prices) or included; the supplier's setting when empty"`
	Lines      []struct {
		Description string `json:"description"`
		Category    string `json:"category" jsonschema:"Name of the expense category"`
		Qty         string `json:"qty" jsonschema:"Decimal string"`
		UnitPrice   string `json:"unit_price" jsonschema:"Decimal string"`
	} `json:"lines"`
}

func mcpCreate(ctx context.Context, d *app.Deps, in mcpCreateIn) (View, error) {
	b := tenancy.From(ctx)
	req := Input{SupplierName: in.Supplier, Reason: in.Reason, PPN: in.PPN}
	f := map[string]string{}
	if in.NeededBy != "" {
		if err := req.NeededBy.UnmarshalJSON([]byte(strconv.Quote(in.NeededBy))); err != nil {
			f["needed_by"] = "invalid"
		}
	}
	var id uuid.UUID
	err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error {
		if err := Setup(ctx, tx); err != nil {
			return err
		}
		var supplier uuid.UUID
		var ppn string
		err := tx.QueryRow(ctx, `SELECT id, CASE WHEN NOT is_pkp THEN 'none' WHEN prices_include_tax THEN 'included' ELSE 'excluded' END FROM contacts
			WHERE business_id = $1 AND is_supplier AND NOT is_archived AND lower(name) = lower(btrim($2)) ORDER BY created_at LIMIT 1`, b.ID, in.Supplier).Scan(&supplier, &ppn)
		switch {
		case err == nil:
			req.SupplierID = &supplier
			if req.PPN == "" {
				req.PPN = ppn
			}
		case !dbx.IsNoRows(err):
			return err
		}
		departments, own, err := approvals.DepartmentOptions(ctx, tx)
		if err != nil {
			return err
		}
		req.DepartmentID = own
		if in.Department != "" {
			req.DepartmentID = nil
			for _, x := range departments {
				if strings.EqualFold(x.Name, strings.TrimSpace(in.Department)) {
					req.DepartmentID = &x.ID
				}
			}
			if req.DepartmentID == nil {
				f["department"] = "not_found"
			}
		}
		cats, err := reimbursements.Categories(ctx, tx, false)
		if err != nil {
			return err
		}
		for i, l := range in.Lines {
			line := LineInput{Description: l.Description}
			for _, c := range cats {
				if strings.EqualFold(c.Name, strings.TrimSpace(l.Category)) {
					line.CategoryID = &c.ID
				}
			}
			if line.CategoryID == nil {
				names := make([]string, len(cats))
				for j, c := range cats {
					names[j] = c.Name
				}
				f[lineField(i, "category")] = "not_found, use one of: " + strings.Join(names, ", ")
			}
			if line.Qty, err = money.Parse(l.Qty); err != nil {
				f[lineField(i, "qty")] = "invalid"
			}
			if line.UnitPrice, err = money.Parse(l.UnitPrice); err != nil {
				f[lineField(i, "unit_price")] = "invalid"
			}
			req.Lines = append(req.Lines, line)
		}
		if len(f) > 0 {
			return httpjson.Invalid(f)
		}
		id, err = Save(ctx, d, tx, nil, req)
		return err
	})
	if err != nil {
		return View{}, err
	}
	return Get(ctx, d.Pool, id)
}
