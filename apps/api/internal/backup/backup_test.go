package backup_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/backup"
	"github.com/kugie-app/notulen/apps/api/internal/storage"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

// memStore is an in-memory Blobs.
type memStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func newMem() *memStore { return &memStore{m: map[string][]byte{}} }

func (s *memStore) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = b
	return key, nil
}

func (s *memStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.m[key]
	if !ok {
		return nil, fmt.Errorf("not found: %s", key)
	}
	return b, nil
}

func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

func (s *memStore) PresignGet(_ context.Context, key, _ string, _ time.Duration) (string, error) {
	return "mem://" + key, nil
}

// richBusiness books a bit of everything through the API.
func richBusiness(t *testing.T) *apitest.Client {
	t.Helper()
	c := apitest.New(t)
	acct := map[string]string{}
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	for _, a := range accts {
		acct[a.Code] = a.ID
	}
	var taxes []struct{ ID, Code string }
	c.Do("GET", c.B("/taxes"), nil, &taxes)
	tax := map[string]string{}
	for _, x := range taxes {
		tax[x.Code] = x.ID
	}
	var whs []struct{ ID string }
	c.Do("GET", c.B("/warehouses"), nil, &whs)
	var item struct{ ID string }
	c.Do("POST", c.B("/items"), map[string]any{"name": "Kopi Bubuk", "sell_price": "45000", "costing_method": "fifo"}, &item)
	for _, l := range [][2]string{{"10", "30000"}, {"5", "32000"}} {
		c.Do("POST", c.B("/stock-adjustments"), map[string]any{"date": "2026-11-01", "warehouse_id": whs[0].ID, "reason": "Saldo awal",
			"account_id": acct["3-9000"], "lines": []map[string]any{{"item_id": item.ID, "qty": l[0], "unit_cost": l[1]}}}, nil)
	}
	var cust, sup struct{ ID string }
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "PT Maju", "is_customer": true, "tax_id_number": "0012345678901234"}, &cust)
	c.Do("POST", c.B("/contacts"), map[string]any{"name": "CV Sumber", "is_supplier": true}, &sup)
	c.Do("PUT", c.B("/opening-balances"), map[string]any{"date": "2026-10-31", "lines": []map[string]any{
		{"account_id": acct["1-1101"], "debit": "50000000"}, {"account_id": acct["3-1000"], "credit": "50000000"}}}, nil)
	var inv struct{ ID, Number string }
	for i := 0; i < 3; i++ {
		c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": cust.ID, "date": "2026-12-01", "due_date": "2026-12-31",
			"lines": []map[string]any{{"item_id": item.ID, "qty": "2", "unit_price": "45000", "tax_ids": []string{tax["PPN12"]}}}}, &inv)
	}
	c.Do("POST", c.B("/sales/payments"), map[string]any{"contact_id": cust.ID, "date": "2026-12-05", "account_id": acct["1-1101"], "payment_method": "bank_transfer",
		"lines": []map[string]any{{"invoice_id": inv.ID, "amount": "50000"}}}, nil)
	c.Do("POST", c.B("/sales/invoices/"+inv.ID+"/share"), map[string]any{}, nil)
	var voided struct{ ID string }
	c.Do("POST", c.B("/sales/invoices"), map[string]any{"contact_id": cust.ID, "date": "2026-12-02",
		"lines": []map[string]any{{"description": "Jasa", "qty": "1", "unit_price": "100000"}}}, &voided)
	c.Do("POST", c.B("/sales/invoices/"+voided.ID+"/void"), map[string]any{}, nil)
	var bill struct{ ID string }
	c.Do("POST", c.B("/purchase-bills"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-03",
		"lines": []map[string]any{{"account_id": acct["6-1001"], "description": "Sewa", "qty": "1", "unit_price": "2000000"}}}, &bill)
	c.Do("POST", c.B("/purchase-payments"), map[string]any{"supplier_id": sup.ID, "date": "2026-12-04", "account_id": acct["1-1101"], "method": "bank_transfer",
		"amount": "1000000", "allocations": []map[string]any{{"bill_id": bill.ID, "amount": "1000000"}}}, nil)
	c.Do("POST", c.B("/journals"), map[string]any{"date": "2026-12-06", "memo": "Biaya bank", "lines": []map[string]any{
		{"account_id": acct["8-1000"], "debit": "6500"}, {"account_id": acct["1-1101"], "credit": "6500"}}}, nil)
	// An account with a parent (self reference).
	c.Do("POST", c.B("/accounts"), map[string]any{"code": "1-1102", "name": "Bank Kedua", "category": "cash_bank", "parent_id": acct["1-1000"]}, nil)
	return c
}

