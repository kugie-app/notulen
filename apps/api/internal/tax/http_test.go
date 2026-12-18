package tax_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
	"github.com/kugie-app/notulen/apps/api/internal/testutil"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

func TestSeedObjectCodesMatchStatutoryRates(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range tax.ObjectCodes {
		if seen[c.Code] {
			t.Errorf("duplicate object code %s", c.Code)
		}
		seen[c.Code] = true
	}
	for _, s := range tax.DefaultTaxes {
		if s.ObjectCode == "" {
			continue
		}
		oc, ok := tax.ObjectCodeByCode(s.ObjectCode)
		if !ok {
			t.Fatalf("%s: unknown object code %s", s.Code, s.ObjectCode)
		}
		if !money.MustParse(oc.Rate).Equal(money.MustParse(s.Rate)) || oc.Kind != s.Kind {
			t.Errorf("%s: rate/kind %s %s differs from object code %s %s", s.Code, s.Rate, s.Kind, oc.Rate, oc.Kind)
		}
	}
}

func TestSeedAndAccounts(t *testing.T) {
	pool := testutil.DB(t)
	ctx, biz := testutil.Business(t, pool)
	if err := tax.Seed(ctx, pool, biz.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := sqlc.New(pool).ListTaxes(ctx, sqlc.ListTaxesParams{BusinessID: biz.ID})
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]sqlc.Tax{}
	for _, r := range rows {
		m[r.Code] = r
	}
	sales, err := tax.SalesAccount(ctx, pool, m["PPN12"])
	if err != nil || sales != testutil.Account(t, pool, biz.ID, "2-1300") {
		t.Fatalf("PPN sales account %v %v", sales, err)
	}
	purch, err := tax.PurchaseAccount(ctx, pool, m["PPH23-KONSULTAN"])
	if err != nil || purch != testutil.Account(t, pool, biz.ID, "2-1303") {
		t.Fatalf("PPh 23 purchase account %v %v", purch, err)
	}
	prepaid, _ := tax.SalesAccount(ctx, pool, m["PPH23-KONSULTAN"])
	if prepaid != testutil.Account(t, pool, biz.ID, "1-1501") {
		t.Fatal("PPh 23 sales side should be prepaid PPh 23")
	}
	// PPN 11% is not effective after 2024.
	if _, err := tax.Rates(ctx, pool, []uuid.UUID{m["PPN11"].ID}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("PPN 11% should not be effective in 2026")
	}
}

func TestTaxEndpoints(t *testing.T) {
	c := apitest.New(t)
	type taxRow struct {
		ID, Code, Kind, Rate string
		IsWithholding        bool   `json:"is_withholding"`
		PphObjectCode        string `json:"pph_object_code"`
		PphObjectName        string `json:"pph_object_name"`
	}
	var list []taxRow
	c.Do("GET", c.B("/taxes"), nil, &list)
	byCode := map[string]taxRow{}
	for _, x := range list {
		byCode[x.Code] = x
	}
	if len(list) != len(tax.DefaultTaxes) || byCode["PPN12"].Rate != "12" || !byCode["PPH42-SEWA"].IsWithholding ||
		byCode["PPH23-KONSULTAN"].PphObjectCode != "24-104-03" || byCode["PPH23-KONSULTAN"].PphObjectName == "" {
		t.Fatalf("seeded taxes: %+v", list)
	}
	c.Do("GET", c.B("/taxes?date=2026-12-01"), nil, &list)
	for _, x := range list {
		if x.Code == "PPN11" {
			t.Fatal("PPN11 listed as effective in 2026")
		}
	}

	var groups []struct {
		Code   string
		TaxIDs []string `json:"tax_ids"`
	}
	c.Do("GET", c.B("/tax-groups"), nil, &groups)
	if len(groups) != 1 || len(groups[0].TaxIDs) != 2 {
		t.Fatalf("groups %+v", groups)
	}

	// Create, update and delete a tax.
	var created taxRow
	c.Do("POST", c.B("/taxes"), map[string]any{"code": "PPH23-HUKUM", "name": "PPh 23 Jasa Hukum", "kind": "PPH23", "rate": "2",
		"pph_object_code": "24-104-07"}, &created)
	if !created.IsWithholding || created.PphObjectName == "" {
		t.Fatalf("created %+v", created)
	}
	if st, _ := c.Raw("POST", c.B("/taxes"), map[string]any{"code": "PPH23-HUKUM", "name": "x", "kind": "PPH23", "rate": "2"}); st != 409 {
		t.Fatalf("duplicate code: %d", st)
	}
	if st, _ := c.Raw("POST", c.B("/taxes"), map[string]any{"code": "X", "name": "x", "kind": "PPH23", "rate": "2", "pph_object_code": "99-999-99"}); st != 422 {
		t.Fatalf("unknown object code: %d", st)
	}
	c.Do("PUT", c.B("/taxes/"+created.ID), map[string]any{"code": "PPH23-HUKUM", "name": "PPh 23 Hukum", "kind": "PPH23", "rate": "2"}, &created)
	c.Do("DELETE", c.B("/taxes/"+created.ID), nil, nil)

	// A tax in a group can't be deleted.
	if st, _ := c.Raw("DELETE", c.B("/taxes/"+byCode["PPN12"].ID), nil); st != 409 {
		t.Fatalf("delete grouped tax: %d", st)
	}

	// Reference data.
	var codes struct {
		Codes []tax.TransactionCode `json:"codes"`
	}
	c.Do("GET", c.B("/tax/transaction-codes"), nil, &codes)
	if len(codes.Codes) != 10 || !codes.Codes[3].UsesOtherBase {
		t.Fatalf("codes %+v", codes)
	}
	var ocs []tax.ObjectCode
	c.Do("GET", c.B("/tax/pph-object-codes?kind=PPH4_2"), nil, &ocs)
	if len(ocs) == 0 || ocs[0].Kind != "PPH4_2" {
		t.Fatalf("object codes %+v", ocs)
	}

	// Calculator: Rp1.000.000 under code 04 with the PPN 12% + PPh 23 group.
	var res struct {
		DPP         string `json:"dpp"`
		OtherDPP    string `json:"other_dpp"`
		PPN         string `json:"ppn"`
		Total       string `json:"total"`
		Withholding string `json:"withholding"`
		AmountDue   string `json:"amount_due"`
	}
	var groupID string
	var gs []struct{ ID string }
	c.Do("GET", c.B("/tax-groups"), nil, &gs)
	groupID = gs[0].ID
	c.Do("POST", c.B("/tax/calculate"), map[string]any{"date": "2026-12-01", "transaction_code": "04", "lines": []map[string]any{
		{"qty": "1", "unit_price": "1000000", "tax_group_id": groupID}}}, &res)
	if res.DPP != "1000000" || res.OtherDPP != "916666" || res.PPN != "110000" || res.Total != "1110000" ||
		res.Withholding != "20000" || res.AmountDue != "1090000" {
		t.Fatalf("calculate %+v", res)
	}
	// PPN 11% is refused on a 2026 date.
	if st, _ := c.Raw("POST", c.B("/tax/calculate"), map[string]any{"date": "2026-12-01", "lines": []map[string]any{
		{"qty": "1", "unit_price": "1", "tax_ids": []string{byCode["PPN11"].ID}}}}); st != 422 {
		t.Fatalf("expired tax: %d", st)
	}
}
