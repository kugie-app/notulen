// Package actions is the "Perlu tindakan" action center (PRO-2002): GET
// /actions merges the actions of every source registered with
// app.RegisterActionSource, hides the ones snoozed or dismissed (stored per
// key in action_states) and sorts them by priority.
//
// Built-in sources: overdue receivables and payables from the ledger
// (fallbacks until sales and purchases register document-based sources under
// the same names), depreciation waiting to be posted, missing account
// mappings and the month-end close reminder. Banking and expenses register
// their own sources.
package actions

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/plans"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Now is the clock used by the action sources (tests override it).
var Now = time.Now

// Today is the current WIB date at midnight UTC.
func Today() time.Time { return plans.Today(Now()) }

func init() {
	app.Register(app.Module{Name: "actions", Mount: Mount})
	app.RegisterActionSource("receivables_overdue", receivablesOverdue)
	app.RegisterActionSource("payables_overdue", payablesOverdue)
	app.RegisterActionSource("depreciation_due", depreciationDue)
	app.RegisterActionSource("mappings_missing", mappingsMissing)
	app.RegisterActionSource("close_month", closeMonth)
	app.RegisterMCPTool(app.MCPToolOf(app.MCPTool{Name: "get_actions",
		Description: "The 'Perlu tindakan' list: what needs attention in the books now (overdue receivables and payables, unmatched bank statement lines, depreciation to post, missing account mappings, closing last month), most urgent first. Snoozed and dismissed items are hidden."}, mcpGetActions))
}

