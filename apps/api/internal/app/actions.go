package app

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// Action is one item of the "Perlu tindakan" action center (GET /actions):
// something in the books that needs a person. Sources build them on demand;
// nothing is stored except the per-key snooze/dismiss state.
type Action struct {
	// Key is stable for the same underlying situation, e.g.
	// "bank_unmatched:<account id>" or "close_month:2026-11". Snooze and
	// dismiss are stored per key.
	Key    string `json:"key"`
	Source string `json:"source"` // filled in by the registry
	// Kind groups actions in the UI and is an i18n key, e.g. "bank_unmatched".
	Kind   string `json:"kind"`
	Title  string `json:"title"`  // Indonesian, short
	Detail string `json:"detail"` // e.g. "Total Rp 18.950.000"
	// Tone: negative (late), warning (due soon), neutral.
	Tone string `json:"tone"`
	// Label is the button text, e.g. "Cocokkan".
	Label string `json:"label"`
	// Priority: lower comes first. 10 overdue money, 20 bank, 30 books
	// housekeeping, 50 reminders.
	Priority int              `json:"priority"`
	Count    int              `json:"count,omitempty"`
	Amount   *decimal.Decimal `json:"amount,omitempty"`
	DueDate  *time.Time       `json:"due_date,omitempty"`
	// Entity and EntityID point at the record to open; Path is a web route
	// hint like "/bank/<id>/reconcile".
	Entity   string     `json:"entity,omitempty"`
	EntityID *uuid.UUID `json:"entity_id,omitempty"`
	Path     string     `json:"path,omitempty"`
	// Module is the permission module needed to see the action ("" = any member).
	Module tenancy.Module `json:"module,omitempty"`

	// TitleEn, DetailEn and LabelEn are the English words. GET /actions
	// returns them in Title/Detail/Label when the caller asks for English;
	// an empty one falls back to the Indonesian text.
	TitleEn  string `json:"-"`
	DetailEn string `json:"-"`
	LabelEn  string `json:"-"`
}

// In returns the action with Title, Detail and Label in lang ("en" or
// "id"; anything else is Indonesian).
func (a Action) In(lang string) Action {
	if lang != "en" {
		return a
	}
	if a.TitleEn != "" {
		a.Title = a.TitleEn
	}
	if a.DetailEn != "" {
		a.Detail = a.DetailEn
	}
	if a.LabelEn != "" {
		a.Label = a.LabelEn
	}
	return a
}

// ActionSource lists the current actions for the business in ctx
// (tenancy.From(ctx)). q is the pool; sources only read.
type ActionSource func(ctx context.Context, q dbx.Querier) ([]Action, error)

var (
	actionMu      sync.RWMutex
	actionSources = map[string]ActionSource{}
)

// RegisterActionSource adds a source of actions under name. Registering a name
// that already exists replaces the earlier source: the built-in
// "receivables_overdue" and "payables_overdue" sources are ledger-based
// fallbacks that sales and purchases replace with document-based ones.
func RegisterActionSource(name string, fn func(ctx context.Context, q dbx.Querier) ([]Action, error)) {
	if name == "" || fn == nil {
		panic("app.RegisterActionSource: name and fn are required")
	}
	actionMu.Lock()
	defer actionMu.Unlock()
	actionSources[name] = fn
}

// ActionSourceNames returns the registered source names, sorted.
func ActionSourceNames() []string {
	actionMu.RLock()
	defer actionMu.RUnlock()
	out := make([]string, 0, len(actionSources))
	for k := range actionSources {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// CollectActions runs every source for the business in ctx, drops actions the
// caller may not view, and sorts by priority, then amount (largest first),
// then key. A failing source returns its error with the source name.
func CollectActions(ctx context.Context, q dbx.Querier) ([]Action, error) {
	b := tenancy.From(ctx)
	out := []Action{}
	for _, name := range ActionSourceNames() {
		actionMu.RLock()
		fn := actionSources[name]
		actionMu.RUnlock()
		list, err := fn(ctx, q)
		if err != nil {
			return nil, &hookError{"action source " + name, err}
		}
		for _, a := range list {
			if a.Module != "" && !b.Can(a.Module, tenancy.View) {
				continue
			}
			a.Source = name
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		ai, aj := decimal.Zero, decimal.Zero
		if out[i].Amount != nil {
			ai = *out[i].Amount
		}
		if out[j].Amount != nil {
			aj = *out[j].Amount
		}
		if !ai.Equal(aj) {
			return ai.GreaterThan(aj)
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}
