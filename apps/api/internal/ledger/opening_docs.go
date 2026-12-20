package ledger

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/money"
)

// OpeningDoc is an opening balance line that a subledger turns into a
// document: a customer's receivable becomes an open invoice, a supplier's
// payable an open bill. Without that, ageing (which reads documents) would
// not show the balance and no payment could be applied to it.
type OpeningDoc struct {
	Line      int // index in the request, for field errors
	AccountID uuid.UUID
	ContactID uuid.UUID
	Amount    money.D
	Number    string    // optional: the number it had before
	Date      time.Time // the opening date unless given
	DueDate   time.Time // optional
}

// OpeningSubledger turns opening lines of one account category into
// documents. Take reports whether it takes a line (the account must be the
// one its documents post to for that contact). Replace voids the documents
// of the previous opening set (refusing when one has been paid) and creates
// one per line; a previous document identical to a new line (contact,
// number, amount, dates) is kept as it is, so re-entering an unchanged set
// works even after payments. List returns the current ones.
type OpeningSubledger struct {
	Category string // receivable or payable
	Take     func(ctx context.Context, q dbx.Querier, accountID, contactID uuid.UUID) (bool, error)
	Replace  func(ctx context.Context, q dbx.Querier, docs []OpeningDoc) error
	List     func(ctx context.Context, q dbx.Querier) ([]OpeningDocInfo, error)
}

// OpeningDocInfo is an opening document as GET /opening-balances lists it.
type OpeningDocInfo struct {
	Kind      string    `json:"kind"` // invoice or bill
	ID        uuid.UUID `json:"id"`
	Number    string    `json:"number"`
	Date      string    `json:"date"`
	DueDate   string    `json:"due_date"`
	AccountID uuid.UUID `json:"account_id"`
	ContactID uuid.UUID `json:"contact_id"`
	Contact   string    `json:"contact_name"`
	Amount    money.D   `json:"amount"`
	Balance   money.D   `json:"balance"`
}

var openingSubledgers = map[string]OpeningSubledger{}

// RegisterOpeningSubledger is called from init() by sales and purchases.
func RegisterOpeningSubledger(s OpeningSubledger) { openingSubledgers[s.Category] = s }

// OpeningDocuments lists the opening invoices and bills.
func OpeningDocuments(ctx context.Context, q dbx.Querier) ([]OpeningDocInfo, error) {
	out := []OpeningDocInfo{}
	cats := make([]string, 0, len(openingSubledgers))
	for c := range openingSubledgers {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		docs, err := openingSubledgers[c].List(ctx, q)
		if err != nil {
			return nil, err
		}
		out = append(out, docs...)
	}
	return out, nil
}

// Same reports whether an existing opening document matches a line: same
// contact, number and amount, and the same dates where the line gives them.
func (d OpeningDoc) Same(contactID uuid.UUID, number string, amount money.D, date, due time.Time) bool {
	return d.ContactID == contactID && d.Number == number && d.Amount.Equal(amount) && d.Date.Equal(date) &&
		(d.DueDate.IsZero() || d.DueDate.Equal(due))
}

// KeepSame splits the new lines: those matching an existing document (by
// match) are dropped and that document's index is marked kept.
func KeepSame(docs []OpeningDoc, n int, match func(d OpeningDoc, i int) bool) (rest []OpeningDoc, kept map[int]bool) {
	kept = map[int]bool{}
	for _, d := range docs {
		found := false
		for i := 0; i < n; i++ {
			if !kept[i] && match(d, i) {
				kept[i], found = true, true
				break
			}
		}
		if !found {
			rest = append(rest, d)
		}
	}
	return rest, kept
}