// View is an action with its snooze state.
type View struct {
	app.Action
	SnoozedUntil *time.Time `json:"snoozed_until,omitempty"`
	Dismissed    bool       `json:"dismissed,omitempty"`
	// Done and ResolvedAt are set in the done list (GET /actions?status=done).
	Done       bool       `json:"done,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// List returns the actions for the business in ctx. With all, snoozed and
// dismissed actions are included (flagged).
func List(ctx context.Context, q dbx.Querier, all bool) ([]View, error) {
	list, err := app.CollectActions(ctx, q)
	if err != nil {
		return nil, err
	}
	return withStates(ctx, q, list, all)
}

func withStates(ctx context.Context, q dbx.Querier, list []app.Action, all bool) ([]View, error) {
	states, err := sqlc.New(q).ListActionStates(ctx, tenancy.From(ctx).ID)
	if err != nil {
		return nil, err
	}
	byKey := map[string]sqlc.ActionState{}
	for _, s := range states {
		byKey[s.Key] = s
	}
	today := Today()
	out := []View{}
	for _, a := range list {
		v := View{Action: a}
		if s, ok := byKey[a.Key]; ok {
			v.Dismissed = s.DismissedAt != nil
			if s.SnoozedUntil != nil && s.SnoozedUntil.After(today) {
				v.SnoozedUntil = s.SnoozedUntil
			}
		}
		if !all && (v.Dismissed || v.SnoozedUntil != nil) {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// Snooze hides key until the given date (it shows again on that date).
func Snooze(ctx context.Context, q dbx.Querier, key string, until time.Time) (sqlc.ActionState, error) {
	b := tenancy.From(ctx)
	if !until.After(Today()) {
		return sqlc.ActionState{}, httpjson.Invalid(map[string]string{"until": "must_be_future"})
	}
	s, err := sqlc.New(q).UpsertActionState(ctx, sqlc.UpsertActionStateParams{BusinessID: b.ID, Key: key, SnoozedUntil: &until, UpdatedBy: userID(b)})
	if err != nil {
		return s, err
	}
	return s, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "action", Summary: "Tunda " + key + " sampai " + until.Format(datex.Layout)})
}

// Dismiss turns the reminder for key off.
func Dismiss(ctx context.Context, q dbx.Querier, key string) (sqlc.ActionState, error) {
	b := tenancy.From(ctx)
	now := Now()
	s, err := sqlc.New(q).UpsertActionState(ctx, sqlc.UpsertActionStateParams{BusinessID: b.ID, Key: key, DismissedAt: &now, UpdatedBy: userID(b)})
	if err != nil {
		return s, err
	}
	return s, audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "action", Summary: "Matikan pengingat " + key})
}

// Restore clears the snooze and dismiss state of key.
func Restore(ctx context.Context, q dbx.Querier, key string) error {
	b := tenancy.From(ctx)
	if _, err := sqlc.New(q).DeleteActionState(ctx, sqlc.DeleteActionStateParams{BusinessID: b.ID, Key: key}); err != nil {
		return err
	}
	return audit.Record(ctx, q, audit.Entry{Action: "update", Entity: "action", Summary: "Aktifkan lagi " + key})
}

func userID(b tenancy.Business) *uuid.UUID {
	if b.UserID == uuid.Nil {
		return nil
	}
	id := b.UserID
	return &id
}

// Mount adds GET /actions and POST /actions/{snooze,dismiss,restore}. Any
// member may call them; each action is shown only to callers who may view
// its module.
func Mount(r chi.Router, d *app.Deps) {
	// GET /actions: open actions; all=true adds snoozed and dismissed ones;
	// status=done lists the ones resolved in the last 7 days. lang=en|id
	// picks the language of title, detail and label (default: the
	// business locale). Every call records what is open so keys that
	// disappear can be listed as done.
	r.Method("GET", "/actions", httpjson.Handler(func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		qv := r.URL.Query()
		lang := Lang(ctx, qv.Get("lang"))
		list, err := app.CollectActions(ctx, d.Pool)
		if err != nil {
			return err
		}
		if err := dbx.WithTx(ctx, d.Pool, func(tx pgx.Tx) error { return Track(ctx, tx, list) }); err != nil {
			d.Log.WarnContext(ctx, "action history not recorded", "err", err)
		}
		var out []View
		switch qv.Get("status") {
		case "done":
			out, err = Done(ctx, d.Pool)
		case "", "open":
			out, err = withStates(ctx, d.Pool, list, qv.Get("all") == "true")
		default:
			return httpjson.Invalid(map[string]string{"status": "invalid"})
		}
		if err != nil {
			return err
		}
		httpjson.OK(w, Localize(out, lang))
		return nil
	}))
	type keyReq struct {
		Key   string     `json:"key"`
		Until datex.Date `json:"until"`
	}
	decode := func(r *http.Request) (keyReq, error) {
		var in keyReq
		if err := httpjson.Decode(r, &in); err != nil {
			return in, err
		}
		in.Key = strings.TrimSpace(in.Key)
		if in.Key == "" || len(in.Key) > 200 {
			return in, httpjson.Invalid(map[string]string{"key": "required"})
		}
		return in, nil
	}
	r.Method("POST", "/actions/snooze", httpjson.Handler(func(w http.ResponseWriter, r *http.Request) error {
		in, err := decode(r)
		if err != nil {
			return err
		}
		if in.Until.IsZero() {
			return httpjson.Invalid(map[string]string{"until": "required"})
		}
		var s sqlc.ActionState
		if err := dbx.WithTx(r.Context(), d.Pool, func(tx pgx.Tx) (err error) { s, err = Snooze(r.Context(), tx, in.Key, in.Until.Time); return err }); err != nil {
			return err
		}
		httpjson.OK(w, s)
		return nil
	}))
	r.Method("POST", "/actions/dismiss", httpjson.Handler(func(w http.ResponseWriter, r *http.Request) error {
		in, err := decode(r)
		if err != nil {
			return err
		}
		var s sqlc.ActionState
		if err := dbx.WithTx(r.Context(), d.Pool, func(tx pgx.Tx) (err error) { s, err = Dismiss(r.Context(), tx, in.Key); return err }); err != nil {
			return err
		}
		httpjson.OK(w, s)
		return nil
	}))
	r.Method("POST", "/actions/restore", httpjson.Handler(func(w http.ResponseWriter, r *http.Request) error {
		in, err := decode(r)
		if err != nil {
			return err
		}
		if err := dbx.WithTx(r.Context(), d.Pool, func(tx pgx.Tx) error { return Restore(r.Context(), tx, in.Key) }); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

type mcpIn struct {
	IncludeSnoozed bool   `json:"include_snoozed,omitempty" jsonschema:"Also list snoozed and dismissed items"`
	Lang           string `json:"lang,omitempty" jsonschema:"Language of titles and details: id or en (default: the business locale)"`
}

func mcpGetActions(ctx context.Context, d *app.Deps, in mcpIn) (map[string]any, error) {
	out, err := List(ctx, d.Pool, in.IncludeSnoozed)
	if err != nil {
		return nil, err
	}
	return map[string]any{"today": Today().Format(datex.Layout), "actions": Localize(out, Lang(ctx, in.Lang))}, nil
}
