package backup

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

// column is a table column as the export sees it.
type column struct {
	Name string
	// Auto columns (serial, identity, generated) are exported but never
	// inserted on restore: the target database assigns them.
	Auto bool
}

// fkey is a foreign key of a table.
type fkey struct {
	Cols     []string
	RefTable string
}

// table is a table holding business data. Tables without a business_id
// column are reached through Parent (a foreign key to a business table).
type table struct {
	Name          string
	Cols          []column
	HasBusinessID bool
	HasID         bool
	FKs           []fkey
	ParentCol     string // for tables without business_id
	ParentTable   string
	OrderBy       string
}

func (t table) colNames(skipAuto bool) []string {
	out := make([]string, 0, len(t.Cols))
	for _, c := range t.Cols {
		if skipAuto && c.Auto {
			continue
		}
		out = append(out, c.Name)
	}
	return out
}

func (t table) has(col string) bool {
	for _, c := range t.Cols {
		if c.Name == col {
			return true
		}
	}
	return false
}

// platformTables never hold one business's data (or hold secrets).
var platformTables = map[string]bool{
	"businesses": true, "users": true, "sessions": true, "auth_tokens": true, "goose_db_version": true,
	"mcp_clients": true, "mcp_oauth_requests": true, "mcp_tokens": true, "platform_backups": true,
	"tool_leads": true, "tool_lead_downloads": true,
}

// exportSkip are business tables left out of exports: replayable request
// caches only.
var exportSkip = map[string]bool{"idempotency_keys": true}

// restoreSkip are exported tables a restore does not recreate: people and
// access belong to the target instance (the restore adds one owner), and
// old export records point at the source's files.
var restoreSkip = map[string]bool{
	"memberships": true, "invites": true, "mcp_connections": true, "idempotency_keys": true, "data_exports": true,
}

