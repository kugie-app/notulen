package imports

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// BatchSize is how many records one commit transaction holds.
const BatchSize = 100

// Options tune a commit.
type Options struct {
	// OpeningDate is the cut-over date for opening balances that have no
	// date of their own (YYYY-MM-DD).
	OpeningDate string `json:"opening_date,omitempty"`
	// From and To limit historical documents (invoices, bills, payments,
	// journals) to a date range (YYYY-MM-DD, inclusive). Empty = no limit.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// SkipInvalid commits the valid rows even when the preview found errors.
	SkipInvalid bool `json:"skip_invalid,omitempty"`
}

// Count is what happened to one entity's records.
type Count struct {
	Rows     int `json:"rows"`
	Created  int `json:"created"`
	Existing int `json:"existing"` // already in the books (matched by code), kept as is
	Skipped  int `json:"skipped"`  // already imported, or outside the date range
	Failed   int `json:"failed"`
}

// Summary is the outcome of a preview or commit.
type Summary struct {
	Entities map[string]*Count `json:"entities"`
	Errors   int               `json:"errors"`
	Warnings int               `json:"warnings"`
}

func (s *Summary) count(entity string) *Count {
	if s.Entities == nil {
		s.Entities = map[string]*Count{}
	}
	c := s.Entities[entity]
	if c == nil {
		c = &Count{}
		s.Entities[entity] = c
	}
	return c
}

// rowErr carries the cell-level problems of one record.
type rowErr struct{ issues []Issue }

func (e *rowErr) Error() string {
	if len(e.issues) == 0 {
		return "invalid row"
	}
	return e.issues[0].Message
}

// skip is returned by a handler that deliberately creates nothing.
type skip struct{ reason string }

func (s skip) Error() string { return s.reason }

// executor runs records against the books of one business.
type executor struct {
	ctx      context.Context
	q        dbx.Querier
	biz      tenancy.Business
	importID uuid.UUID
	opts     Options
	opening  time.Time
	from, to time.Time
	issues   []Issue
	sum      Summary
	cache    map[string]uuid.UUID
	added    []string
	rec      *Record // current record, for warnings
	// dateOrders: file + "\x00" + sheet -> "dmy" or "mdy".
	dateOrders map[string]string
}

func newExecutor(ctx context.Context, importID uuid.UUID, opts Options) (*executor, error) {
	x := &executor{ctx: ctx, biz: tenancy.From(ctx), importID: importID, opts: opts, cache: map[string]uuid.UUID{}, dateOrders: map[string]string{}}
	var err error
	parse := func(s string, dst *time.Time, field string) {
		if s == "" || err != nil {
			return
		}
		t, e := time.Parse("2006-01-02", s)
		if e != nil {
			err = httpjson.Invalid(map[string]string{field: "invalid_date"})
		}
		*dst = t
	}
	parse(opts.OpeningDate, &x.opening, "opening_date")
	parse(opts.From, &x.from, "from")
	parse(opts.To, &x.to, "to")
	return x, err
}

func (x *executor) warn(ref, code, msg string) {
	r := x.rec
	x.issues = append(x.issues, Issue{Level: "warning", File: r.File, Sheet: r.Sheet, Row: r.Row, Cell: ref, Code: code, Message: msg})
	x.sum.Warnings++
}

func (x *executor) info(code, msg string) {
	r := x.rec
	x.issues = append(x.issues, Issue{Level: "info", File: r.File, Sheet: r.Sheet, Row: r.Row, Cell: r.FirstRef, Code: code, Message: msg})
}

// put caches a lookup; entries added while a record fails are dropped.
func (x *executor) put(key string, id uuid.UUID) {
	x.cache[key] = id
	x.added = append(x.added, key)
}

// done returns what an earlier (not undone) import created for key.
func (x *executor) done(entity, key string) (uuid.UUID, bool) {
	var id uuid.UUID
	err := x.q.QueryRow(x.ctx, `
		SELECT r.entity_id FROM import_records r JOIN imports i ON i.id = r.import_id
		WHERE r.business_id = $1 AND r.entity = $2 AND r.row_key = $3 AND i.status <> 'undone'
		ORDER BY r.seq LIMIT 1`, x.biz.ID, entity, key).Scan(&id)
	return id, err == nil
}