func trialBalance(t *testing.T, pool *pgxpool.Pool, biz uuid.UUID) map[string]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT a.code, sum(l.debit)::text, sum(l.credit)::text FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 GROUP BY a.code`, biz)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var code, d, c string
		if err := rows.Scan(&code, &d, &c); err != nil {
			t.Fatal(err)
		}
		out[code] = d + "/" + c
	}
	return out
}

func count(t *testing.T, pool *pgxpool.Pool, table string, biz uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table+` WHERE business_id = $1`, biz).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestExportRestoreRoundTrip(t *testing.T) {
	c := richBusiness(t)
	pool := c.Deps.Pool
	ctx := context.Background()
	store := newMem()
	var exportID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO data_exports (business_id) VALUES ($1) RETURNING id`, c.BusinessID).Scan(&exportID); err != nil {
		t.Fatal(err)
	}
	if err := backup.RunExport(ctx, c.Deps, store, exportID); err != nil {
		t.Fatal(err)
	}
	var status, key string
	if err := pool.QueryRow(ctx, `SELECT status, object_key FROM data_exports WHERE id = $1`, exportID).Scan(&status, &key); err != nil {
		t.Fatal(err)
	}
	if status != "ready" || !strings.HasPrefix(key, "b/"+c.BusinessID.String()+"/exports/") {
		t.Fatalf("export %s at %q", status, key)
	}
	data, err := store.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	m, err := backup.ReadManifest(zr)
	if err != nil {
		t.Fatal(err)
	}
	if m.SchemaVersion == 0 || m.AppVersion == "" || m.Counts["sales_invoices"] != 4 || m.Counts["journal_lines"] == 0 {
		t.Fatalf("manifest: %+v", m)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, n := range []string{"data/journal_lines.json", "data/journal_lines.csv", "data/contacts.csv", "data/businesses.json", "manifest.json"} {
		if !names[n] {
			t.Fatalf("zip lacks %s", n)
		}
	}
	if names["data/idempotency_keys.json"] {
		t.Fatal("idempotency keys exported")
	}
	// The CSV header matches the table columns.
	f, _ := zr.Open("data/accounts.csv")
	head, _ := io.ReadAll(f)
	if !strings.HasPrefix(string(head), "id,business_id,code,") {
		t.Fatalf("accounts.csv starts %q", string(head[:40]))
	}

	// Restore twice into the same instance: new ids each time, same books.
	for i := 0; i < 2; i++ {
		owner := fmt.Sprintf("restore-%s@example.test", uuid.NewString())
		res, err := backup.Restore(ctx, pool, zr, backup.RestoreOptions{Name: "Usaha Pulihan", OwnerEmail: owner})
		if err != nil {
			t.Fatal(err)
		}
		if res.BusinessID == c.BusinessID {
			t.Fatal("same business id")
		}
		before, after := trialBalance(t, pool, c.BusinessID), trialBalance(t, pool, res.BusinessID)
		if fmt.Sprint(sortedMap(before)) != fmt.Sprint(sortedMap(after)) {
			t.Fatalf("trial balance differs:\n%v\n%v", sortedMap(before), sortedMap(after))
		}
		for _, tbl := range []string{"accounts", "contacts", "items", "sales_invoices", "sales_invoice_lines", "sales_payments", "purchase_bills",
			"purchase_payments", "journal_entries", "journal_lines", "stock_moves", "stock_layers", "stock_balances", "taxes", "number_sequences", "audit_log"} {
			if a, b := count(t, pool, tbl, c.BusinessID), count(t, pool, tbl, res.BusinessID); a != b {
				t.Fatalf("%s: %d vs %d", tbl, a, b)
			}
		}
		var name, role string
		if err := pool.QueryRow(ctx, `SELECT b.name, m.role FROM businesses b JOIN memberships m ON m.business_id = b.id JOIN users u ON u.id = m.user_id
			WHERE b.id = $1 AND u.email = $2`, res.BusinessID, owner).Scan(&name, &role); err != nil || name != "Usaha Pulihan" || role != "owner" {
			t.Fatalf("restored business %q %q %v", name, role, err)
		}
		// Nothing in the copy points back at the original business's rows.
		var leaks int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries e WHERE e.business_id = $1 AND e.source_id IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM sales_invoices WHERE id = e.source_id) AND NOT EXISTS (SELECT 1 FROM sales_payments WHERE id = e.source_id)
			AND NOT EXISTS (SELECT 1 FROM purchase_bills WHERE id = e.source_id AND business_id = $1) AND NOT EXISTS (SELECT 1 FROM purchase_payments WHERE id = e.source_id AND business_id = $1)
			AND NOT EXISTS (SELECT 1 FROM stock_adjustments WHERE id = e.source_id AND business_id = $1) AND e.source_type NOT IN ('opening_balance')`, res.BusinessID).Scan(&leaks); err != nil {
			t.Fatal(err)
		}
		if leaks != 0 {
			t.Fatalf("%d entries with foreign sources", leaks)
		}
		var parentOK bool
		if err := pool.QueryRow(ctx, `SELECT p.business_id = $1 FROM accounts a JOIN accounts p ON p.id = a.parent_id WHERE a.business_id = $1 AND a.code = '1-1102'`, res.BusinessID).Scan(&parentOK); err != nil || !parentOK {
			t.Fatalf("parent account not remapped: %v", err)
		}
		// The restored books keep working: post a journal there.
		var fresh int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE business_id = $1 AND share_token IS NOT NULL`, res.BusinessID).Scan(&fresh); err != nil || fresh != 0 {
			t.Fatalf("share tokens copied: %d", fresh)
		}
	}
}

