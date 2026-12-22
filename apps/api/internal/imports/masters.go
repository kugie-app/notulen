package imports

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/assets"
	"github.com/kugie-app/notulen/apps/api/internal/audit"
	"github.com/kugie-app/notulen/apps/api/internal/contacts"
	"github.com/kugie-app/notulen/apps/api/internal/datex"
	"github.com/kugie-app/notulen/apps/api/internal/db/sqlc"
	"github.com/kugie-app/notulen/apps/api/internal/inventory"
	"github.com/kugie-app/notulen/apps/api/internal/items"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/purchases"
	"github.com/kugie-app/notulen/apps/api/internal/sales"
	"github.com/kugie-app/notulen/apps/api/internal/tax"
)

func init() {
	register(EntAccount, importAccount)
	register(EntContact, importContact)
	register(EntItem, importItem)
	register(EntOpening, importOpening)
	register(EntStock, importStock)
	register(EntAsset, importAsset)
}

// categoryWords maps account type texts (the four-letter type codes, our
// category names, and common English and Indonesian labels) to a category.
var categoryWords = func() map[string]string {
	m := map[string]string{}
	for cat, code := range ledger.TypeCode {
		m[strings.ToLower(code)] = cat
		m[cat] = cat
		m[strings.ReplaceAll(cat, "_", " ")] = cat
	}
	m["ocly"] = "other_current_liability"
	for k, v := range map[string]string{
		"bank": "cash_bank", "cash": "cash_bank", "kas": "cash_bank", "kas & bank": "cash_bank", "kas dan bank": "cash_bank", "kas/bank": "cash_bank", "cash and cash equivalents": "cash_bank",
		"accounts receivable": "receivable", "account receivable": "receivable", "piutang": "receivable", "piutang usaha": "receivable",
		"stock": "inventory", "persediaan": "inventory",
		"other current asset": "other_current_asset", "aset lancar lainnya": "other_current_asset", "harta lancar lainnya": "other_current_asset",
		"fixed asset": "fixed_asset", "aset tetap": "fixed_asset", "harta tetap": "fixed_asset",
		"accumulated depreciation": "depreciation", "akumulasi penyusutan": "depreciation", "depresiasi & amortisasi": "depreciation",
		"other asset": "other_asset", "aset lainnya": "other_asset", "harta lainnya": "other_asset",
		"accounts payable": "payable", "account payable": "payable", "utang": "payable", "utang usaha": "payable", "hutang usaha": "payable",
		"credit card": "credit_card", "kartu kredit": "credit_card",
		"other current liability": "other_current_liability", "kewajiban lancar lainnya": "other_current_liability", "liabilitas jangka pendek": "other_current_liability",
		"long term liability": "long_term_liability", "kewajiban jangka panjang": "long_term_liability", "liabilitas jangka panjang": "long_term_liability",
		"equity": "equity", "ekuitas": "equity", "modal": "equity",
		"income": "revenue", "revenue": "revenue", "sales": "revenue", "pendapatan": "revenue",
		"other income": "other_income", "pendapatan lainnya": "other_income", "pendapatan lain": "other_income",
		"cost of goods sold": "cogs", "harga pokok penjualan": "cogs", "beban pokok penjualan": "cogs",
		"expense": "expense", "beban": "expense", "biaya": "expense",
		"other expense": "other_expense", "beban lainnya": "other_expense", "beban lain": "other_expense",
	} {
		m[k] = v
	}
	return m
}()

func categoryOf(s string) string { return categoryWords[normHeader(s)] }

// openingFromSubledger: these balances come from open invoices, bills and
// stock, never from the account row itself.
func openingFromSubledger(cat string) bool {
	return cat == "receivable" || cat == "payable" || cat == "inventory"
}

// sortParentsFirst orders account records so a parent in the same file is
// created before its children.
func sortParentsFirst(recs []Record) []Record {
	byCode := map[string]int{}
	for i, r := range recs {
		if c := strings.ToLower(r.get("code")); c != "" {
			byCode[c] = i
		}
	}
	out := make([]Record, 0, len(recs))
	state := make([]int, len(recs)) // 0 new, 1 visiting, 2 done
	var visit func(i int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		if p, ok := byCode[strings.ToLower(recs[i].get("parent"))]; ok && p != i {
			visit(p)
		}
		state[i] = 2
		out = append(out, recs[i])
	}
	for i := range recs {
		visit(i)
	}
	return out
}

