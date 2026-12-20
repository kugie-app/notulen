// Package search is the business-wide search behind the web app's command
// palette (Cmd+K): documents, contacts, items, accounts and journals that
// match a text, each kind only when the caller may view it.
package search

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

func init() {
	app.Register(app.Module{Name: "search", Mount: Mount})
}

// Mount adds GET /search?q=&limit=.
func Mount(r chi.Router, d *app.Deps) {
	r.Method("GET", "/search", httpjson.Handler(func(w http.ResponseWriter, r *http.Request) error {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		res, err := Run(r.Context(), d.Pool, r.URL.Query().Get("q"), limit)
		if err != nil {
			return err
		}
		httpjson.OK(w, map[string]any{"results": res})
		return nil
	}))
}

// Result is one match. Type names the kind (invoice, bill, expense,
// contact, item, account, journal); the web app turns it into a link.
type Result struct {
	Type     string   `json:"type"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Amount   *money.D `json:"amount,omitempty"`
	Status   string   `json:"status,omitempty"`
}

type source struct {
	typ    string
	module tenancy.Module
	sql    string // $1 business, $2 pattern, $3 limit; selects id, title, subtitle, amount, status
}

var sources = []source{
	{"invoice", tenancy.ModSales, `SELECT i.id::text, i.number, c.name || ' · ' || to_char(i.date, 'YYYY-MM-DD'), i.total, i.state
		FROM sales_invoices i JOIN contacts c ON c.id = i.contact_id
		WHERE i.business_id = $1 AND (i.number ILIKE $2 OR i.reference ILIKE $2 OR c.name ILIKE $2) ORDER BY i.date DESC, i.number DESC LIMIT $3`},
	{"bill", tenancy.ModPurchases, `SELECT p.id::text, p.number, c.name || COALESCE(NULLIF(' · ' || p.supplier_invoice_number, ' · '), '') || ' · ' || to_char(p.date, 'YYYY-MM-DD'), p.total, p.status
		FROM purchase_bills p JOIN contacts c ON c.id = p.supplier_id
		WHERE p.business_id = $1 AND (p.number ILIKE $2 OR p.supplier_invoice_number ILIKE $2 OR c.name ILIKE $2) ORDER BY p.date DESC, p.number DESC LIMIT $3`},
	{"expense", tenancy.ModExpenses, `SELECT e.id::text, e.number, COALESCE(c.name || ' · ', '') || COALESCE(NULLIF(e.memo, '') || ' · ', '') || to_char(e.date, 'YYYY-MM-DD'), e.total, e.status
		FROM expenses e LEFT JOIN contacts c ON c.id = e.contact_id
		WHERE e.business_id = $1 AND (e.number ILIKE $2 OR e.memo ILIKE $2 OR c.name ILIKE $2) ORDER BY e.date DESC LIMIT $3`},
	{"contact", tenancy.ModContacts, `SELECT id::text, name, concat_ws(' · ', code, NULLIF(company, ''), NULLIF(billing_city, '')), NULL::numeric, ''
		FROM contacts WHERE business_id = $1 AND NOT is_archived
		AND (name ILIKE $2 OR company ILIKE $2 OR code ILIKE $2 OR tax_id_number ILIKE $2) ORDER BY name LIMIT $3`},
	{"item", tenancy.ModInventory, `SELECT id::text, name, concat_ws(' · ', code, NULLIF(sku, '')), sell_price, ''
		FROM items WHERE business_id = $1 AND (name ILIKE $2 OR code ILIKE $2 OR sku ILIKE $2 OR barcode ILIKE $2) ORDER BY name LIMIT $3`},
	{"account", tenancy.ModLedger, `SELECT id::text, code || ' ' || name, category, NULL::numeric, ''
		FROM accounts WHERE business_id = $1 AND NOT is_archived AND (code ILIKE $2 OR name ILIKE $2 OR name_en ILIKE $2) ORDER BY code LIMIT $3`},
	{"journal", tenancy.ModLedger, `SELECT id::text, number, concat_ws(' · ', NULLIF(memo, ''), NULLIF(source_number, ''), to_char(date, 'YYYY-MM-DD')), NULL::numeric, ''
		FROM journal_entries WHERE business_id = $1 AND (number ILIKE $2 OR memo ILIKE $2 OR source_number ILIKE $2) ORDER BY date DESC, created_at DESC LIMIT $3`},
}

// Run searches every kind the caller may view, up to limit results a kind
// (default 5, at most 20).
func Run(ctx context.Context, q dbx.Querier, text string, limit int) ([]Result, error) {
	text = strings.TrimSpace(text)
	out := []Result{}
	if len([]rune(text)) < 2 {
		return out, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	b := tenancy.From(ctx)
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text) + "%"
	for _, s := range sources {
		if !b.Can(s.module, tenancy.View) {
			continue
		}
		rows, err := q.Query(ctx, s.sql, b.ID, like, limit)
		if err != nil {
			return nil, err
		}
		res, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Result, error) {
			r := Result{Type: s.typ}
			var amt *money.D
			err := row.Scan(&r.ID, &r.Title, &r.Subtitle, &amt, &r.Status)
			r.Amount = amt
			return r, err
		})
		if err != nil {
			return nil, err
		}
		out = append(out, res...)
	}
	return out, nil
}
