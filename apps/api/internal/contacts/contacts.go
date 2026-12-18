// Package contacts is the one contact list for customers, suppliers and
// employees, with each contact's tax identity (PRO-1993) and AR/AP balance.
package contacts

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
)

var nonDigits = regexp.MustCompile(`[^0-9]`)

// NormalizeNPWP strips punctuation and converts a 15-digit (old format) NPWP
// to the 16-digit format by prefixing "0" (PMK 112/2022). ok is false if the
// result is not 16 digits.
func NormalizeNPWP(s string) (string, bool) {
	d := nonDigits.ReplaceAllString(s, "")
	if len(d) == 15 {
		d = "0" + d
	}
	return d, len(d) == 16
}

// DefaultNITKU is the head-office NITKU for a 16-digit NPWP or NIK: the
// number followed by "000000".
func DefaultNITKU(npwp16 string) string {
	if len(npwp16) != 16 {
		return ""
	}
	return npwp16 + "000000"
}

// TaxIdentity is the tax part of a contact request.
type TaxIdentity struct {
	TaxIDType    string `json:"tax_id_type"`
	TaxIDNumber  string `json:"tax_id_number"`
	TaxpayerName string `json:"taxpayer_name"`
	NITKU        string `json:"nitku"`
}

// NormalizeTaxIdentity validates and fills the tax identity in place. It
// returns field errors keyed like the request.
func NormalizeTaxIdentity(t *TaxIdentity, foreign bool) map[string]string {
	f := map[string]string{}
	if t.TaxIDType == "" {
		t.TaxIDType = "NPWP"
		if foreign {
			t.TaxIDType = "OTHER"
		}
	}
	t.TaxIDNumber = strings.TrimSpace(t.TaxIDNumber)
	t.NITKU = nonDigits.ReplaceAllString(t.NITKU, "")
	switch t.TaxIDType {
	case "NPWP":
		if t.TaxIDNumber != "" {
			n, ok := NormalizeNPWP(t.TaxIDNumber)
			if !ok {
				f["tax_id_number"] = "invalid_npwp"
			}
			t.TaxIDNumber = n
		}
	case "NIK":
		if t.TaxIDNumber != "" {
			n := nonDigits.ReplaceAllString(t.TaxIDNumber, "")
			if len(n) != 16 {
				f["tax_id_number"] = "invalid_nik"
			}
			t.TaxIDNumber = n
		}
	case "PASSPORT", "OTHER":
	default:
		f["tax_id_type"] = "invalid_tax_id_type"
	}
	if t.NITKU == "" && (t.TaxIDType == "NPWP" || t.TaxIDType == "NIK") && len(f) == 0 {
		t.NITKU = DefaultNITKU(t.TaxIDNumber)
	}
	if t.NITKU != "" && len(t.NITKU) != 22 {
		f["nitku"] = "invalid_nitku"
	}
	return f
}

// Balance is a contact's open AR and AP from the ledger.
type Balance struct {
	Receivable money.D `json:"receivable"` // debit − credit on receivable accounts
	Payable    money.D `json:"payable"`    // credit − debit on payable accounts
	Net        money.D `json:"net"`        // receivable − payable
}

// GetBalance sums journal lines tagged with the contact on receivable and
// payable accounts.
func GetBalance(ctx context.Context, q dbx.Querier, businessID, contactID uuid.UUID) (Balance, error) {
	var b Balance
	err := q.QueryRow(ctx, `
		SELECT COALESCE(sum(l.debit - l.credit) FILTER (WHERE a.category = 'receivable'), 0),
		       COALESCE(sum(l.credit - l.debit) FILTER (WHERE a.category IN ('payable','credit_card')), 0)
		FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 AND l.contact_id = $2`, businessID, contactID).Scan(&b.Receivable, &b.Payable)
	b.Net = b.Receivable.Sub(b.Payable)
	return b, err
}

// Get returns a contact of the business or httpjson.ErrNotFound.
func Get(ctx context.Context, q dbx.Querier, businessID, id uuid.UUID) (sqlc.Contact, error) {
	c, err := sqlc.New(q).GetContact(ctx, sqlc.GetContactParams{BusinessID: businessID, ID: id})
	if dbx.IsNoRows(err) {
		return c, httpjson.ErrNotFound
	}
	return c, err
}

// NextCode returns the next free automatic code for prefix ("C", "V" or "E"),
// e.g. C-0001. The counter lives in number_sequences so it is per business
// and concurrency safe inside the caller's transaction.
func NextCode(ctx context.Context, q dbx.Querier, businessID uuid.UUID, prefix string) (string, error) {
	qs := sqlc.New(q)
	for range 1000 {
		var n int
		if err := q.QueryRow(ctx, `
			INSERT INTO number_sequences (business_id, doc_type, period, last_value) VALUES ($1, $2, '', 1)
			ON CONFLICT (business_id, doc_type, period) DO UPDATE SET last_value = number_sequences.last_value + 1
			RETURNING last_value`, businessID, "contact_code_"+prefix).Scan(&n); err != nil {
			return "", err
		}
		code := fmt.Sprintf("%s-%04d", prefix, n)
		taken, err := qs.ContactCodeExists(ctx, sqlc.ContactCodeExistsParams{BusinessID: businessID, Code: code})
		if err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
	}
	return "", fmt.Errorf("contacts: no free code for %s", prefix)
}

func validTxCode(c string) bool { _, ok := tax.TransactionCodeByCode(c); return ok }