func importAccount(x *executor, r *Record, c *rc) (string, error) {
	code, name := c.str("code"), c.str("name")
	switch {
	case code == "" && name == "":
		c.failf("code", "required", "Account code or name is required")
	case code == "":
		// Some exports have accounts without codes: find it by name, or
		// make a code from the name.
		if id, ok := x.account(name); ok {
			_ = x.q.QueryRow(x.ctx, `SELECT code FROM accounts WHERE id = $1`, id).Scan(&code)
		} else {
			code = codeOf(name, 20)
		}
	case name == "":
		name = code
	}
	cat := categoryOf(c.str("type"))
	if cat == "" {
		c.failf("type", "unknown_account_type", "unknown account type "+strconvQuote(c.str("type")))
	}
	amount := c.num("opening_balance")
	if len(c.errs) > 0 {
		return "", nil
	}
	key := keyOf(r)
	status := "existing"
	id, found := x.account(code)
	if !found {
		if prev, ok := x.done("account", key); ok {
			id, found = prev, true
		}
	}
	if found {
		if have := x.accountCategory(id); have != cat {
			x.warn(r.ref("type"), "category_differs", "account "+code+" already exists as "+have+"; kept as is")
			cat = have
		}
	} else {
		var parent *uuid.UUID
		if p := c.str("parent"); p != "" {
			if pid, ok := x.account(p); ok {
				parent = &pid
			} else {
				x.warn(r.ref("parent"), "parent_not_found", "parent account "+p+" not found; created at the top level")
			}
		}
		a, err := sqlc.New(x.q).InsertAccount(x.ctx, sqlc.InsertAccountParams{BusinessID: x.biz.ID, Code: code, Name: name,
			Category: cat, ParentID: parent, Description: c.str("notes")})
		if err != nil {
			return "", err
		}
		if err := audit.Record(x.ctx, x.q, audit.Entry{Action: "create", Entity: "account", EntityID: a.ID, Summary: a.Code + " " + a.Name}); err != nil {
			return "", err
		}
		if err := x.record("account", key, a.ID); err != nil {
			return "", err
		}
		id, status = a.ID, "created"
	}
	x.put("account:"+strings.ToLower(code), id)
	// Rows elsewhere may name the account as this file does.
	x.put("account:"+strings.ToLower(strings.TrimSpace(name)), id)
	if amount.IsZero() {
		return status, nil
	}
	if openingFromSubledger(cat) {
		x.warn(r.ref("opening_balance"), "opening_from_subledger", "the opening balance of a receivable, payable or inventory account comes from the open invoices, bills and stock; this amount is not posted")
		return status, nil
	}
	date := c.openingDate("opening_date")
	if len(c.errs) > 0 {
		return "", nil
	}
	created, err := x.postOpening("account_opening", "acct:"+strings.ToLower(code), id, cat, amount, date, "Saldo awal "+code+" "+name)
	if err != nil {
		return "", err
	}
	if created {
		status = "created"
	}
	return status, nil
}

func strconvQuote(s string) string { return strconv.Quote(s) }

// postOpening posts an account's opening balance (in its normal direction)
// against opening balance equity as a manual journal, once per key.
func (x *executor) postOpening(entity, key string, account uuid.UUID, cat string, amount money.D, date time.Time, memo string) (bool, error) {
	if _, ok := x.done(entity, key); ok {
		return false, nil
	}
	obe, err := x.obe()
	if err != nil {
		return false, err
	}
	if account == obe {
		return false, nil
	}
	if !ledger.NormalDebit(cat) {
		amount = amount.Neg()
	}
	a := ledger.JournalLineReq{AccountID: account, Description: memo}
	o := ledger.JournalLineReq{AccountID: obe, Description: memo}
	if amount.IsPositive() {
		a.Debit, o.Credit = amount, amount
	} else {
		a.Credit, o.Debit = amount.Neg(), amount.Neg()
	}
	id, err := ledger.PostManual(x.ctx, x.q, date, memo, []ledger.JournalLineReq{a, o})
	if err != nil {
		return false, err
	}
	return true, x.record(entity, key, id)
}

