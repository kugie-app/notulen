package approvals

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Tier says which steps a request up to an amount needs. The last tier has no
// UpTo and covers everything above.
type Tier struct {
	UpTo  *money.D `json:"up_to"`
	Steps []string `json:"steps"`
}

// Settings are a business's approval rules.
type Settings struct {
	ReimbursementTiers  []Tier  `json:"reimbursement_tiers"`
	PurchaseTiers       []Tier  `json:"purchase_tiers"`
	ReceiptRequiredOver money.D `json:"receipt_required_over"`
	// OverBudgetOwner also asks an owner when a request goes over a budget.
	OverBudgetOwner bool `json:"over_budget_owner"`
	// RemindApprovers emails approvers about requests that wait for two days.
	RemindApprovers bool `json:"remind_approvers"`
}

func amount(s string) *money.D { d := money.MustParse(s); return &d }

// Defaults apply until a business changes them.
func Defaults() Settings {
	return Settings{
		ReimbursementTiers: []Tier{
			{UpTo: amount("1000000"), Steps: []string{Head}},
			{UpTo: amount("5000000"), Steps: []string{Head, Finance}},
			{Steps: []string{Head, Finance, Owner}},
		},
		PurchaseTiers: []Tier{
			{UpTo: amount("5000000"), Steps: []string{Head}},
			{UpTo: amount("25000000"), Steps: []string{Head, Finance}},
			{Steps: []string{Head, Finance, Owner}},
		},
		ReceiptRequiredOver: money.MustParse("50000"),
		OverBudgetOwner:     true,
		RemindApprovers:     true,
	}
}

// StepsFor returns the steps a total needs.
func StepsFor(tiers []Tier, total money.D) []string {
	for _, t := range tiers {
		if t.UpTo == nil || total.LessThanOrEqual(*t.UpTo) {
			return t.Steps
		}
	}
	return []string{Owner}
}

// Above is the limit a total went over to need the steps it has, or nil in
// the first tier.
func Above(tiers []Tier, total money.D) *money.D {
	var prev *money.D
	for _, t := range tiers {
		if t.UpTo == nil || total.LessThanOrEqual(*t.UpTo) {
			break
		}
		prev = t.UpTo
	}
	return prev
}

// LoadSettings returns the rules of the business in ctx.
func LoadSettings(ctx context.Context, q dbx.Querier) (Settings, error) {
	s := Settings{}
	var tiers, purchases []byte
	err := q.QueryRow(ctx, `SELECT reimbursement_tiers, purchase_tiers, receipt_required_over, over_budget_owner, remind_approvers
		FROM approval_settings WHERE business_id = $1`, tenancy.From(ctx).ID).
		Scan(&tiers, &purchases, &s.ReceiptRequiredOver, &s.OverBudgetOwner, &s.RemindApprovers)
	if dbx.IsNoRows(err) {
		return Defaults(), nil
	}
	if err != nil {
		return s, err
	}
	if purchases == nil { // saved before purchase requests existed
		s.PurchaseTiers = Defaults().PurchaseTiers
	} else if err := json.Unmarshal(purchases, &s.PurchaseTiers); err != nil {
		return s, err
	}
	return s, json.Unmarshal(tiers, &s.ReimbursementTiers)
}

func validateTiers(f map[string]string, field string, tiers []Tier) {
	if len(tiers) == 0 || len(tiers) > 10 {
		f[field] = "invalid"
	}
	prev := money.Zero
	for i, t := range tiers {
		key := fmt.Sprintf("%s.%d", field, i)
		switch last := i == len(tiers)-1; {
		case last != (t.UpTo == nil):
			f[key+".up_to"] = "invalid"
		case t.UpTo != nil && !t.UpTo.GreaterThan(prev):
			f[key+".up_to"] = "must_increase"
		case t.UpTo != nil:
			prev = *t.UpTo
		}
		if len(t.Steps) == 0 {
			f[key+".steps"] = "required"
		}
		at := -1
		for _, k := range t.Steps {
			n, ok := order[k]
			if !ok || n <= at {
				f[key+".steps"] = "invalid"
			}
			at = n
		}
	}
}

func (s Settings) validate() error {
	f := map[string]string{}
	validateTiers(f, "reimbursement_tiers", s.ReimbursementTiers)
	validateTiers(f, "purchase_tiers", s.PurchaseTiers)
	if s.ReceiptRequiredOver.IsNegative() {
		f["receipt_required_over"] = "negative"
	}
	if len(f) > 0 {
		return httpjson.Invalid(f)
	}
	return nil
}

