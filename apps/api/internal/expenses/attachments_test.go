package expenses_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

// Saving an expense links the receipts uploaded for it, and never takes over a
// file uploaded for something else.
func TestExpenseLinksOnlyExpenseFiles(t *testing.T) {
	c := apitest.New(t)
	ctx := context.Background()
	add := func(entity string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := c.Deps.Pool.QueryRow(ctx, `INSERT INTO attachments (business_id, object_key, file_name, content_type, size_bytes, entity)
			VALUES ($1, $2, 'file.pdf', 'application/pdf', 10, $3) RETURNING id`, c.BusinessID, "test/"+uuid.NewString(), entity).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	receipt, bill := add("expense"), add("purchase_bill")
	var accts []struct{ ID, Code string }
	c.Do("GET", c.B("/accounts"), nil, &accts)
	a := map[string]string{}
	for _, x := range accts {
		a[x.Code] = x.ID
	}
	var e struct{ ID uuid.UUID }
	c.Do("POST", c.B("/expenses"), map[string]any{"date": "2026-12-10", "pay_from_account_id": a["1-1101"], "attachment_ids": []uuid.UUID{receipt, bill},
		"lines": []map[string]any{{"account_id": a["6-1007"], "amount": "100000"}}}, &e)
	var rows []struct{ ID uuid.UUID }
	c.Do("GET", c.B("/attachments?entity=expense&entity_id="+e.ID.String()), nil, &rows)
	if len(rows) != 1 || rows[0].ID != receipt {
		t.Fatalf("linked files %+v, want only the receipt", rows)
	}
}