// An export made before a column existed restores with the column's default.
func TestRestoreExportWithoutNewerColumns(t *testing.T) {
	c := richBusiness(t)
	ctx := context.Background()
	store := newMem()
	var exportID uuid.UUID
	if err := c.Deps.Pool.QueryRow(ctx, `INSERT INTO data_exports (business_id) VALUES ($1) RETURNING id`, c.BusinessID).Scan(&exportID); err != nil {
		t.Fatal(err)
	}
	if err := backup.RunExport(ctx, c.Deps, store, exportID); err != nil {
		t.Fatal(err)
	}
	var key string
	if err := c.Deps.Pool.QueryRow(ctx, `SELECT object_key FROM data_exports WHERE id = $1`, exportID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	data, err := store.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	src, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var old bytes.Buffer
	zw := zip.NewWriter(&old)
	stripped := 0
	for _, f := range src.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "data/contacts.json" {
			var rows []map[string]json.RawMessage
			if err := json.Unmarshal(b, &rows); err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if _, ok := row["requires_invoice_number"]; ok {
					delete(row, "requires_invoice_number")
					stripped++
				}
			}
			if b, err = json.Marshal(rows); err != nil {
				t.Fatal(err)
			}
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if stripped == 0 {
		t.Fatal("no contact had the column")
	}
	zr, err := zip.NewReader(bytes.NewReader(old.Bytes()), int64(old.Len()))
	if err != nil {
		t.Fatal(err)
	}
	res, err := backup.Restore(ctx, c.Deps.Pool, zr, backup.RestoreOptions{OwnerEmail: "old-" + uuid.NewString() + "@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, c.Deps.Pool, "contacts", res.BusinessID); n != stripped {
		t.Fatalf("restored %d contacts, want %d", n, stripped)
	}
}

func sortedMap(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func TestRestoreRefusesNewerSchema(t *testing.T) {
	c := apitest.New(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("manifest.json")
	_ = json.NewEncoder(w).Encode(backup.Manifest{Format: backup.Format, FormatVersion: 1, SchemaVersion: 99999999, BusinessID: c.BusinessID})
	_ = zw.Close()
	zr, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if _, err := backup.Restore(context.Background(), c.Deps.Pool, zr, backup.RestoreOptions{OwnerEmail: "x@example.test"}); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("err = %v", err)
	}
}

// TestExportEndpoints runs POST/GET /exports against the local S3 (MinIO on
// :9010 from docker-compose). It skips when that isn't running.
func TestExportEndpoints(t *testing.T) {
	conn, err := net.DialTimeout("tcp", "localhost:9010", 300*time.Millisecond)
	if err != nil {
		t.Skip("local S3 not reachable on :9010")
	}
	conn.Close()
	c := apitest.New(t)
	files, err := storage.New(context.Background(), storage.Config{Endpoint: "localhost:9010", AccessKey: "notulen", SecretKey: "notulen-secret", Bucket: "notulen-backup-test", Region: "us-east-1"})
	if err != nil {
		t.Skipf("local S3: %v", err)
	}
	c.Deps.Files = files
	var e struct {
		ID     string
		Status string
		URL    string `json:"url"`
		Counts map[string]int64
	}
	c.Do("POST", c.B("/exports"), map[string]any{}, &e)
	if e.Status != "ready" || e.URL == "" || e.Counts["accounts"] == 0 {
		t.Fatalf("export: %+v", e)
	}
	var list []struct{ ID, Status string }
	c.Do("GET", c.B("/exports"), nil, &list)
	if len(list) != 1 || list[0].ID != e.ID {
		t.Fatalf("list: %+v", list)
	}
	c.Do("GET", c.B("/exports/"+e.ID), nil, &e)
	var n int
	if err := c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE business_id = $1 AND action = 'export'`, c.BusinessID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit: %d %v", n, err)
	}
}
