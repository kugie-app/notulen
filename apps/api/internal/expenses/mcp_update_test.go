package expenses

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/app"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// balances is debit − credit per account code for the business.
func (f *fx) balances() map[string]string {
	f.t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT a.code, sum(l.debit - l.credit)::numeric(20,2)::text FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 GROUP BY a.code`, f.b.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var code, v string
		if err := rows.Scan(&code, &v); err != nil {
			f.t.Fatal(err)
		}
		if v != "0.00" {
			out[code] = v
		}
	}
	return out
}

func (f *fx) tool(ctx context.Context, name string, args any) (View, error) {
	f.t.Helper()
	raw, _ := json.Marshal(args)
	for _, tl := range app.MCPTools() {
		if tl.Name == name {
			out, err := tl.Call(ctx, &app.Deps{Pool: f.pool}, raw)
			if err != nil {
				return View{}, err
			}
			return out.(View), nil
		}
	}
	f.t.Fatalf("tool %s not registered", name)
	return View{}, nil
}

func (f *fx) mustTool(name string, args any) View {
	f.t.Helper()
	v, err := f.tool(f.ctx, name, args)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return v
}

func TestMCPUpdateAndVoidExpense(t *testing.T) {
	f := setup(t)
	for name, action := range map[string]tenancy.Action{"update_expense": tenancy.Edit, "void_expense": tenancy.Delete} {
		var found bool
		for _, tl := range app.MCPTools() {
			if tl.Name == name {
				found = true
				if !tl.Write || tl.Module != tenancy.ModExpenses || tl.Action != action {
					t.Fatalf("%s flags %+v", name, tl)
				}
			}
		}
		if !found {
			t.Fatalf("tool %s missing", name)
		}
	}
	a := f.contact("PT Konsultan A", 30)
	b := f.contact("PT Konsultan B", 14)
	no := false
	orig := f.mustSave(nil, Input{Date: day("2026-12-10"), ContactID: &a, PayLater: true, DueDate: day("2027-01-20"), Memo: "Konsultan Desember",
		Lines: []LineInput{
			{AccountID: f.acct("6-1007"), Description: "Jasa konsultan", Amount: dec("10000000"), TaxIDs: []uuid.UUID{f.taxID("PPN12"), f.taxID("PPH23-KONSULTAN")}},
			{AccountID: f.acct("6-1004"), Description: "Transport", Amount: dec("150000"), TaxIDs: []uuid.UUID{f.taxID("PPN12")}, PPNCreditable: &no},
		},
		Slips: []SlipInput{{TaxID: f.taxID("PPH23-KONSULTAN"), SlipNumber: "BP-0007", SlipDate: day("2026-12-11")}}})
	before := f.balances()

	// Only the payee changes: totals, taxes, slips, due date and every ledger
	// amount stay exactly as they were.
	bs := b.String()
	v := f.mustTool("update_expense", map[string]any{"number": orig.Number, "contact_id": bs})
	if v.ContactID == nil || *v.ContactID != b {
		t.Fatalf("contact %v", v.ContactID)
	}
	same := func(what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s changed:\n got %+v\nwant %+v", what, got, want)
		}
	}
	for _, x := range []struct {
		what      string
		got, want any
	}{
		{"subtotal", v.Subtotal.String(), orig.Subtotal.String()}, {"dpp", v.Dpp.String(), orig.Dpp.String()},
		{"ppn", v.Ppn.String(), orig.Ppn.String()}, {"total", v.Total.String(), orig.Total.String()},
		{"withholding", v.Withholding.String(), orig.Withholding.String()}, {"amount_due", v.AmountDue.String(), orig.AmountDue.String()},
		{"due_date", *v.DueDate, *orig.DueDate}, {"terms", v.PaymentTermsDays, orig.PaymentTermsDays},
		{"transaction_code", v.TransactionCode, orig.TransactionCode}, {"memo", v.Memo, orig.Memo}, {"status", v.Status, orig.Status},
		{"pay_later", v.PayLater, orig.PayLater}, {"number", v.Number, orig.Number}, {"date", v.Date, orig.Date},
	} {
		same(x.what, x.got, x.want)
	}
	if len(v.Lines) != len(orig.Lines) || len(v.Withholdings) != len(orig.Withholdings) {
		t.Fatalf("lines %d/%d withholdings %d/%d", len(v.Lines), len(orig.Lines), len(v.Withholdings), len(orig.Withholdings))
	}
	for i := range v.Lines {
		g, w := v.Lines[i], orig.Lines[i]
		g.ID, w.ID = uuid.Nil, uuid.Nil
		same("line", g, w)
	}
	for i := range v.Withholdings {
		g, w := v.Withholdings[i], orig.Withholdings[i]
		g.ID, w.ID = uuid.Nil, uuid.Nil
		same("withholding", g, w)
	}
	same("ledger", f.balances(), before)
	var apContact uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT l.contact_id FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.source_id = $1 AND e.reversed_by IS NULL AND e.reversal_of IS NULL AND l.account_id = $2`, orig.ID, f.acct("2-1000")).Scan(&apContact); err != nil {
		t.Fatalf("AP contact: %v", err)
	} else if apContact != b {
		t.Fatalf("AP line contact %s, want %s", apContact, b)
	}
	f.assertBalancedBooks()

	// Reclassify line 2 and rename it: only that account moves.
	v = f.mustTool("update_expense", map[string]any{"id": orig.ID.String(), "lines": []map[string]any{{"line_no": 2, "account_code": "6-1002", "description": "Taksi"}}})
	if v.Lines[1].AccountID != f.acct("6-1002") || v.Lines[1].Description != "Taksi" || v.Lines[0].Description != "Jasa konsultan" {
		t.Fatalf("lines %+v", v.Lines)
	}
	want := map[string]string{}
	for k, x := range before {
		want[k] = x
	}
	want["6-1002"] = before["6-1004"]
	delete(want, "6-1004")
	same("ledger after reclass", f.balances(), want)
	same("total after reclass", v.Total.String(), orig.Total.String())

	// A pay-later expense needs its payee.
	if _, err := f.tool(f.ctx, "update_expense", map[string]any{"id": orig.ID.String(), "contact_id": ""}); !isCode(err, "invalid") {
		t.Fatalf("clearing payee on pay later: %v", err)
	}
	if _, err := f.tool(f.ctx, "update_expense", map[string]any{"id": orig.ID.String(), "lines": []map[string]any{{"line_no": 9, "description": "x"}}}); !isCode(err, "invalid") {
		t.Fatalf("unknown line: %v", err)
	}

	// Moving the date moves the due date with it.
	v = f.mustTool("update_expense", map[string]any{"id": orig.ID.String(), "date": "2026-12-12", "memo": "Konsultan (revisi)"})
	if v.Date.Format("2006-01-02") != "2026-12-12" || v.DueDate.Format("2006-01-02") != "2027-01-22" || v.Memo != "Konsultan (revisi)" {
		t.Fatalf("date %s due %s memo %q", v.Date, v.DueDate, v.Memo)
	}
	same("total after date", v.Total.String(), orig.Total.String())

	// Void by number: the books go back to zero.
	v = f.mustTool("void_expense", map[string]any{"number": orig.Number})
	if v.Status != "void" {
		t.Fatalf("status %s", v.Status)
	}
	same("ledger after void", f.balances(), map[string]string{})
	if _, err := f.tool(f.ctx, "void_expense", map[string]any{"id": orig.ID.String()}); !isCode(err, "expense_void") {
		t.Fatalf("second void: %v", err)
	}
	if _, err := f.tool(f.ctx, "update_expense", map[string]any{"id": orig.ID.String(), "memo": "x"}); !isCode(err, "expense_void") {
		t.Fatalf("update void: %v", err)
	}

	// Paid expense with a payee: clearing the payee is allowed.
	bank := f.acct("1-1101")
	paid := f.mustSave(nil, Input{Date: day("2026-12-05"), ContactID: &a, PayFromAccountID: &bank,
		Lines: []LineInput{{AccountID: f.acct("6-1004"), Amount: dec("50000")}}})
	v = f.mustTool("update_expense", map[string]any{"id": paid.ID.String(), "contact_id": ""})
	if v.ContactID != nil || !v.Total.Equal(dec("50000")) {
		t.Fatalf("cleared payee %+v", v.Expense)
	}

	// Locked period: update and void are refused, and so is moving an open
	// expense into the locked period.
	old := f.mustSave(nil, Input{Date: day("2026-11-20"), PayFromAccountID: &bank, Lines: []LineInput{{AccountID: f.acct("6-1004"), Amount: dec("1000")}}})
	lock := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	lb := f.b
	lb.LockDate = &lock
	lctx := tenancy.With(context.Background(), lb)
	if _, err := f.tool(lctx, "update_expense", map[string]any{"id": old.ID.String(), "memo": "x"}); !isCode(err, "period_locked") {
		t.Fatalf("locked update: %v", err)
	}
	if _, err := f.tool(lctx, "void_expense", map[string]any{"id": old.ID.String()}); !isCode(err, "period_locked") {
		t.Fatalf("locked void: %v", err)
	}
	if _, err := f.tool(lctx, "update_expense", map[string]any{"id": paid.ID.String(), "date": "2026-11-25"}); !isCode(err, "period_locked") {
		t.Fatalf("move into locked period: %v", err)
	}
	f.assertBalancedBooks()
}
