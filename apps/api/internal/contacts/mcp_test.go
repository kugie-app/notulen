package contacts_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
)

func TestContactMCPTools(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	d := &app.Deps{Pool: pool, Log: testutil.Logger()}
	tools := map[string]app.MCPTool{}
	for _, x := range app.MCPTools() {
		tools[x.Name] = x
	}
	for _, n := range []string{"list_contacts", "get_contact", "create_contact", "update_contact"} {
		if _, ok := tools[n]; !ok {
			t.Fatalf("tool %s missing", n)
		}
	}
	if !tools["create_contact"].Write || !tools["update_contact"].Write || tools["list_contacts"].Write {
		t.Fatal("write flags")
	}
	call := func(name string, args, out any) error {
		t.Helper()
		raw, _ := json.Marshal(args)
		res, err := tools[name].Call(ctx, d, raw)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(res)
		if out != nil {
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatalf("%s: decode %s: %v", name, b, err)
			}
		}
		return nil
	}
	must := func(name string, args, out any) {
		t.Helper()
		if err := call(name, args, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	type contact struct {
		ID, Code, Name, Company string
		Emails, Phones          []string
		TaxIDNumber             string `json:"tax_id_number"`
		Nitku                   string `json:"nitku"`
		IsCustomer              bool   `json:"is_customer"`
		IsSupplier              bool   `json:"is_supplier"`
		IsArchived              bool   `json:"is_archived"`
		PaymentTermsDays        int    `json:"payment_terms_days"`
		CreditLimit             string `json:"credit_limit"`
		BillingCity             string `json:"billing_city"`
	}

	// Validation: a type is required.
	var he *httpjson.Error
	if err := call("create_contact", map[string]any{"name": "Tanpa Jenis"}, nil); !errors.As(err, &he) || he.Fields["is_customer"] != "contact_type_required" {
		t.Fatalf("want contact_type_required, got %v", err)
	}

	var cust contact
	must("create_contact", map[string]any{"name": "Toko Maju", "company": "PT Maju Jaya", "is_customer": true,
		"emails": []string{"ap@maju.test"}, "tax_id_number": "01.234.567.8-901.000", "billing_city": "Bandung",
		"payment_terms_days": 30, "credit_limit": "5000000"}, &cust)
	if cust.Code != "C-0001" || cust.TaxIDNumber != "0012345678901000" || cust.Nitku != "0012345678901000000000" || cust.CreditLimit != "5000000" {
		t.Fatalf("created: %+v", cust)
	}
	var sup contact
	must("create_contact", map[string]any{"name": "CV Pemasok", "is_supplier": true}, &sup)
	if sup.Code != "V-0001" {
		t.Fatalf("supplier code %s", sup.Code)
	}

	// Patch: only phones and payment terms change; everything else is kept.
	var upd contact
	must("update_contact", map[string]any{"code": "C-0001", "phones": []string{"0812-0000-1111"}, "payment_terms_days": 14}, &upd)
	if upd.ID != cust.ID || upd.Name != "Toko Maju" || upd.Company != "PT Maju Jaya" || len(upd.Emails) != 1 ||
		upd.TaxIDNumber != cust.TaxIDNumber || upd.Nitku != cust.Nitku || upd.BillingCity != "Bandung" ||
		upd.CreditLimit != "5000000" || !upd.IsCustomer || upd.PaymentTermsDays != 14 || len(upd.Phones) != 1 {
		t.Fatalf("patched: %+v", upd)
	}
	// Making the customer a supplier too and renaming the code.
	must("update_contact", map[string]any{"id": cust.ID, "is_supplier": true, "new_code": "C-MAJU"}, &upd)
	if !upd.IsSupplier || !upd.IsCustomer || upd.Code != "C-MAJU" {
		t.Fatalf("patched again: %+v", upd)
	}

	// A balance on the customer shows up in get_contact and list_contacts.
	ar := testutil.Account(t, pool, biz.ID, "1-1200")
	rev := testutil.Account(t, pool, biz.ID, "4-1000")
	cid := mustUUID(t, cust.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := dbx.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, ledger.Entry{Date: day, Memo: "penjualan", Lines: []ledger.Line{
			{AccountID: ar, Debit: money.MustParse("750000"), ContactID: &cid},
			ledger.Cr(rev, money.MustParse("750000"), ""),
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Contact contact
		Balance struct{ Receivable, Payable, Net string }
	}
	must("get_contact", map[string]any{"code": "C-MAJU"}, &got)
	if got.Contact.ID != cust.ID || got.Balance.Receivable != "750000" || got.Balance.Net != "750000" {
		t.Fatalf("get: %+v", got)
	}
	if err := call("get_contact", map[string]any{"code": "NOPE"}, nil); !errors.Is(err, httpjson.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}

	type list struct {
		Contacts []struct {
			ID, Receivable string
			IsArchived     bool `json:"is_archived"`
		}
	}
	var l list
	must("list_contacts", map[string]any{"type": "customer"}, &l)
	if len(l.Contacts) != 1 || l.Contacts[0].ID != cust.ID || l.Contacts[0].Receivable != "750000" {
		t.Fatalf("customers: %+v", l)
	}
	must("list_contacts", map[string]any{"search": "pemasok"}, &l)
	if len(l.Contacts) != 1 || l.Contacts[0].ID != sup.ID {
		t.Fatalf("search: %+v", l)
	}

	// Archive hides the supplier unless include_archived; restore brings it back.
	must("update_contact", map[string]any{"id": sup.ID, "is_archived": true}, &upd)
	if !upd.IsArchived || upd.Name != "CV Pemasok" {
		t.Fatalf("archived: %+v", upd)
	}
	must("list_contacts", map[string]any{"type": "supplier"}, &l)
	if len(l.Contacts) != 1 || l.Contacts[0].ID != cust.ID {
		t.Fatalf("suppliers after archive: %+v", l)
	}
	must("list_contacts", map[string]any{"type": "supplier", "include_archived": true}, &l)
	if len(l.Contacts) != 2 {
		t.Fatalf("suppliers incl archived: %+v", l)
	}
	must("update_contact", map[string]any{"id": sup.ID, "is_archived": false}, &upd)
	if upd.IsArchived {
		t.Fatal("restore failed")
	}
	if err := call("list_contacts", map[string]any{"type": "robot"}, nil); !errors.As(err, &he) {
		t.Fatalf("want invalid type, got %v", err)
	}

	// Every write is audited.
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE business_id = $1 AND entity = 'contact'`, biz.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Fatalf("audit rows %d", n)
	}

	// A foreign vendor: a country other than IDN makes it foreign, with no NPWP.
	type foreignC struct {
		IsForeign   bool   `json:"is_foreign"`
		CountryCode string `json:"country_code"`
		TaxIDType   string `json:"tax_id_type"`
	}
	var aws foreignC
	must("create_contact", map[string]any{"name": "Amazon Web Services", "is_supplier": true, "country_code": "usa"}, &aws)
	if !aws.IsForeign || aws.CountryCode != "USA" || aws.TaxIDType != "OTHER" {
		t.Fatalf("foreign vendor %+v", aws)
	}
	var xai foreignC
	must("create_contact", map[string]any{"name": "xAI", "is_supplier": true, "is_foreign": true}, &xai)
	if !xai.IsForeign || xai.CountryCode != "" || xai.TaxIDType != "OTHER" {
		t.Fatalf("foreign without country %+v", xai)
	}
	var local foreignC
	must("create_contact", map[string]any{"name": "Toko Lokal", "is_customer": true}, &local)
	if local.IsForeign || local.CountryCode != "IDN" || local.TaxIDType != "NPWP" {
		t.Fatalf("domestic %+v", local)
	}
	if err := call("create_contact", map[string]any{"name": "Salah", "is_customer": true, "country_code": "U$"}, nil); !errors.As(err, &he) || he.Fields["country_code"] != "invalid_country" {
		t.Fatalf("want invalid_country, got %v", err)
	}

	// Batch create: all or nothing, errors name the row.
	var batch struct {
		Created  int
		Contacts []struct{ ID, Code, Name string }
	}
	must("create_contacts", map[string]any{"contacts": []map[string]any{
		{"name": "Cloudflare", "is_supplier": true, "country_code": "USA"},
		{"name": "Linear", "is_supplier": true, "country_code": "USA"},
	}}, &batch)
	if batch.Created != 2 || batch.Contacts[1].Name != "Linear" {
		t.Fatalf("batch %+v", batch)
	}
	if err := call("create_contacts", map[string]any{"contacts": []map[string]any{
		{"name": "Google", "is_supplier": true}, {"name": "Tanpa Jenis"},
	}}, nil); !errors.As(err, &he) || he.Fields["contacts.1.is_customer"] != "contact_type_required" {
		t.Fatalf("want contacts.1.is_customer, got %v", err)
	}
	var google int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM contacts WHERE business_id = $1 AND name = 'Google'`, biz.ID).Scan(&google)
	if google != 0 {
		t.Fatal("batch was not all or nothing")
	}
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
