package actions

import (
	"context"
	"encoding/json"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// DoneFor is how long a resolved action stays in the "Selesai" list.
const DoneFor = 7 * 24 * time.Hour

// snapshot is an action as stored in action_states.snapshot, with the
// English words that app.Action keeps out of its JSON.
type snapshot struct {
	app.Action
	TitleEn  string `json:"title_en,omitempty"`
	DetailEn string `json:"detail_en,omitempty"`
	LabelEn  string `json:"label_en,omitempty"`
}

func snapshotOf(a app.Action) ([]byte, error) {
	return json.Marshal(snapshot{Action: a, TitleEn: a.TitleEn, DetailEn: a.DetailEn, LabelEn: a.LabelEn})
}

func (s snapshot) action() app.Action {
	a := s.Action
	a.TitleEn, a.DetailEn, a.LabelEn = s.TitleEn, s.DetailEn, s.LabelEn
	return a
}

// Track records the actions the caller sees now (list, before snooze and
// dismiss filtering) and marks as done the keys that were open before and
// are gone: their source no longer reports them, so the work was done.
// Only keys the caller may view are resolved, so a member without a module
// never closes that module's actions. Done rows past DoneFor without a
// snooze or dismiss state are deleted.
func Track(ctx context.Context, q dbx.Querier, list []app.Action) error {
	b := tenancy.From(ctx)
	now := Now()
	keys := make([]string, len(list))
	snaps := make([]string, len(list))
	for i, a := range list {
		s, err := snapshotOf(a)
		if err != nil {
			return err
		}
		keys[i], snaps[i] = a.Key, string(s)
	}
	if len(list) > 0 {
		if _, err := q.Exec(ctx, `
			INSERT INTO action_states (business_id, key, status, last_seen_at, snapshot)
			SELECT $1, x.k, 'open', $4, x.s::jsonb FROM unnest($2::text[], $3::text[]) AS x(k, s)
			ON CONFLICT (business_id, key) DO UPDATE SET status = 'open', last_seen_at = EXCLUDED.last_seen_at,
				resolved_at = NULL, snapshot = EXCLUDED.snapshot`, b.ID, keys, snaps, now); err != nil {
			return err
		}
	}
	rows, err := q.Query(ctx, `SELECT key, COALESCE(snapshot->>'module', '') FROM action_states
		WHERE business_id = $1 AND status = 'open' AND snapshot IS NOT NULL AND NOT (key = ANY($2))`, b.ID, keys)
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var k, m string
		if err := rows.Scan(&k, &m); err != nil {
			rows.Close()
			return err
		}
		if m == "" || b.Can(tenancy.Module(m), tenancy.View) {
			gone = append(gone, k)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(gone) > 0 {
		if _, err := q.Exec(ctx, `UPDATE action_states SET status = 'done', resolved_at = $3
			WHERE business_id = $1 AND key = ANY($2) AND status = 'open'`, b.ID, gone, now); err != nil {
			return err
		}
	}
	_, err = q.Exec(ctx, `DELETE FROM action_states WHERE business_id = $1 AND status = 'done' AND resolved_at < $2
		AND snoozed_until IS NULL AND dismissed_at IS NULL`, b.ID, now.Add(-DoneFor))
	return err
}

// Done lists the actions resolved in the last DoneFor (newest first) that
// the caller may view, as they were last shown.
func Done(ctx context.Context, q dbx.Querier) ([]View, error) {
	b := tenancy.From(ctx)
	rows, err := q.Query(ctx, `SELECT snapshot, resolved_at FROM action_states
		WHERE business_id = $1 AND status = 'done' AND snapshot IS NOT NULL AND resolved_at >= $2
		ORDER BY resolved_at DESC, key`, b.ID, Now().Add(-DoneFor))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []View{}
	for rows.Next() {
		var raw []byte
		var at time.Time
		if err := rows.Scan(&raw, &at); err != nil {
			return nil, err
		}
		var s snapshot
		if err := json.Unmarshal(raw, &s); err != nil {
			continue
		}
		a := s.action()
		if a.Module != "" && !b.Can(a.Module, tenancy.View) {
			continue
		}
		out = append(out, View{Action: a, Done: true, ResolvedAt: &at})
	}
	return out, rows.Err()
}

// Lang picks the language of action texts: "en" or "id" from the request,
// else the business locale.
func Lang(ctx context.Context, requested string) string {
	switch requested {
	case "en", "id":
		return requested
	}
	if tenancy.From(ctx).Locale == "en" {
		return "en"
	}
	return "id"
}

// Localize sets Title, Detail and Label of every view to lang.
func Localize(list []View, lang string) []View {
	for i := range list {
		list[i].Action = list[i].Action.In(lang)
	}
	return list
}