// record notes that this import created id for key.
func (x *executor) record(entity, key string, id uuid.UUID) error {
	_, err := x.q.Exec(x.ctx, `INSERT INTO import_records (business_id, import_id, entity, row_key, entity_id) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (import_id, entity, row_key) DO NOTHING`, x.biz.ID, x.importID, entity, key, id)
	return err
}

// handler creates what one record describes and reports "created",
// "existing" or a skip.
type handler func(x *executor, r *Record, c *rc) (string, error)

var entityHandlers = map[string]handler{}

func register(entity string, h handler) { entityHandlers[entity] = h }

// run processes records of one entity; q must be a transaction so every
// record gets its own savepoint.
func (x *executor) run(tx pgx.Tx, recs []Record) error {
	for i := range recs {
		r := &recs[i]
		x.rec = r
		cnt := x.sum.count(r.Entity)
		cnt.Rows++
		h := entityHandlers[r.Entity]
		if h == nil {
			continue
		}
		sp, err := tx.Begin(x.ctx)
		if err != nil {
			return err
		}
		x.q, x.added = sp, nil
		c := &rc{x: x, r: r}
		status, err := h(x, r, c)
		if err == nil && len(c.errs) > 0 {
			err = &rowErr{c.errs}
		}
		if err != nil {
			if rbErr := sp.Rollback(x.ctx); rbErr != nil {
				return rbErr
			}
			for _, k := range x.added {
				delete(x.cache, k)
			}
			var s skip
			if errors.As(err, &s) {
				cnt.Skipped++
				if s.reason != "" {
					x.info("skipped", s.reason)
				}
				continue
			}
			cnt.Failed++
			x.fail(r, err, c.lineRows)
			continue
		}
		if err := sp.Commit(x.ctx); err != nil {
			return err
		}
		switch status {
		case "existing":
			cnt.Existing++
		case "skipped":
			cnt.Skipped++
		default:
			cnt.Created++
		}
	}
	x.q = tx
	return nil
}

var fieldLine = regexp.MustCompile(`^(?:lines|allocations)\.(\d+)\.`)

// fail turns a handler error into issues with the best cell we know.
func (x *executor) fail(r *Record, err error, lineRows []int) {
	add := func(row int, ref, code, msg string) {
		x.issues = append(x.issues, Issue{Level: "error", File: r.File, Sheet: r.Sheet, Row: row, Cell: ref, Code: code, Message: msg})
		x.sum.Errors++
	}
	var re *rowErr
	if errors.As(err, &re) {
		for _, is := range re.issues {
			add(is.Row, is.Cell, is.Code, is.Message)
		}
		return
	}
	var he *httpjson.Error
	if errors.As(err, &he) {
		if len(he.Fields) == 0 {
			add(r.Row, r.FirstRef, he.Code, he.Message)
			return
		}
		keys := make([]string, 0, len(he.Fields))
		for k := range he.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			row, ref := r.Row, r.FirstRef
			if m := fieldLine.FindStringSubmatch(k); m != nil {
				if n, _ := strconv.Atoi(m[1]); n < len(lineRows) {
					row, ref = lineRows[n], CellRef(0, lineRows[n])
				}
			}
			add(row, ref, he.Fields[k], fmt.Sprintf("%s: %s", k, he.Fields[k]))
		}
		return
	}
	add(r.Row, r.FirstRef, "failed", err.Error())
}

// inRange reports whether a document date is inside the import's range.
func (x *executor) inRange(d time.Time) bool {
	if !x.from.IsZero() && d.Before(x.from) {
		return false
	}
	if !x.to.IsZero() && d.After(x.to) {
		return false
	}
	return true
}

// obe is the opening balance equity account.
func (x *executor) obe() (uuid.UUID, error) {
	if id, ok := x.cache["map:obe"]; ok {
		return id, nil
	}
	id, err := ledger.Mapped(x.ctx, x.q, "opening_balance_equity")
	if err == nil {
		x.put("map:obe", id)
	}
	return id, err
}