// SaveSettings replaces the rules. Requests already waiting keep their steps.
func SaveSettings(ctx context.Context, q dbx.Querier, s Settings) error {
	if err := s.validate(); err != nil {
		return err
	}
	b := tenancy.From(ctx)
	tiers, err := json.Marshal(s.ReimbursementTiers)
	if err != nil {
		return err
	}
	purchases, err := json.Marshal(s.PurchaseTiers)
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `INSERT INTO approval_settings (business_id, reimbursement_tiers, purchase_tiers, receipt_required_over, over_budget_owner, remind_approvers)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (business_id) DO UPDATE SET reimbursement_tiers = EXCLUDED.reimbursement_tiers, purchase_tiers = EXCLUDED.purchase_tiers,
			receipt_required_over = EXCLUDED.receipt_required_over, over_budget_owner = EXCLUDED.over_budget_owner,
			remind_approvers = EXCLUDED.remind_approvers, updated_at = now()`,
		b.ID, tiers, purchases, s.ReceiptRequiredOver, s.OverBudgetOwner, s.RemindApprovers); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "approval_settings", EntityID: b.ID, Summary: "Aturan persetujuan", Changes: s})
}

// Department groups members under a head who approves their requests.
type Department struct {
	ID         uuid.UUID   `json:"id"`
	Name       string      `json:"name"`
	HeadUserID *uuid.UUID  `json:"head_user_id"`
	HeadName   string      `json:"head_name"`
	MemberIDs  []uuid.UUID `json:"member_ids"` // user ids
}

// Departments lists the departments in use, by name.
func Departments(ctx context.Context, q dbx.Querier) ([]Department, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.name, d.head_user_id, COALESCE(u.name, ''),
			ARRAY(SELECT m.user_id FROM memberships m WHERE m.business_id = d.business_id AND m.department_id = d.id ORDER BY m.created_at)
		FROM departments d LEFT JOIN users u ON u.id = d.head_user_id
		WHERE d.business_id = $1 AND d.archived_at IS NULL ORDER BY lower(d.name)`, tenancy.From(ctx).ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Department{}
	for rows.Next() {
		var d Department
		if err := rows.Scan(&d.ID, &d.Name, &d.HeadUserID, &d.HeadName, &d.MemberIDs); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveDepartment creates (ID nil) or updates a department and sets exactly
// who is in it.
func SaveDepartment(ctx context.Context, q dbx.Querier, d *Department) error {
	b := tenancy.From(ctx)
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || len(d.Name) > 100 {
		return httpjson.Invalid(map[string]string{"name": "required"})
	}
	want := map[uuid.UUID]bool{}
	for _, id := range d.MemberIDs {
		want[id] = true
	}
	if d.HeadUserID != nil {
		want[*d.HeadUserID] = true
	}
	ids := make([]uuid.UUID, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	var found int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE business_id = $1 AND user_id = ANY($2)`, b.ID, ids).Scan(&found); err != nil {
		return err
	}
	if found != len(ids) {
		return httpjson.Invalid(map[string]string{"member_ids": "not_found"})
	}
	action := "create"
	var err error
	if d.ID == uuid.Nil {
		err = q.QueryRow(ctx, `INSERT INTO departments (business_id, name, head_user_id) VALUES ($1,$2,$3) RETURNING id`, b.ID, d.Name, d.HeadUserID).Scan(&d.ID)
	} else {
		action = "update"
		err = q.QueryRow(ctx, `UPDATE departments SET name = $3, head_user_id = $4, updated_at = now() WHERE business_id = $1 AND id = $2 AND archived_at IS NULL RETURNING id`,
			b.ID, d.ID, d.Name, d.HeadUserID).Scan(&d.ID)
	}
	switch {
	case dbx.IsUniqueViolation(err):
		return httpjson.Invalid(map[string]string{"name": "taken"})
	case dbx.IsNoRows(err):
		return httpjson.ErrNotFound
	case err != nil:
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE memberships SET department_id = CASE WHEN user_id = ANY($3) THEN $2::uuid END, updated_at = now()
		WHERE business_id = $1 AND (department_id = $2 OR user_id = ANY($3))`, b.ID, d.ID, ids); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: action, Entity: "department", EntityID: d.ID, Summary: d.Name})
}

// ArchiveDepartment hides a department; past requests keep its name. Its
// waiting requests fall to the owners.
func ArchiveDepartment(ctx context.Context, q dbx.Querier, id uuid.UUID) error {
	b := tenancy.From(ctx)
	var name string
	err := q.QueryRow(ctx, `UPDATE departments SET archived_at = now(), head_user_id = NULL WHERE business_id = $1 AND id = $2 AND archived_at IS NULL RETURNING name`, b.ID, id).Scan(&name)
	if dbx.IsNoRows(err) {
		return httpjson.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `UPDATE memberships SET department_id = NULL WHERE business_id = $1 AND department_id = $2`, b.ID, id); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "delete", Entity: "department", EntityID: id, Summary: name})
}

func init() { app.Register(app.Module{Name: "approvals", Mount: Mount}) }

// DepartmentOption is a department to pick on a form.
type DepartmentOption struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	HeadName string    `json:"head_name"`
}

// DepartmentOptions lists the departments to pick from, and the caller's own.
func DepartmentOptions(ctx context.Context, q dbx.Querier) ([]DepartmentOption, *uuid.UUID, error) {
	ds, err := Departments(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	me := tenancy.From(ctx).UserID
	out := []DepartmentOption{}
	var own *uuid.UUID
	for _, d := range ds {
		out = append(out, DepartmentOption{d.ID, d.Name, d.HeadName})
		if slices.Contains(d.MemberIDs, me) {
			own = &d.ID
		}
	}
	return out, own, nil
}

// CheckDepartment validates the department on a request: one that is in use,
// and required on submission once the business has any.
func CheckDepartment(ctx context.Context, q dbx.Querier, id *uuid.UUID, required bool) error {
	b := tenancy.From(ctx)
	var ok, any bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM departments WHERE business_id = $1 AND id = $2 AND archived_at IS NULL),
		EXISTS (SELECT 1 FROM departments WHERE business_id = $1 AND archived_at IS NULL)`, b.ID, id).Scan(&ok, &any); err != nil {
		return err
	}
	switch {
	case id != nil && !ok:
		return httpjson.Invalid(map[string]string{"department_id": "not_found"})
	case id == nil && any && required:
		return httpjson.Invalid(map[string]string{"department_id": "required"})
	}
	return nil
}