// importOpening reads an opening-balance sheet: account, debit/credit or a
// signed balance in the account's normal direction.
func importOpening(x *executor, r *Record, c *rc) (string, error) {
	ref := c.required("account", "Account")
	debit, credit, bal := c.num("debit"), c.num("credit"), c.num("balance")
	date := c.openingDate("date")
	if len(c.errs) > 0 {
		return "", nil
	}
	id, ok := x.account(ref)
	if !ok {
		c.failf("account", "account_not_found", "account "+ref+" not found")
		return "", nil
	}
	cat := x.accountCategory(id)
	amount := bal
	if !debit.IsZero() || !credit.IsZero() {
		amount = debit.Sub(credit)
		if !ledger.NormalDebit(cat) {
			amount = amount.Neg()
		}
	}
	if amount.IsZero() {
		return "", skip{}
	}
	if openingFromSubledger(cat) {
		x.warn(r.ref("account"), "opening_from_subledger", "the opening balance of a receivable, payable or inventory account comes from the open invoices, bills and stock; this amount is not posted")
		return "", skip{}
	}
	created, err := x.postOpening("account_opening", "acct:"+strings.ToLower(ref), id, cat, amount, date, "Saldo awal "+ref)
	if err != nil || !created {
		return "skipped", err
	}
	return "created", nil
}

var digits = regexp.MustCompile(`\d+`)

// termsDays reads "30", "Net 30", "n/30", "30 hari"; C.O.D and cash are 0.
func termsDays(s string) (int32, bool) {
	m := digits.FindAllString(s, -1)
	if len(m) == 0 {
		return 0, strings.TrimSpace(s) == ""
	}
	n, err := strconv.Atoi(m[len(m)-1])
	if err != nil || n > 3650 {
		return 0, false
	}
	return int32(n), true
}

// txDetail maps a transaction detail value to a code 01-10: the code itself,
// or the documented names for codes 01, 04 and 10.
func txDetail(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) == 2 && s[0] >= '0' && s[0] <= '1' {
		if _, ok := tax.TransactionCodeByCode(s); ok {
			return s
		}
	}
	if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		return "0" + s
	}
	switch {
	case strings.Contains(s, "SELAIN_PEMUNGUT"):
		return "01"
	case strings.Contains(s, "NILAI_LAIN"):
		return "04"
	case strings.Contains(s, "PENYERAHAN_LAINNYA"):
		return "10"
	}
	return ""
}