// rc reads the fields of one record and collects cell-level errors.
type rc struct {
	x        *executor
	r        *Record
	errs     []Issue
	lineRows []int // sheet row of each document line, in Save* order
}

func (c *rc) fail(m map[string]val, row int, field, code, msg string) {
	ref := m[field].Ref
	if ref == "" {
		ref = CellRef(0, row)
	}
	c.errs = append(c.errs, Issue{Level: "error", File: c.r.File, Sheet: c.r.Sheet, Row: row, Cell: ref, Code: code, Message: msg})
}

func (c *rc) failf(field, code, msg string) { c.fail(c.r.F, c.r.Row, field, code, msg) }

func (c *rc) str(f string) string { return c.r.get(f) }

func (c *rc) required(f, label string) string {
	v := c.r.get(f)
	if v == "" {
		c.failf(f, "required", label+" is required")
	}
	return v
}

func (c *rc) numIn(m map[string]val, row int, f string) money.D {
	v, err := parseNumber(m[f].V)
	if err != nil {
		c.fail(m, row, f, "invalid_number", fmt.Sprintf("%q is not a number", m[f].V))
	}
	return v
}

func (c *rc) num(f string) money.D { return c.numIn(c.r.F, c.r.Row, f) }

func (c *rc) dateIn(m map[string]val, row int, f string) time.Time {
	order := ""
	if c.r.Spec != nil {
		order = c.r.Spec.DateOrder
	}
	if o, ok := c.x.dateOrders[c.r.File+"\x00"+c.r.Sheet]; ok {
		order = o
	}
	t, err := parseDate(m[f].V, order)
	if err != nil {
		c.fail(m, row, f, "invalid_date", fmt.Sprintf("%q is not a date", m[f].V))
	}
	return t
}

func (c *rc) date(f string) time.Time { return c.dateIn(c.r.F, c.r.Row, f) }

func (c *rc) flag(f string) bool {
	b, err := parseBool(c.r.get(f))
	if err != nil {
		c.failf(f, "invalid_flag", fmt.Sprintf("%q is not yes/no", c.r.get(f)))
	}
	return b
}

// openingDate is the record's own date field or the import's cut-over date.
func (c *rc) openingDate(f string) time.Time {
	if c.r.get(f) != "" {
		return c.date(f)
	}
	if c.x.opening.IsZero() {
		c.failf(f, "opening_date_required", "an opening balance needs a date: fill this cell or set the import's opening date")
	}
	return c.x.opening
}

// keyOf is the idempotency key of a record: its natural code or number, else
// its place in the file.
func keyOf(r *Record) string {
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	first := func(fields ...string) string {
		for _, f := range fields {
			if v := r.get(f); v != "" {
				return norm(v)
			}
		}
		return ""
	}
	var k string
	switch r.Entity {
	case EntAccount:
		k = first("code", "name")
	case EntContact, EntItem, EntAsset:
		k = first("code", "name")
	case EntOpening:
		k = first("account")
	case EntStock:
		k = first("item") + "@" + first("warehouse")
	case EntSalesInvoice, EntJournal, EntSalesPayment, EntPurchasePayment:
		k = first("number")
		if k == "" && r.Entity != EntJournal {
			k = first("contact") + "|" + first("date") + "|" + lineKey(r)
		}
	case EntPurchaseBill:
		k = first("number")
		if k == "" {
			k = first("contact") + "|" + first("supplier_invoice_number")
		}
	}
	if k == "" || strings.HasSuffix(k, "|") {
		k = fmt.Sprintf("%s!%s!%d", norm(r.File), norm(r.Sheet), r.Row)
	}
	return k
}

func lineKey(r *Record) string {
	var parts []string
	for _, l := range r.Lines {
		parts = append(parts, strings.ToLower(l.F["invoice"].V)+"="+l.F["amount"].V)
	}
	return strings.Join(parts, ",")
}
