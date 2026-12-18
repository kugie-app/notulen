// Package backup is data portability and disaster recovery (PRO-1970):
//
//   - Full export of one business: POST /exports queues a River job (queue
//     heavy) that writes a ZIP with one JSON and one CSV file per business
//     table, the attachment files, and manifest.json (format, schema and app
//     version, row counts). The ZIP is stored under the business prefix and
//     the owner is emailed a link. GET /exports lists them with a short-lived
//     download URL.
//   - Restore: `notulen restore-business --file x.zip --into "Name" --owner
//     email` recreates the business from an export, in the same or another
//     instance, with new ids and the same ledger.
//   - Platform backup: with BACKUP_ENABLED=true the worker runs pg_dump every
//     night and keeps 14 daily and 8 weekly dumps (see Retain).
package backup

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/buildinfo"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
)

// Format identifies a Notulen business export.
const Format = "notulen-business-export"

// FormatVersion is bumped when the ZIP layout changes.
const FormatVersion = 1

// Manifest is manifest.json at the root of an export.
type Manifest struct {
	Format        string           `json:"format"`
	FormatVersion int              `json:"format_version"`
	SchemaVersion int64            `json:"schema_version"` // highest applied migration
	AppVersion    string           `json:"app_version"`
	AppRevision   string           `json:"app_revision"`
	BusinessID    uuid.UUID        `json:"business_id"`
	BusinessName  string           `json:"business_name"`
	ExportedAt    time.Time        `json:"exported_at"`
	Tables        []string         `json:"tables"` // restore order
	Counts        map[string]int64 `json:"counts"`
	Files         int              `json:"files"`
}

// Blobs is the object store the export writes to and reads attachments from.
// *storage.Client satisfies it.
type Blobs interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (string, error)
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key, fileName string, ttl time.Duration) (string, error)
}

// SchemaVersion returns the highest applied migration.
func SchemaVersion(ctx context.Context, q dbx.Querier) (int64, error) {
	var v int64
	err := q.QueryRow(ctx, `SELECT COALESCE(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&v)
	return v, err
}

// WriteExport writes the ZIP export of a business to w. files, when not
// nil, is used to include attachment files under files/<object key>.
// q should be a repeatable-read transaction so the tables agree.
func WriteExport(ctx context.Context, q dbx.Querier, files Blobs, businessID uuid.UUID, w io.Writer) (Manifest, error) {
	m := Manifest{Format: Format, FormatVersion: FormatVersion, AppVersion: buildinfo.Version, AppRevision: buildinfo.Revision,
		BusinessID: businessID, ExportedAt: time.Now().UTC(), Counts: map[string]int64{}}
	var err error
	if m.SchemaVersion, err = SchemaVersion(ctx, q); err != nil {
		return m, err
	}
	tables, err := loadSchema(ctx, q)
	if err != nil {
		return m, err
	}
	zw := zip.NewWriter(w)
	// The business row itself.
	biz := table{Name: "businesses", HasID: true}
	var bizJSON string
	if err := q.QueryRow(ctx, `SELECT row_to_json(b)::text, b.name FROM businesses b WHERE id = $1`, businessID).Scan(&bizJSON, &m.BusinessName); err != nil {
		return m, fmt.Errorf("backup: business: %w", err)
	}
	bcols, err := columnsOf(ctx, q, "businesses")
	if err != nil {
		return m, err
	}
	biz.Cols = bcols
	if err := writeTable(zw, biz, []string{bizJSON}); err != nil {
		return m, err
	}
	m.Tables = append(m.Tables, "businesses")
	m.Counts["businesses"] = 1
	var keys []string
	var logoKey string
	_ = json.Unmarshal([]byte(bizJSON), &struct {
		LogoKey *string `json:"logo_key"`
	}{&logoKey})
	if logoKey != "" {
		keys = append(keys, logoKey)
	}
	for _, t := range tables {
		rows, err := q.Query(ctx, selectSQL(t), businessID)
		if err != nil {
			return m, fmt.Errorf("backup: %s: %w", t.Name, err)
		}
		var data []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return m, err
			}
			data = append(data, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return m, fmt.Errorf("backup: %s: %w", t.Name, err)
		}
		if err := writeTable(zw, t, data); err != nil {
			return m, err
		}
		if t.Name == "attachments" {
			for _, s := range data {
				var a struct {
					ObjectKey string `json:"object_key"`
				}
				if json.Unmarshal([]byte(s), &a) == nil && a.ObjectKey != "" {
					keys = append(keys, a.ObjectKey)
				}
			}
		}
		m.Tables = append(m.Tables, t.Name)
		m.Counts[t.Name] = int64(len(data))
	}
	if files != nil {
		for _, k := range keys {
			b, err := files.Get(ctx, k)
			if err != nil {
				continue // a missing object must not block the export of the books
			}
			f, err := zw.Create("files/" + k)
			if err != nil {
				return m, err
			}
			if _, err := f.Write(b); err != nil {
				return m, err
			}
			m.Files++
		}
	}
	mf, err := zw.Create("manifest.json")
	if err != nil {
		return m, err
	}
	enc := json.NewEncoder(mf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return m, err
	}
	return m, zw.Close()
}

func columnsOf(ctx context.Context, q dbx.Querier, name string) ([]column, error) {
	rows, err := q.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// writeTable writes data/<table>.json (a JSON array of row objects) and
// data/<table>.csv (a header row, then one row per record).
func writeTable(zw *zip.Writer, t table, rows []string) error {
	jf, err := zw.Create("data/" + t.Name + ".json")
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(jf)
	bw.WriteString("[")
	for i, r := range rows {
		if i > 0 {
			bw.WriteString(",")
		}
		bw.WriteString("\n")
		bw.WriteString(r)
	}
	bw.WriteString("\n]\n")
	if err := bw.Flush(); err != nil {
		return err
	}
	cf, err := zw.Create("data/" + t.Name + ".csv")
	if err != nil {
		return err
	}
	cols := t.colNames(false)
	cw := csv.NewWriter(cf)
	if err := cw.Write(cols); err != nil {
		return err
	}
	rec := make([]string, len(cols))
	for _, r := range rows {
		dec := json.NewDecoder(strings.NewReader(r))
		dec.UseNumber()
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			return err
		}
		for i, c := range cols {
			rec[i] = csvValue(m[c])
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func csvValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// ExportToFile writes the export of a business to a temporary file and
// returns its path (the caller removes it).
func ExportToFile(ctx context.Context, q dbx.Querier, files Blobs, businessID uuid.UUID) (string, Manifest, error) {
	f, err := os.CreateTemp("", "notulen-export-*.zip")
	if err != nil {
		return "", Manifest{}, err
	}
	m, err := WriteExport(ctx, q, files, businessID, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", m, err
	}
	return f.Name(), m, nil
}