func importContact(x *executor, r *Record, c *rc) (string, error) {
	name := c.required("name", "Name")
	code := c.str("code")
	kind := strings.ToLower(r.Spec.Defaults["kind"])
	if kind == "" {
		kind = strings.ToLower(c.str("kind"))
	}
	isCustomer, isSupplier, isEmployee := true, false, false
	switch {
	case strings.Contains(kind, "vendor") || strings.Contains(kind, "supplier") || strings.Contains(kind, "pemasok"):
		isCustomer, isSupplier = false, true
	case strings.Contains(kind, "employee") || strings.Contains(kind, "karyawan") || strings.Contains(kind, "pegawai"):
		isCustomer, isEmployee = false, true
	case strings.Contains(kind, "both") || strings.Contains(kind, "keduanya"):
		isSupplier = true
	}
	opening := c.num("opening_balance")
	inactive := c.flag("inactive")
	pit := c.flag("prices_include_tax")
	terms, ok := termsDays(c.str("payment_terms"))
	if !ok {
		x.warn(r.ref("payment_terms"), "unknown_terms", "payment terms "+strconvQuote(c.str("payment_terms"))+" not understood; left empty")
	}
	if len(c.errs) > 0 {
		return "", nil
	}
	key := keyOf(r)
	lookup := code
	if lookup == "" {
		lookup = name
	}
	status := "existing"
	id, found := x.contact(lookup)
	if !found {
		if prev, ok := x.done("contact", key); ok {
			id, found = prev, true
		}
	}
	if !found {
		req := contacts.Request{Code: code, Name: name, Company: c.str("company"), IsCustomer: isCustomer, IsSupplier: isSupplier,
			IsEmployee: isEmployee, BillingAddress: c.str("address"), BillingCity: c.str("city"), BillingPostalCode: c.str("postal_code"),
			NPPKP: c.str("nppkp"), PricesIncludeTax: pit, PaymentTermsDays: terms, Notes: c.str("notes"), TaxAddress: c.str("tax_address"),
			IsArchived: inactive && opening.IsZero()}
		for _, f := range []string{"email"} {
			for _, e := range strings.FieldsFunc(c.str(f), func(r rune) bool { return r == ',' || r == ';' }) {
				req.Emails = append(req.Emails, strings.TrimSpace(e))
			}
		}
		for _, f := range []string{"phone", "mobile"} {
			if v := c.str(f); v != "" {
				req.Phones = append(req.Phones, v)
			}
		}
		req.IsPKP = req.NPPKP != ""
		if t := strings.ToUpper(c.str("tax_id_type")); t != "" {
			req.TaxIDType = t
		}
		req.TaxIDNumber, req.TaxpayerName, req.NITKU = c.str("tax_id_number"), c.str("taxpayer_name"), c.str("nitku")
		if v := c.str("country"); v != "" {
			code, ok := contacts.CountryCode(v)
			req.CountryCode, req.IsForeign = code, code != "IDN"
			if !ok {
				x.warn(r.ref("country"), "unknown_country", "country "+strconvQuote(v)+" not recognised; the contact is marked foreign with no country")
			}
		}
		if v := c.str("is_foreign"); v != "" {
			if f, err := parseBool(v); err == nil {
				req.IsForeign = req.IsForeign || f
			}
		}
		if f := contacts.NormalizeTaxIdentity(&req.TaxIdentity, req.IsForeign); len(f) > 0 {
			for k, v := range f {
				x.warn(r.ref(k), v, "tax identity "+k+" is invalid ("+v+"); left empty")
			}
			req.TaxIdentity = contacts.TaxIdentity{}
		}
		if t := strings.ToUpper(c.str("tx_type")); t != "" {
			switch {
			case isCustomer && tax.ValidSalesType(t):
				req.SalesTransactionType = t
			case isSupplier && tax.ValidPurchaseType(t):
				req.PurchaseTransactionType = t
			default:
				x.warn(r.ref("tx_type"), "unknown_transaction_type", "transaction type "+strconvQuote(t)+" not understood; left empty")
			}
		}
		if d := c.str("tx_detail"); d != "" {
			if code := txDetail(d); code != "" {
				if isSupplier && !isCustomer {
					req.PurchaseTransactionCode = code
				} else {
					req.SalesTransactionCode = code
				}
			} else {
				x.warn(r.ref("tx_detail"), "unknown_transaction_code", "transaction detail "+strconvQuote(d)+" not understood; left empty")
			}
		}
		for f, dst := range map[string]**uuid.UUID{"ar_account": &req.ARAccountID, "ap_account": &req.APAccountID} {
			if v := c.str(f); v != "" {
				if aid, ok := x.account(v); ok {
					*dst = &aid
				} else {
					x.warn(r.ref(f), "account_not_found", "account "+v+" not found; the default is used")
				}
			}
		}
		ct, err := contacts.Create(x.ctx, x.q, req)
		if err != nil {
			return "", err
		}
		if err := x.record("contact", key, ct.ID); err != nil {
			return "", err
		}
		id, status = ct.ID, "created"
	}
	x.put("contact:"+strings.ToLower(lookup), id)
	x.put("contact:"+strings.ToLower(strings.TrimSpace(name)), id)
	if opening.IsZero() {
		return status, nil
	}
	if opening.IsNegative() {
		c.failf("opening_balance", "negative_opening", "a negative opening balance is not supported; record it as a credit note or down payment")
		return "", nil
	}
	date := c.openingDate("opening_date")
	if len(c.errs) > 0 {
		return "", nil
	}
	due := datex.Of(date)
	if d, ok := termsDays(c.str("opening_terms")); ok && c.str("opening_terms") != "" {
		due = datex.Of(date.AddDate(0, 0, int(d)))
	} else if terms > 0 {
		due = datex.Of(date.AddDate(0, 0, int(terms)))
	}
	obe, err := x.obe()
	if err != nil {
		return "", err
	}
	ref := c.str("opening_number")
	if isSupplier && !isCustomer {
		if _, ok := x.done("contact_opening_ap", key); ok {
			return status, nil
		}
		if ref == "" {
			ref = "Saldo awal"
		}
		bill := &purchases.Bill{SupplierID: id, Date: datex.Of(date), DueDate: due, SupplierInvoiceNumber: ref, Memo: "Saldo awal utang (impor)",
			Lines: []purchases.BillLine{{LineType: "account", AccountID: &obe, Description: "Saldo awal utang " + ref, Qty: decimal.NewFromInt(1), UnitPrice: opening, TaxIDs: []uuid.UUID{}}}}
		if err := purchases.SaveBill(x.ctx, x.q, bill); err != nil {
			return "", err
		}
		return "created", x.record("contact_opening_ap", key, bill.ID)
	}
	if _, ok := x.done("contact_opening_ar", key); ok {
		return status, nil
	}
	inv := &sales.Invoice{Doc: sales.Doc{ContactID: id, Date: datex.Of(date), Number: c.str("opening_number"), Reference: ref, Notes: "Saldo awal piutang (impor)",
		Lines: []sales.Line{{Description: strings.TrimSpace("Saldo awal piutang " + ref), Qty: decimal.NewFromInt(1), UnitPrice: opening, AccountID: &obe, TaxIDs: []uuid.UUID{}}}},
		DueDate: due}
	f := false
	inv.PricesIncludeTax = &f
	x.freeInvoiceNumber(r, inv)
	if err := sales.SaveInvoice(x.ctx, x.q, inv); err != nil {
		return "", err
	}
	return "created", x.record("contact_opening_ar", key, inv.ID)
}