type handlers struct{ d *app.Deps }

// Mount adds /approval-settings and /departments.
func Mount(r chi.Router, d *app.Deps) {
	h := &handlers{d}
	view := tenancy.Require(tenancy.ModSettings, tenancy.View)
	edit := tenancy.Require(tenancy.ModSettings, tenancy.Edit)
	r.With(view).Method("GET", "/approval-settings", httpjson.Handler(h.settings))
	r.With(edit).Method("PUT", "/approval-settings", httpjson.Handler(h.saveSettings))
	r.With(view).Method("GET", "/departments", httpjson.Handler(h.departments))
	r.With(edit).Method("POST", "/departments", httpjson.Handler(h.saveDepartment))
	r.With(edit).Method("PUT", "/departments/{id}", httpjson.Handler(h.saveDepartment))
	r.With(edit).Method("DELETE", "/departments/{id}", httpjson.Handler(h.archiveDepartment))
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) error {
	s, err := LoadSettings(r.Context(), h.d.Pool)
	if err != nil {
		return err
	}
	httpjson.OK(w, s)
	return nil
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) error {
	// What is left out keeps its value.
	var in struct {
		ReimbursementTiers  []Tier   `json:"reimbursement_tiers"`
		PurchaseTiers       []Tier   `json:"purchase_tiers"`
		ReceiptRequiredOver *money.D `json:"receipt_required_over"`
		OverBudgetOwner     *bool    `json:"over_budget_owner"`
		RemindApprovers     *bool    `json:"remind_approvers"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error {
		s, err := LoadSettings(r.Context(), tx)
		if err != nil {
			return err
		}
		if in.ReimbursementTiers != nil {
			s.ReimbursementTiers = in.ReimbursementTiers
		}
		if in.PurchaseTiers != nil {
			s.PurchaseTiers = in.PurchaseTiers
		}
		if in.ReceiptRequiredOver != nil {
			s.ReceiptRequiredOver = *in.ReceiptRequiredOver
		}
		if in.OverBudgetOwner != nil {
			s.OverBudgetOwner = *in.OverBudgetOwner
		}
		if in.RemindApprovers != nil {
			s.RemindApprovers = *in.RemindApprovers
		}
		return SaveSettings(r.Context(), tx, s)
	}); err != nil {
		return err
	}
	return h.settings(w, r)
}

func (h *handlers) departments(w http.ResponseWriter, r *http.Request) error {
	out, err := Departments(r.Context(), h.d.Pool)
	if err != nil {
		return err
	}
	httpjson.OK(w, out)
	return nil
}

func (h *handlers) saveDepartment(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name       string      `json:"name"`
		HeadUserID *uuid.UUID  `json:"head_user_id"`
		MemberIDs  []uuid.UUID `json:"member_ids"`
	}
	if err := httpjson.Decode(r, &in); err != nil {
		return err
	}
	d := Department{Name: in.Name, HeadUserID: in.HeadUserID, MemberIDs: in.MemberIDs}
	if v := chi.URLParam(r, "id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpjson.ErrNotFound
		}
		d.ID = id
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return SaveDepartment(r.Context(), tx, &d) }); err != nil {
		return err
	}
	return h.departments(w, r)
}

func (h *handlers) archiveDepartment(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return httpjson.ErrNotFound
	}
	if err := dbx.WithTx(r.Context(), h.d.Pool, func(tx pgx.Tx) error { return ArchiveDepartment(r.Context(), tx, id) }); err != nil {
		return err
	}
	return h.departments(w, r)
}
