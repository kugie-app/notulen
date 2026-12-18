package tax

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/dbx"
	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// DefaultAccountKeys are the ledger mapping keys a tax of each kind posts to
// when it has no account of its own. Sales side: output tax, or the prepaid
// tax when a customer withholds PPh from us. Purchase side: input tax, or the
// payable when we withhold PPh from a supplier. "" means no default (PPnBM on
// purchases is part of the cost; PPh 15/21/26 are not withheld from us).
var DefaultAccountKeys = map[string]struct{ Sales, Purchase string }{
	KindPPN:    {"ppn_out", "ppn_in"},
	KindPPNBM:  {"ppnbm_out", ""},
	KindPPH21:  {"", "pph21_payable"},
	KindPPH22:  {"pph22_prepaid", "pph22_payable"},
	KindPPH23:  {"pph23_prepaid", "pph23_payable"},
	KindPPH4_2: {"pph42_prepaid", "pph42_payable"},
	KindPPH15:  {"", "pph15_payable"},
	KindPPH26:  {"", ""},
}

// RateOf converts a tax master row.
func RateOf(t sqlc.Tax) Rate {
	return Rate{ID: t.ID, Code: t.Code, Name: t.Name, Kind: t.Kind, Rate: t.Rate, IsWithholding: t.IsWithholding,
		OtherBaseNum: t.OtherBaseNum, OtherBaseDen: t.OtherBaseDen}
}

// EffectiveOn reports whether t applies on date.
func EffectiveOn(t sqlc.Tax, date time.Time) bool {
	if t.EffectiveFrom != nil && date.Before(*t.EffectiveFrom) {
		return false
	}
	if t.EffectiveTo != nil && date.After(*t.EffectiveTo) {
		return false
	}
	return true
}

// Load returns the taxes with ids for the business in ctx, keyed by id. An
// unknown id is a 422 on field. If date is non-zero, a tax not effective on
// date is a 422 too (code tax_not_effective).
func Load(ctx context.Context, q dbx.Querier, ids []uuid.UUID, date time.Time, field string) (map[uuid.UUID]sqlc.Tax, error) {
	out := map[uuid.UUID]sqlc.Tax{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := sqlc.New(q).GetTaxesByIDs(ctx, sqlc.GetTaxesByIDsParams{BusinessID: tenancy.From(ctx).ID, Ids: ids})
	if err != nil {
		return nil, err
	}
	for _, t := range rows {
		out[t.ID] = t
	}
	for _, id := range ids {
		t, ok := out[id]
		if !ok {
			return nil, httpjson.Invalid(map[string]string{field: "tax_not_found"})
		}
		if !date.IsZero() && !EffectiveOn(t, date) {
			return nil, httpjson.Invalid(map[string]string{field: "tax_not_effective"})
		}
	}
	return out, nil
}

// Rates resolves tax ids (in order) to Rates for Calculate.
func Rates(ctx context.Context, q dbx.Querier, ids []uuid.UUID, date time.Time) ([]Rate, error) {
	m, err := Load(ctx, q, ids, date, "tax_ids")
	if err != nil {
		return nil, err
	}
	out := make([]Rate, 0, len(ids))
	for _, id := range ids {
		out = append(out, RateOf(m[id]))
	}
	return out, nil
}

// GroupTaxIDs returns the tax ids of a tax group of the business in ctx.
func GroupTaxIDs(ctx context.Context, q dbx.Querier, groupID uuid.UUID) ([]uuid.UUID, error) {
	g, err := sqlc.New(q).GetTaxGroup(ctx, sqlc.GetTaxGroupParams{BusinessID: tenancy.From(ctx).ID, ID: groupID})
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, httpjson.Invalid(map[string]string{"tax_group_id": "not_found"})
		}
		return nil, err
	}
	return g.TaxIds, nil
}

// SalesAccount is the account a tax posts to on sales documents: the tax's
// own account, else its mapping key, else the kind's default key.
func SalesAccount(ctx context.Context, q dbx.Querier, t sqlc.Tax) (uuid.UUID, error) {
	return account(ctx, q, t, t.SalesAccountID, t.SalesAccountKey, DefaultAccountKeys[t.Kind].Sales)
}

// PurchaseAccount is the purchase-side counterpart of SalesAccount.
func PurchaseAccount(ctx context.Context, q dbx.Querier, t sqlc.Tax) (uuid.UUID, error) {
	return account(ctx, q, t, t.PurchaseAccountID, t.PurchaseAccountKey, DefaultAccountKeys[t.Kind].Purchase)
}

func account(ctx context.Context, q dbx.Querier, t sqlc.Tax, id *uuid.UUID, key, def string) (uuid.UUID, error) {
	if id != nil {
		return *id, nil
	}
	if key == "" {
		key = def
	}
	if key == "" {
		return uuid.Nil, httpjson.Conflict("tax_account_missing", "tax "+t.Code+" has no account for this side; set one in the tax master")
	}
	return ledger.Mapped(ctx, q, key)
}

// seedTax is one default tax.
type seedTax struct {
	Code, Name, Kind, Rate string
	Num, Den               int32
	From, To               string
	ObjectCode             string
	Description            string
}