func itemType(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "inv", "inventory", "persediaan", "barang persediaan", "goods", "stock", "inventory item":
		return items.TypeInventory, true
	case "non", "non_inventory", "non inventory", "non-inventory", "non persediaan", "barang non persediaan":
		return items.TypeNonInventory, true
	case "svc", "service", "services", "jasa":
		return items.TypeService, true
	}
	return "", false
}

func importItem(x *executor, r *Record, c *rc) (string, error) {
	name := c.required("name", "Item name")
	code := c.str("code")
	typ, ok := itemType(c.str("type"))
	if !ok {
		c.failf("type", "unsupported_item_type", "item type "+strconvQuote(c.str("type"))+" is not supported (use inventory, non-inventory or service)")
	}
	sell, buy, minStock := c.num("sell_price"), c.num("buy_price"), c.num("min_stock")
	qty, cost, value := c.num("opening_qty"), c.num("opening_cost"), c.num("opening_value")
	inactive := c.flag("inactive")
	if len(c.errs) > 0 {
		return "", nil
	}
	key := keyOf(r)
	lookup := code
	if lookup == "" {
		lookup = name
	}
	status := "existing"
	id, found := x.item(lookup)
	if !found {
		if prev, ok := x.done("item", key); ok {
			id, found = prev, true
		}
	}
	units := map[string]money.D{} // unit name -> factor to the base unit
	if !found {
		req := items.ItemReq{Code: code, Name: name, Type: typ, Description: c.str("description"), Barcode: c.str("barcode"),
			SellPrice: sell, BuyPrice: buy, MinStock: minStock, IsArchived: inactive && qty.IsZero()}
		if req.Code == "" && c.str("sku") != "" {
			req.SKU = c.str("sku")
		}
		if v := c.str("unit"); v != "" {
			uid, err := x.unit(v)
			if err != nil {
				return "", err
			}
			req.UnitID = &uid
			units[strings.ToLower(v)] = decimal.NewFromInt(1)
		}
		for i := 2; i <= 5; i++ {
			u, f := c.str("unit"+strconv.Itoa(i)), "ratio"+strconv.Itoa(i)
			if u == "" || req.UnitID == nil {
				continue
			}
			factor := c.num(f)
			if !factor.IsPositive() {
				x.warn(r.ref(f), "invalid_ratio", "unit "+u+" has no ratio; skipped")
				continue
			}
			uid, err := x.unit(u)
			if err != nil {
				return "", err
			}
			if uid == *req.UnitID {
				continue
			}
			req.Units = append(req.Units, items.UnitReq{UnitID: uid, Factor: factor})
			units[strings.ToLower(u)] = factor
		}
		if v := c.str("category"); v != "" {
			cid, err := x.itemCategory(v)
			if err != nil {
				return "", err
			}
			req.CategoryID = &cid
		}
		if v := c.str("coretax_code"); v != "" {
			if len(v) == 6 && digits.MatchString(v) && len(digits.FindString(v)) == 6 {
				req.CoretaxCode = v
			} else {
				x.warn(r.ref("coretax_code"), "invalid_coretax_code", "goods/services code "+strconvQuote(v)+" is not a 6-digit code; left empty")
			}
		}
		if v := c.str("ppn"); v != "" {
			if b, err := parseBool(v); err == nil && b {
				if tid, ok := x.ppnFor(x.today()); ok {
					req.SalesTaxID, req.PurchaseTaxID = &tid, &tid
				}
			} else if tid, ok := x.tax(strings.ToUpper(v)); ok {
				req.SalesTaxID, req.PurchaseTaxID = &tid, &tid
			}
		}
		for f, dst := range map[string]**uuid.UUID{"income_account": &req.IncomeAccountID, "expense_account": &req.ExpenseAccountID,
			"inventory_account": &req.InventoryAccountID, "cogs_account": &req.COGSAccountID} {
			if v := c.str(f); v != "" {
				if aid, ok := x.account(v); ok {
					*dst = &aid
				} else {
					x.warn(r.ref(f), "account_not_found", "account "+v+" not found; the default is used")
				}
			}
		}
		it, err := items.Create(x.ctx, x.q, req)
		if err != nil {
			return "", err
		}
		if err := x.record("item", key, it.ID); err != nil {
			return "", err
		}
		id, status, typ = it.ID, "created", it.Type
	} else {
		_ = x.q.QueryRow(x.ctx, `SELECT type FROM items WHERE id = $1`, id).Scan(&typ)
		x.loadUnits(id, units)
	}
	x.put("item:"+strings.ToLower(lookup), id)
	x.put("item:"+strings.ToLower(strings.TrimSpace(name)), id)
	if !qty.IsPositive() {
		return status, nil
	}
	if typ != items.TypeInventory {
		x.warn(r.ref("opening_qty"), "not_stock_item", "opening stock is only kept for inventory items; ignored")
		return status, nil
	}
	if _, ok := x.done("item_opening", key); ok {
		return status, nil
	}
	if u := strings.ToLower(c.str("opening_unit")); u != "" {
		if f, ok := units[u]; ok && !f.Equal(decimal.NewFromInt(1)) {
			qty = qty.Mul(f)
			cost = cost.Div(f)
		}
	}
	if cost.IsZero() && !value.IsZero() {
		cost = value.Div(qty)
	}
	date := c.openingDate("opening_date")
	if len(c.errs) > 0 {
		return "", nil
	}
	wh, err := x.warehouse(c.str("opening_warehouse"))
	if err != nil {
		return "", err
	}
	adj, err := x.openingStock(id, wh, date, qty, cost, "Stok awal "+name)
	if err != nil {
		return "", err
	}
	return "created", x.record("item_opening", key, adj)
}