// loadSchema discovers the business tables of the current database, in an
// order where every table comes after the tables it references (cycles and
// self references are broken by restoring those columns afterwards; see
// deferredFKs).
func loadSchema(ctx context.Context, q dbx.Querier) ([]table, error) {
	rows, err := q.Query(ctx, `
		SELECT c.table_name, c.column_name,
		       (c.column_default LIKE 'nextval%' OR c.is_identity = 'YES' OR c.is_generated = 'ALWAYS')
		FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE'
		WHERE c.table_schema = 'public' AND c.table_name NOT LIKE 'river%'
		ORDER BY c.table_name, c.ordinal_position`)
	if err != nil {
		return nil, err
	}
	byName := map[string]*table{}
	var names []string
	for rows.Next() {
		var tn, cn string
		var auto *bool
		if err := rows.Scan(&tn, &cn, &auto); err != nil {
			rows.Close()
			return nil, err
		}
		t := byName[tn]
		if t == nil {
			t = &table{Name: tn}
			byName[tn] = t
			names = append(names, tn)
		}
		t.Cols = append(t.Cols, column{Name: cn, Auto: auto != nil && *auto})
		switch cn {
		case "business_id":
			t.HasBusinessID = true
		case "id":
			t.HasID = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	frows, err := q.Query(ctx, `
		SELECT cl.relname, rc.relname,
		       ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(n, i)
		             JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.n ORDER BY k.i)
		FROM pg_constraint c
		JOIN pg_class cl ON cl.oid = c.conrelid
		JOIN pg_class rc ON rc.oid = c.confrelid
		WHERE c.contype = 'f' AND c.connamespace = 'public'::regnamespace
		ORDER BY cl.relname, c.conname`)
	if err != nil {
		return nil, err
	}
	for frows.Next() {
		var tn, ref string
		var cols []string
		if err := frows.Scan(&tn, &ref, &cols); err != nil {
			frows.Close()
			return nil, err
		}
		if t := byName[tn]; t != nil {
			t.FKs = append(t.FKs, fkey{Cols: cols, RefTable: ref})
		}
	}
	frows.Close()
	if err := frows.Err(); err != nil {
		return nil, err
	}
	var scope []*table
	for _, n := range names {
		t := byName[n]
		if platformTables[n] || exportSkip[n] {
			continue
		}
		if !t.HasBusinessID {
			// A child table reached through a foreign key to a business table.
			for _, fk := range t.FKs {
				p := byName[fk.RefTable]
				if len(fk.Cols) == 1 && p != nil && p.HasBusinessID && p.HasID && !platformTables[p.Name] {
					t.ParentCol, t.ParentTable = fk.Cols[0], p.Name
					break
				}
			}
			if t.ParentTable == "" {
				continue
			}
		}
		switch {
		case t.has("seq"):
			t.OrderBy = "seq"
		case t.has("id") && !t.has("created_at"):
			t.OrderBy = "id"
		case t.has("created_at") && t.HasID:
			t.OrderBy = "created_at, id"
		case t.has("created_at"):
			t.OrderBy = "created_at"
		}
		scope = append(scope, t)
	}
	return topoSort(scope), nil
}

// topoSort orders tables parents first. When only tables in a cycle remain,
// the one with the fewest unmet references goes next; its references to
// tables not yet placed are restored as deferred columns.
func topoSort(ts []*table) []table {
	in := map[string]*table{}
	for _, t := range ts {
		in[t.Name] = t
	}
	placed := map[string]bool{}
	var out []table
	for len(out) < len(ts) {
		best, bestMissing := (*table)(nil), 1<<30
		for _, t := range ts {
			if placed[t.Name] {
				continue
			}
			missing := 0
			for _, fk := range t.FKs {
				if fk.RefTable != t.Name && in[fk.RefTable] != nil && !placed[fk.RefTable] {
					missing++
				}
			}
			if missing < bestMissing {
				best, bestMissing = t, missing
			}
			if missing == 0 {
				break
			}
		}
		placed[best.Name] = true
		out = append(out, *best)
	}
	return out
}

// deferredFKs returns, per table, the columns that must be inserted as NULL
// and set afterwards: self references and references to tables restored
// later. business_id is never deferred.
func deferredFKs(order []table) map[string][]string {
	pos := map[string]int{}
	for i, t := range order {
		pos[t.Name] = i
	}
	out := map[string][]string{}
	for i, t := range order {
		seen := map[string]bool{}
		for _, fk := range t.FKs {
			p, ok := pos[fk.RefTable]
			if !ok || p < i {
				continue
			}
			for _, c := range fk.Cols {
				if c != "business_id" && !seen[c] {
					seen[c] = true
					out[t.Name] = append(out[t.Name], c)
				}
			}
		}
		sort.Strings(out[t.Name])
	}
	return out
}

// userColumns returns the columns of t referencing users.
func userColumns(t table) []string {
	var out []string
	for _, fk := range t.FKs {
		if fk.RefTable == "users" && len(fk.Cols) == 1 {
			out = append(out, fk.Cols[0])
		}
	}
	return out
}

func ident(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func identList(cols []string) string {
	q := make([]string, len(cols))
	for i, c := range cols {
		q[i] = ident(c)
	}
	return strings.Join(q, ", ")
}

// selectSQL is the export query for t, returning each row as JSON.
func selectSQL(t table) string {
	where := "WHERE x.business_id = $1"
	if !t.HasBusinessID {
		where = fmt.Sprintf("WHERE x.%s IN (SELECT id FROM %s WHERE business_id = $1)", ident(t.ParentCol), ident(t.ParentTable))
	}
	order := ""
	if t.OrderBy != "" {
		parts := strings.Split(t.OrderBy, ",")
		for i, p := range parts {
			parts[i] = "x." + ident(strings.TrimSpace(p))
		}
		order = " ORDER BY " + strings.Join(parts, ", ")
	}
	return fmt.Sprintf("SELECT row_to_json(x)::text FROM %s x %s%s", ident(t.Name), where, order)
}