// DefaultTaxes are seeded for every business. Rates: PPN 12% with DPP nilai
// lain 11/12 for non-luxury supplies (UU 7/2021 HPP, PMK 131/2024); PPN 11%
// (1 Apr 2022 - 31 Dec 2024); PPh 23 (UU PPh art. 23); PPh 4(2) on land and
// building rent (PP 34/2017); PPh final UMKM 0.5% (PP 55/2022); PPh 22 1.5%
// on purchases by BUMN and designated companies (PMK 34/2017). Object
// codes: see ObjectCodes.
var DefaultTaxes = []seedTax{
	{Code: "PPN12", Name: "PPN 12%", Kind: KindPPN, Rate: "12", Num: 11, Den: 12, From: "2025-01-01",
		Description: "Kode transaksi 04: DPP nilai lain 11/12, efektif 11%"},
	{Code: "PPN11", Name: "PPN 11%", Kind: KindPPN, Rate: "11", From: "2022-04-01", To: "2024-12-31"},
	{Code: "PPN0", Name: "PPN 0% (ekspor)", Kind: KindPPN, Rate: "0"},
	{Code: "PPH23-KONSULTAN", Name: "PPh 23 Jasa Konsultan 2%", Kind: KindPPH23, Rate: "2", ObjectCode: ObjectCodeJasaKonsultan},
	{Code: "PPH23-TEKNIK", Name: "PPh 23 Jasa Teknik 2%", Kind: KindPPH23, Rate: "2", ObjectCode: ObjectCodeJasaTeknik},
	{Code: "PPH23-MANAJEMEN", Name: "PPh 23 Jasa Manajemen 2%", Kind: KindPPH23, Rate: "2", ObjectCode: ObjectCodeJasaManajemen},
	{Code: "PPH23-SOFTWARE", Name: "PPh 23 Jasa Perangkat Lunak 2%", Kind: KindPPH23, Rate: "2", ObjectCode: ObjectCodeJasaSoftware},
	{Code: "PPH23-SEWA", Name: "PPh 23 Sewa Harta 2%", Kind: KindPPH23, Rate: "2", ObjectCode: ObjectCodeSewaHarta},
	{Code: "PPH23-ROYALTI", Name: "PPh 23 Royalti 15%", Kind: KindPPH23, Rate: "15", ObjectCode: ObjectCodeRoyalti},
	{Code: "PPH42-SEWA", Name: "PPh 4(2) Sewa Tanah/Bangunan 10%", Kind: KindPPH4_2, Rate: "10", ObjectCode: ObjectCodeSewaTanahBangunan},
	{Code: "PPH42-UMKM", Name: "PPh Final UMKM 0,5%", Kind: KindPPH4_2, Rate: "0.5", ObjectCode: ObjectCodeUMKM},
	{Code: "PPH22-BUMN", Name: "PPh 22 Pembelian oleh BUMN 1,5%", Kind: KindPPH22, Rate: "1.5", ObjectCode: ObjectCodePPh22BUMN},
	{Code: "PPH21", Name: "PPh 21", Kind: KindPPH21, Rate: "0",
		Description: "Placeholder: PPh 21 is computed per person by payroll (TER), not at a flat rate"},
}

func date(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return &t
}

// Seed creates the default taxes and the "PPN 12% + PPh 23" group. It runs
// from app.OnBusinessCreated; ctx need not carry a business.
func Seed(ctx context.Context, q dbx.Querier, businessID uuid.UUID) error {
	qs := sqlc.New(q)
	ids := map[string]uuid.UUID{}
	for _, s := range DefaultTaxes {
		k := DefaultAccountKeys[s.Kind]
		var objName string
		if s.ObjectCode != "" {
			oc, ok := ObjectCodeByCode(s.ObjectCode)
			if !ok {
				return fmt.Errorf("tax.Seed: unknown object code %s", s.ObjectCode)
			}
			objName = oc.Name
		}
		t, err := qs.InsertTax(ctx, sqlc.InsertTaxParams{
			BusinessID: businessID, Code: s.Code, Name: s.Name, Kind: s.Kind, Rate: money.MustParse(s.Rate),
			IsWithholding: !IsVAT(s.Kind), OtherBaseNum: s.Num, OtherBaseDen: s.Den,
			SalesAccountKey: k.Sales, PurchaseAccountKey: k.Purchase, PphObjectCode: s.ObjectCode, PphObjectName: objName,
			EffectiveFrom: date(s.From), EffectiveTo: date(s.To), Description: s.Description,
		})
		if err != nil {
			return fmt.Errorf("tax.Seed %s: %w", s.Code, err)
		}
		ids[s.Code] = t.ID
	}
	_, err := qs.InsertTaxGroup(ctx, sqlc.InsertTaxGroupParams{BusinessID: businessID, Code: "PPN12+PPH23",
		Name: "PPN 12% + PPh 23 Jasa Konsultan 2%", TaxIds: []uuid.UUID{ids["PPN12"], ids["PPH23-KONSULTAN"]}})
	return err
}