func (x *executor) today() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// loadUnits fills an existing item's unit factors.
func (x *executor) loadUnits(item uuid.UUID, units map[string]money.D) {
	rows, err := x.q.Query(x.ctx, `
		SELECT lower(u.name), lower(u.code), 1::numeric FROM items i JOIN units u ON u.id = i.unit_id WHERE i.id = $1
		UNION ALL SELECT lower(u.name), lower(u.code), iu.factor FROM item_units iu JOIN units u ON u.id = iu.unit_id WHERE iu.item_id = $1`, item)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var n, c string
		var f money.D
		if rows.Scan(&n, &c, &f) == nil {
			units[n], units[c] = f, f
		}
	}
}

// openingStock books stock on hand at cost against opening balance equity.
func (x *executor) openingStock(item, wh uuid.UUID, date time.Time, qty, cost money.D, memo string) (uuid.UUID, error) {
	obe, err := x.obe()
	if err != nil {
		return uuid.Nil, err
	}
	adj := &inventory.Adjustment{Date: datex.Of(date), WarehouseID: wh, Reason: "Stok awal", AccountID: &obe, Memo: memo,
		Lines: []inventory.AdjustmentLine{{ItemID: item, Qty: qty, UnitCost: money.Round2(cost), Description: memo}}}
	if err := inventory.SaveAdjustment(x.ctx, x.q, adj); err != nil {
		return uuid.Nil, err
	}
	return adj.ID, nil
}

// importStock reads an opening stock sheet: item, warehouse, qty, cost.
func importStock(x *executor, r *Record, c *rc) (string, error) {
	ref := c.required("item", "Item")
	qty, cost, value := c.num("qty"), c.num("unit_cost"), c.num("value")
	date := c.openingDate("date")
	if len(c.errs) > 0 {
		return "", nil
	}
	if !qty.IsPositive() {
		return "", skip{}
	}
	id, ok := x.item(ref)
	if !ok {
		c.failf("item", "item_not_found", "item "+ref+" not found")
		return "", nil
	}
	key := keyOf(r)
	if _, ok := x.done("stock", key); ok {
		return "skipped", nil
	}
	if cost.IsZero() && !value.IsZero() {
		cost = value.Div(qty)
	}
	wh, err := x.warehouse(c.str("warehouse"))
	if err != nil {
		return "", err
	}
	adj, err := x.openingStock(id, wh, date, qty, cost, "Stok awal "+ref)
	if err != nil {
		return "", err
	}
	return "created", x.record("stock", key, adj)
}

