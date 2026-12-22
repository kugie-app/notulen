package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"path"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

// RestoreOptions says where an export goes.
type RestoreOptions struct {
	// Name of the new business (default: the exported name).
	Name string
	// OwnerEmail is the owner of the new business. An unknown email gets a
	// new user without a password (they sign in by magic link).
	OwnerEmail string
	// Files, when not nil, receives the attachment files. Without it the
	// attachment records and the logo are left out.
	Files Blobs
}

// RestoreResult reports what a restore created.
type RestoreResult struct {
	BusinessID uuid.UUID        `json:"business_id"`
	OwnerID    uuid.UUID        `json:"owner_id"`
	Counts     map[string]int64 `json:"counts"`
	Files      int              `json:"files"`
}

var uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// ReadManifest reads manifest.json of an export.
func ReadManifest(zr *zip.Reader) (Manifest, error) {
	var m Manifest
	b, err := readZip(zr, "manifest.json")
	if err != nil {
		return m, fmt.Errorf("backup: not a Notulen export: %w", err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("backup: manifest: %w", err)
	}
	if m.Format != Format {
		return m, fmt.Errorf("backup: not a Notulen business export (format %q)", m.Format)
	}
	if m.FormatVersion > FormatVersion {
		return m, fmt.Errorf("backup: export format %d is newer than this release understands (%d)", m.FormatVersion, FormatVersion)
	}
	return m, nil
}

func readZip(zr *zip.Reader, name string) ([]byte, error) {
	f, err := zr.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// readRows returns the raw JSON rows of data/<table>.json.
func readRows(zr *zip.Reader, table string) ([]json.RawMessage, error) {
	b, err := readZip(zr, "data/"+table+".json")
	if err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("backup: %s.json: %w", table, err)
	}
	return rows, nil
}

// Restore recreates the business in the export as a new business. Every id
// is replaced by a new one (references, document sources, JSON and keys
// that embed ids follow), so the same export can be restored many times
// into the same instance. Journal entries keep their lines, dates and
// numbers, so ledger balances are identical. Everything runs in one
// transaction.
func Restore(ctx context.Context, pool *pgxpool.Pool, zr *zip.Reader, opt RestoreOptions) (RestoreResult, error) {
	res := RestoreResult{Counts: map[string]int64{}}
	m, err := ReadManifest(zr)
	if err != nil {
		return res, err
	}
	cur, err := SchemaVersion(ctx, pool)
	if err != nil {
		return res, err
	}
	if m.SchemaVersion > cur {
		return res, fmt.Errorf("backup: the export is from a newer database (migration %d; this one is at %d): upgrade first", m.SchemaVersion, cur)
	}
	if strings.TrimSpace(opt.OwnerEmail) == "" {
		return res, fmt.Errorf("backup: owner email is required")
	}
	order, err := loadSchema(ctx, pool)
	if err != nil {
		return res, err
	}
	present := map[string]bool{}
	for _, t := range m.Tables {
		present[t] = true
	}
	// Map every exported uuid id to a new one.
	ids := map[string]string{m.BusinessID.String(): uuid.NewString()}
	data := map[string][]json.RawMessage{}
	for _, t := range order {
		if !present[t.Name] || restoreSkip[t.Name] {
			continue
		}
		rows, err := readRows(zr, t.Name)
		if err != nil {
			return res, err
		}
		data[t.Name] = rows
		if !t.HasID {
			continue
		}
		for _, r := range rows {
			var x struct {
				ID any `json:"id"`
			}
			if json.Unmarshal(r, &x) != nil {
				continue
			}
			if s, ok := x.ID.(string); ok && uuidRe.MatchString(s) {
				ids[s] = uuid.NewString()
			}
		}
	}
	remap := func(raw []byte) []byte {
		return uuidRe.ReplaceAllFunc(raw, func(s []byte) []byte {
			if n, ok := ids[string(s)]; ok {
				return []byte(n)
			}
			return s
		})
	}
	newBiz := uuid.MustParse(ids[m.BusinessID.String()])
	res.BusinessID = newBiz
	deferred := deferredFKs(order)
	type pendingFile struct{ oldKey, newKey string }
	var files []pendingFile

	err = dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		owner, err := ensureUser(ctx, tx, opt.OwnerEmail)
		if err != nil {
			return err
		}
		res.OwnerID = owner
		// The business row.
		bizRows, err := readRows(zr, "businesses")
		if err != nil || len(bizRows) != 1 {
			return fmt.Errorf("backup: businesses.json must hold one row")
		}
		var biz map[string]any
		if err := json.Unmarshal(remap(bizRows[0]), &biz); err != nil {
			return err
		}
		if strings.TrimSpace(opt.Name) != "" {
			biz["name"] = strings.TrimSpace(opt.Name)
		}
		biz["plan"], biz["plan_until"], biz["custom_domain"], biz["sender_email"] = "free", nil, "", ""
		biz["created_by"] = owner.String()
		if lk, _ := biz["logo_key"].(string); lk != "" {
			if opt.Files == nil {
				biz["logo_key"] = ""
			} else {
				files = append(files, pendingFile{oldKey: oldKey(lk, ids), newKey: lk})
			}
		}
		bcols, err := columnsOf(ctx, tx, "businesses")
		if err != nil {
			return err
		}
		if err := insertRows(ctx, tx, "businesses", namesOf(bcols), []map[string]any{biz}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (business_id, user_id, role) VALUES ($1, $2, 'owner')`, newBiz, owner); err != nil {
			return err
		}
		res.Counts["businesses"] = 1
		type upd struct {
			table string
			id    any
			vals  map[string]any
		}
		var updates []upd
		for _, t := range order {
			rows, ok := data[t.Name]
			if !ok {
				continue
			}
			if t.Name == "attachments" && opt.Files == nil {
				continue
			}
			ucols := userColumns(t)
			defs := deferred[t.Name]
			cols := t.colNames(true)
			batch := make([]map[string]any, 0, len(rows))
			for _, raw := range rows {
				var row map[string]any
				dec := json.NewDecoder(bytes.NewReader(remap(raw)))
				dec.UseNumber()
				if err := dec.Decode(&row); err != nil {
					return fmt.Errorf("backup: %s: %w", t.Name, err)
				}
				for _, c := range ucols {
					if row[c] != nil {
						row[c] = owner.String()
					}
				}
				if t.Name == "sales_invoices" {
					row["share_token"] = nil // regenerated on the next share
				}
				if t.Name == "attachments" {
					if k, _ := row["object_key"].(string); k != "" {
						files = append(files, pendingFile{oldKey: oldKey(k, ids), newKey: k})
					}
				}
				if len(defs) > 0 && t.HasID {
					vals := map[string]any{}
					for _, c := range defs {
						if row[c] != nil {
							vals[c] = row[c]
							row[c] = nil
						}
					}
					if len(vals) > 0 {
						updates = append(updates, upd{t.Name, row["id"], vals})
					}
				}
				batch = append(batch, row)
				if len(batch) == 500 {
					if err := insertRows(ctx, tx, t.Name, cols, batch); err != nil {
						return err
					}
					batch = batch[:0]
				}
			}
			if err := insertRows(ctx, tx, t.Name, cols, batch); err != nil {
				return err
			}
			res.Counts[t.Name] = int64(len(rows))
		}
		for _, u := range updates {
			sets := make([]string, 0, len(u.vals))
			args := []any{u.id}
			for c, v := range u.vals {
				args = append(args, v)
				sets = append(sets, fmt.Sprintf("%s = $%d", ident(c), len(args)))
			}
			// Cast through the column type by letting Postgres coerce text.
			if _, err := tx.Exec(ctx, fmt.Sprintf("UPDATE %s SET %s WHERE id = $1", ident(u.table), strings.Join(sets, ", ")), args...); err != nil {
				return fmt.Errorf("backup: %s deferred columns: %w", u.table, err)
			}
		}
		// Upload files last, still inside the transaction, so a failure rolls
		// the books back too.
		for _, f := range files {
			b, err := readZip(zr, "files/"+f.oldKey)
			if err != nil {
				continue
			}
			ct := mime.TypeByExtension(path.Ext(f.newKey))
			if ct == "" {
				ct = "application/octet-stream"
			}
			if _, err := opt.Files.Put(ctx, f.newKey, bytes.NewReader(b), int64(len(b)), ct); err != nil {
				return err
			}
			res.Files++
		}
		return nil
	})
	return res, err
}

func namesOf(cols []column) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return out
}

// oldKey undoes the id remapping on an object key.
func oldKey(newKey string, ids map[string]string) string {
	back := map[string]string{}
	for o, n := range ids {
		back[n] = o
	}
	return uuidRe.ReplaceAllStringFunc(newKey, func(s string) string {
		if o, ok := back[s]; ok {
			return o
		}
		return s
	})
}

// insertRows inserts rows (column -> JSON value) into table with
// json_populate_recordset, so Postgres converts every type (numeric, date,
// arrays, jsonb) exactly as it exported them. Columns the export doesn't
// have (added by a later release) are left out, so they get their default.
func insertRows(ctx context.Context, tx pgx.Tx, table string, cols []string, rows []map[string]any) error {
	if len(rows) == 0 {
		return nil
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	known := make([]string, 0, len(cols))
	for _, c := range cols {
		if _, ok := rows[0][c]; ok {
			known = append(known, c)
		}
	}
	list := identList(known)
	sql := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM json_populate_recordset(NULL::%s, $1::json)", ident(table), list, list, ident(table))
	if _, err := tx.Exec(ctx, sql, string(b)); err != nil {
		return fmt.Errorf("backup: restore %s: %w", table, err)
	}
	return nil
}

// ensureUser returns the user with email, creating one (no password) when
// the instance doesn't have it.
func ensureUser(ctx context.Context, q dbx.Querier, email string) (uuid.UUID, error) {
	email = strings.TrimSpace(email)
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !dbx.IsNoRows(err) {
		return id, err
	}
	name := email
	if i := strings.Index(email, "@"); i > 0 {
		name = email[:i]
	}
	err = q.QueryRow(ctx, `INSERT INTO users (email, name) VALUES ($1, $2) RETURNING id`, email, name).Scan(&id)
	return id, err
}