func depMethod(s string) (string, bool) {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "")) {
	case "", "straightline", "straight_line", "garislurus", "slm":
		return assets.StraightLine, true
	case "doubledeclining", "decliningbalance", "declining_balance", "saldomenurun", "doubledecliningbalance":
		return assets.DecliningBalance, true
	case "nondeprefa", "none", "nodepreciation", "tidakdisusutkan", "tanpapenyusutan":
		return assets.NoDepreciation, true
	}
	return "", false
}

func importAsset(x *executor, r *Record, c *rc) (string, error) {
	name := c.required("name", "Asset name")
	cost := c.num("cost")
	acq := c.date("acquisition_date")
	if c.str("acquisition_date") == "" {
		c.failf("acquisition_date", "required", "Acquisition date is required")
	}
	start := c.date("start_date")
	life := c.num("life_months")
	if life.IsZero() {
		life = c.num("life_years").Mul(decimal.NewFromInt(12))
	}
	residual, qty, accumulated := c.num("residual"), c.num("qty"), c.num("accumulated")
	method, ok := depMethod(c.str("method"))
	if !ok {
		if strings.Contains(strings.ToLower(c.str("method")), "sum") {
			x.warn(r.ref("method"), "method_replaced", "sum-of-years-digits is not supported; straight line is used")
			method = assets.StraightLine
		} else {
			c.failf("method", "unknown_method", "depreciation method "+strconvQuote(c.str("method"))+" not understood")
		}
	}
	if !cost.IsPositive() {
		c.failf("cost", "required", "Cost must be more than zero")
	}
	if len(c.errs) > 0 {
		return "", nil
	}
	key := keyOf(r)
	if _, ok := x.done("asset", key); ok {
		return "skipped", nil
	}
	obe, err := x.obe()
	if err != nil {
		return "", err
	}
	mode := "credit"
	months := int32(life.IntPart())
	in := assets.AssetInput{Name: &name, Cost: &cost, Method: &method, AcquisitionMode: &mode, CreditAccountID: &obe}
	ad := datex.Of(acq)
	in.AcquisitionDate = &ad
	if !start.IsZero() {
		sd := datex.Of(start)
		in.DepreciationStart = &sd
	}
	if months > 0 {
		in.UsefulLifeMonths = &months
	}
	if !residual.IsZero() {
		in.ResidualValue = &residual
	}
	if qty.IsPositive() {
		in.Quantity = &qty
	}
	if v := c.str("location"); v != "" {
		in.Location = &v
	}
	if v := c.str("notes"); v != "" {
		in.Description = &v
	}
	if v := c.str("category"); v != "" {
		cid, err := x.assetCategory(v)
		if err != nil {
			return "", err
		}
		in.CategoryID = &cid
	}
	for f, dst := range map[string]**uuid.UUID{"asset_account": &in.AssetAccountID, "accum_account": &in.AccumulatedAccountID, "expense_account": &in.ExpenseAccountID} {
		if v := c.str(f); v != "" {
			if aid, ok := x.account(v); ok {
				*dst = &aid
			} else {
				x.warn(r.ref(f), "account_not_found", "account "+v+" not found; the default is used")
			}
		}
	}
	// The asset enters the books at the cut-over date with what has been
	// depreciated so far; later depreciation runs from there.
	asOf := x.opening
	if asOf.IsZero() || asOf.Before(acq) {
		asOf = acq
	}
	if accumulated.IsPositive() {
		d := datex.Of(asOf)
		in.OpeningAsOf, in.OpeningAccumulated = &d, &accumulated
	} else if !x.opening.IsZero() && x.opening.After(acq) {
		d := datex.Of(asOf)
		in.OpeningAsOf = &d
	}
	a, err := assets.CreateAsset(x.ctx, x.q, in)
	if err != nil {
		return "", err
	}
	return "created", x.record("asset", key, a.ID)
}
