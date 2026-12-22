package imports

import "strings"

// Entities an import can create, processed in dependency order (see
// Preset.Order).
const (
	EntAccount         = "account"
	EntContact         = "contact"
	EntItem            = "item"
	EntOpening         = "opening" // account opening balances on their own sheet
	EntStock           = "stock"   // opening stock on its own sheet
	EntAsset           = "asset"
	EntSalesInvoice    = "sales_invoice"
	EntPurchaseBill    = "purchase_bill"
	EntSalesPayment    = "sales_payment"
	EntPurchasePayment = "purchase_payment"
	EntJournal         = "journal"
)

// Layouts of a sheet.
const (
	LayoutFlat         = "flat"         // one row per record
	LayoutGrouped      = "grouped"      // one row per line, lines grouped by a number column
	LayoutContinuation = "continuation" // one wide row per document; rows with a blank header continue it
	LayoutRowType      = "rowtype"      // column A says HEADER / ITEM / EXPENSE; label rows on top
)

// Spec says how one kind of sheet maps to an entity. Header, Line and
// Expense map our field names to the column headers that carry them
// (compared after normHeader).
type Spec struct {
	ID       string              `json:"id"`
	Preset   string              `json:"preset"`
	Entity   string              `json:"entity"`
	Label    string              `json:"label"`
	Layout   string              `json:"layout"`
	Header   map[string][]string `json:"header"`
	Line     map[string][]string `json:"line,omitempty"`
	Expense  map[string][]string `json:"expense,omitempty"`
	Require  []string            `json:"require,omitempty"` // headers that identify the sheet
	GroupBy  string              `json:"group_by,omitempty"`
	Defaults map[string]string   `json:"defaults,omitempty"`
	// ContinuationKeys: header fields that are all blank on a continuation row.
	ContinuationKeys []string `json:"continuation_keys,omitempty"`
	// RowTypes for LayoutRowType: the column-A words for header, item and
	// expense rows (expense may be empty). Label rows come first, one per type.
	RowTypes []string `json:"row_types,omitempty"`
	// DateOrder is the numeric date order when the data doesn't tell
	// (a day or month above 12 settles it): "dmy" (default) or "mdy".
	DateOrder string `json:"date_order,omitempty"`
}

// Preset is a family of sheets exported by one kind of accounting app,
// named neutrally.
type Preset struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	LabelEn     string   `json:"label_en"`
	Description string   `json:"description"`
	Order       []string `json:"order"` // entity processing order
	Specs       []Spec   `json:"specs"`
}

// defaultOrder creates masters, then opening balances, then documents
// (purchases before sales so stock exists), then payments and journals.
var defaultOrder = []string{EntAccount, EntContact, EntItem, EntOpening, EntStock, EntAsset,
	EntPurchaseBill, EntSalesInvoice, EntPurchasePayment, EntSalesPayment, EntJournal}

// stagedOrder follows the seven-stage order of the format B import centre:
// master data, purchases, sales, inventory, expenses, journals, bank. Format
// B's expense and bank stages have no documented columns; their sheets go
// through the generic journal mapper.
var stagedOrder = []string{EntAccount, EntContact, EntItem, EntOpening, EntAsset,
	EntPurchaseBill, EntPurchasePayment, EntSalesInvoice, EntSalesPayment, EntStock, EntJournal}

func a(s ...string) []string { return s }

// contactA is the shared column map of the format A customer and supplier sheets.
func contactA(code string) map[string][]string {
	return map[string][]string{
		"category": a("kategori"), "code": a(code), "name": a("nama"), "contact_person": a("kontak"),
		"phone": a("no. telp. bisnis"), "mobile": a("handphone"), "email": a("email"), "website": a("website"),
		"opening_date": a("saldo awal per tanggal"), "opening_balance": a("saldo awal"), "opening_number": a("no. faktur saldo"),
		"opening_terms": a("syarat bayar saldo"), "address": a("alamat penagihan", "alamat pembayaran"), "city": a("kota"),
		"postal_code": a("kode pos"), "payment_terms": a("syarat pembayaran"), "tax_id_type": a("tipe wajib pajak"),
		"tax_id_number": a("nomor wajib pajak"), "taxpayer_name": a("nama wajib pajak"), "nitku": a("id tku"),
		"tx_type": a("tipe transaksi"), "tx_detail": a("detail transaksi"), "nppkp": a("nppkp"), "tax_address": a("alamat (pajak)"),
		"tax_city": a("kota (pajak)"), "prices_include_tax": a("default total faktur sudah termasuk pajak"), "notes": a("catatan"),
		"inactive": a("non aktif"), "ar_account": a("akun piutang"), "ap_account": a("akun utang"),
	}
}

// PresetA reads the spreadsheet templates of one widely used Indonesian
// accounting app ("format A"): masters with opening balances on the same
// sheet, wide sales documents with continuation rows, and HEADER/ITEM/EXPENSE
// row-type purchase documents.
var PresetA = Preset{
	ID: "preset_a", Label: "Ekspor spreadsheet aplikasi akuntansi (format A)", LabelEn: "Accounting app spreadsheet export (format A)",
	Description: "Templat impor per daftar: akun (dengan saldo awal), pelanggan dan pemasok (dengan faktur saldo awal), barang (dengan stok awal), aset tetap, faktur penjualan (format baris lebar), penerimaan penjualan, faktur pembelian dan pembayaran pembelian (format HEADER/ITEM/EXPENSE).",
	Order:       defaultOrder,
	Specs: []Spec{
		{ID: "a_accounts", Entity: EntAccount, Label: "Akun perkiraan", Layout: LayoutFlat, Require: a("tipe akun", "kode perkiraan"),
			Header: map[string][]string{"type": a("tipe akun"), "code": a("kode perkiraan"), "name": a("nama"), "parent": a("akun induk"),
				"currency": a("mata uang"), "opening_balance": a("saldo awal"), "opening_date": a("per tgl"), "notes": a("catatan")}},
		{ID: "a_customers", Entity: EntContact, Label: "Pelanggan", Layout: LayoutFlat, Require: a("id pelanggan", "nama"),
			Header: contactA("id pelanggan"), Defaults: map[string]string{"kind": "customer"}},
		{ID: "a_suppliers", Entity: EntContact, Label: "Pemasok", Layout: LayoutFlat, Require: a("id pemasok", "nama"),
			Header: contactA("id pemasok"), Defaults: map[string]string{"kind": "supplier"}},
		{ID: "a_items", Entity: EntItem, Label: "Barang dan jasa", Layout: LayoutFlat, Require: a("kode barang", "nama barang", "jenis barang"),
			Header: map[string][]string{"category": a("kategori barang"), "code": a("kode barang"), "name": a("nama barang"), "type": a("jenis barang"),
				"barcode": a("upc/barcode"), "unit": a("satuan"), "unit2": a("satuan #2"), "ratio2": a("rasio satuan #2"), "unit3": a("satuan #3"),
				"ratio3": a("rasio satuan #3"), "unit4": a("satuan #4"), "ratio4": a("rasio satuan #4"), "unit5": a("satuan #5"), "ratio5": a("rasio satuan #5"),
				"sell_price": a("def. hrg. jual satuan #1"), "buy_price": a("harga beli"), "min_stock": a("batas minimum stok"),
				"coretax_code": a("kode barang pajak"), "ppn": a("ppn"), "opening_warehouse": a("gudang saldo awal"),
				"opening_qty": a("kuantitas saldo awal"), "opening_unit": a("satuan saldo awal"), "opening_cost": a("nilai satuan"),
				"opening_date": a("per tanggal"), "notes": a("catatan"), "inactive": a("non aktif"),
				"inventory_account": a("persediaan"), "income_account": a("penjualan"), "cogs_account": a("beban pokok penjualan")}},
		{ID: "a_assets", Entity: EntAsset, Label: "Aset tetap", Layout: LayoutFlat, Require: a("kode aset", "metode penyusutan"),
			Header: map[string][]string{"category": a("kategori aset"), "code": a("kode aset"), "name": a("nama"), "qty": a("kuantitas"),
				"life_months": a("umur aset bulan"), "life_years": a("umur aset tahun"), "acquisition_date": a("tanggal beli"),
				"start_date": a("tanggal pakai"), "method": a("metode penyusutan"), "cost": a("jumlah"), "intangible": a("aset tidak berwujud"),
				"asset_account": a("akun aset"), "accum_account": a("akun akumulasi penyusutan"), "expense_account": a("akun beban penyusutan"),
				"fiscal": a("pajak"), "fiscal_group": a("kategori pajak"), "notes": a("catatan"), "residual": a("nilai sisa"),
				"location": a("lokasi aset"), "accumulated": a("akumulasi penyusutan", "akumulasi penyusutan awal")}},
		{ID: "a_sales_invoices", Entity: EntSalesInvoice, Label: "Faktur penjualan", Layout: LayoutContinuation,
			Require: a("customer no", "number", "date", "item:item no"), ContinuationKeys: a("contact", "number", "date"), DateOrder: "mdy",
			Header: map[string][]string{"contact": a("customer no"), "number": a("number"), "date": a("date"), "taxable": a("taxable"),
				"prices_include_tax": a("total including vat"), "faktur_number": a("tax invoice number"), "discount_percent": a("invoice discount (%)"),
				"discount_amount": a("invoice discount (rp)"), "notes": a("description"), "reference": a("po no"), "due_date": a("due date"),
				"ar_account": a("account receivable number")},
			Line: map[string][]string{"item": a("item:item no"), "qty": a("item:quantity"), "unit_price": a("item:unitprice"), "unit": a("item:unit"),
				"warehouse": a("item:warehouse name"), "description": a("item:name"), "discount_percent": a("item:item discount (%)"),
				"discount_amount": a("item:item discount (rp)")},
			Expense: map[string][]string{"account": a("expense:account no"), "amount": a("expense:expense value"), "description": a("expense:expense name"),
				"notes": a("expense:expense note")}},
		{ID: "a_sales_receipts", Entity: EntSalesPayment, Label: "Penerimaan penjualan", Layout: LayoutContinuation,
			Require: a("customer no", "bank account no", "invoice number"), ContinuationKeys: a("contact", "number", "date"), DateOrder: "mdy",
			Header: map[string][]string{"contact": a("customer no"), "number": a("number"), "date": a("date"), "account": a("bank account no"),
				"notes": a("description"), "total": a("payment total"), "method": a("paying bank")},
			Line: map[string][]string{"invoice": a("invoice number"), "amount": a("payment value"), "discount": a("total discount"),
				"discount_account": a("discount account no")}},
		{ID: "a_purchase_invoices", Entity: EntPurchaseBill, Label: "Faktur pembelian", Layout: LayoutRowType,
			RowTypes: a("header", "item", "expense"), Require: a("no pemasok", "kode barang", "no biaya"),
			Header: map[string][]string{"number": a("no form"), "supplier_invoice_number": a("no faktur"), "date": a("tgl faktur"),
				"contact": a("no pemasok"), "taxable": a("kena ppn"), "prices_include_tax": a("total termasuk ppn"),
				"tax_invoice_number": a("nomor faktur pajak"), "discount_percent": a("diskon faktur (%)"), "discount_amount": a("diskon faktur (rp)"),
				"notes": a("keterangan"), "payment_terms": a("syarat pembayaran"), "ap_account": a("nomor akun hutang"),
				"tax_invoice_date": a("tgl faktur pajak")},
			Line: map[string][]string{"item": a("kode barang"), "description": a("nama barang"), "qty": a("kuantitas"), "unit": a("satuan"),
				"unit_price": a("harga satuan"), "discount_percent": a("diskon barang (%)"), "discount_amount": a("diskon barang (rp)"),
				"warehouse": a("nama gudang")},
			Expense: map[string][]string{"account": a("no biaya"), "description": a("nama biaya"), "amount": a("nilai biaya"), "notes": a("catatan biaya")}},
		{ID: "a_purchase_payments", Entity: EntPurchasePayment, Label: "Pembayaran pembelian", Layout: LayoutRowType,
			RowTypes: a("header", "invoice"), Require: a("kas/bank", "pembayaran ke", "no. faktur"), DateOrder: "mdy",
			Header: map[string][]string{"account": a("kas/bank"), "contact": a("pembayaran ke"), "date": a("tanggal bayar"),
				"total": a("total pembayaran"), "method": a("metode bayar"), "notes": a("keterangan")},
			Line: map[string][]string{"invoice": a("no. faktur"), "amount": a("bayar"), "discount_account": a("no akun diskon"),
				"discount": a("total diskon")}},
	},
}

// Generic column names (English and Indonesian) for each entity. They back
// format B (whose template columns are not documented yet), the manual
// mapper and any sheet whose headers are close enough.
var generic = map[string]Spec{
	EntAccount: {Layout: LayoutFlat, Header: map[string][]string{
		"code": a("code", "account code", "kode", "kode akun", "nomor akun", "no akun", "account number"),
		"name": a("name", "account name", "nama", "nama akun"), "type": a("type", "account type", "category", "tipe", "tipe akun", "kategori", "kategori akun"),
		"parent":          a("parent", "parent account", "parent code", "akun induk", "induk", "sub akun dari"),
		"opening_balance": a("opening balance", "balance", "saldo awal", "saldo"), "opening_date": a("opening date", "as of", "tanggal saldo", "per tanggal"),
		"notes": a("description", "notes", "deskripsi", "catatan", "keterangan")}},
	EntContact: {Layout: LayoutFlat, Header: map[string][]string{
		"code":    a("code", "contact code", "kode", "kode kontak", "id kontak", "customer id", "vendor id"),
		"name":    a("name", "display name", "contact name", "nama", "nama tampilan", "nama kontak"),
		"company": a("company", "company name", "perusahaan", "nama perusahaan"), "kind": a("type", "contact type", "tipe kontak", "jenis kontak", "tipe"),
		"email": a("email", "emailid", "email id", "email address", "surel"), "phone": a("phone", "telepon", "no telepon", "no. telp"),
		"mobile": a("mobile", "mobile phone", "mobilephone", "handphone", "hp"), "address": a("address", "billing address", "alamat", "alamat penagihan"),
		"city": a("city", "billing city", "kota"), "postal_code": a("postal code", "zip", "billing code", "billing zip code", "kode pos"),
		"tax_id_type": a("tax id type", "jenis identitas pajak"), "tax_id_number": a("npwp", "tax id", "tax number", "nik", "nomor npwp", "tax registration number"),
		"taxpayer_name": a("taxpayer name", "nama wajib pajak", "nama npwp"), "nitku": a("nitku", "id tku"),
		"payment_terms": a("payment terms", "terms", "termin", "syarat pembayaran"), "opening_balance": a("opening balance", "saldo awal"),
		"opening_date": a("opening date", "tanggal saldo awal"), "opening_number": a("opening invoice", "no faktur saldo awal"),
		"country":    a("country", "country code", "billing country", "negara", "kode negara"),
		"is_foreign": a("is foreign", "foreign", "luar negeri", "kontak luar negeri"),
		"notes":      a("notes", "catatan", "keterangan")}},
	EntItem: {Layout: LayoutFlat, Header: map[string][]string{
		"code": a("code", "item code", "sku", "kode", "kode produk", "kode barang"), "name": a("name", "item name", "product name", "nama", "nama produk", "nama barang"),
		"type": a("type", "item type", "product type", "jenis", "tipe produk", "jenis barang"), "category": a("category", "kategori", "kategori produk"),
		"unit": a("unit", "usage unit", "satuan", "unit name"), "sell_price": a("sell price", "selling price", "rate", "sales price", "harga jual"),
		"buy_price": a("buy price", "purchase price", "purchase rate", "cost price", "harga beli"), "description": a("description", "deskripsi"),
		"barcode": a("barcode", "upc"), "coretax_code": a("coretax code", "kode barang jasa", "kode barang pajak"),
		"opening_qty": a("opening stock", "opening qty", "stok awal", "kuantitas awal"), "opening_value": a("opening stock value", "nilai stok awal"),
		"opening_cost": a("opening unit cost", "unit cost", "harga pokok awal"), "opening_warehouse": a("warehouse", "gudang"),
		"opening_date":    a("opening date", "tanggal stok awal"),
		"income_account":  a("sales account", "income account", "account", "akun penjualan"),
		"expense_account": a("purchase account", "akun pembelian"), "inventory_account": a("inventory account", "akun persediaan")}},
	EntOpening: {Layout: LayoutFlat, Header: map[string][]string{
		"account": a("account code", "account", "kode akun", "akun", "code", "kode"), "debit": a("debit", "debet"), "credit": a("credit", "kredit"),
		"balance": a("balance", "opening balance", "saldo", "saldo awal"), "date": a("date", "as of", "tanggal")}},
	EntStock: {Layout: LayoutFlat, Header: map[string][]string{
		"item": a("item", "item code", "sku", "kode barang", "kode produk", "produk"), "warehouse": a("warehouse", "gudang"),
		"qty": a("qty", "quantity", "kuantitas", "jumlah"), "unit_cost": a("unit cost", "cost", "harga pokok", "harga satuan"),
		"value": a("value", "total value", "nilai"), "date": a("date", "tanggal")}},
	EntAsset: {Layout: LayoutFlat, Header: map[string][]string{
		"code": a("code", "asset code", "asset number", "kode aset", "nomor aset"), "name": a("name", "asset name", "nama", "nama aset"),
		"category": a("category", "asset type", "kategori"), "acquisition_date": a("acquisition date", "purchase date", "tanggal perolehan", "tanggal beli"),
		"start_date": a("depreciation start", "start date", "tanggal mulai", "tanggal pakai"), "cost": a("cost", "purchase price", "harga perolehan", "nilai perolehan"),
		"life_months": a("useful life months", "masa manfaat bulan"), "life_years": a("useful life", "useful life years", "masa manfaat", "masa manfaat tahun"),
		"method": a("method", "depreciation method", "metode", "metode penyusutan"), "residual": a("residual value", "salvage value", "nilai sisa", "nilai residu"),
		"accumulated": a("accumulated depreciation", "akumulasi penyusutan"), "asset_account": a("asset account", "akun aset"),
		"accum_account": a("accumulated depreciation account", "akun akumulasi penyusutan"), "expense_account": a("depreciation expense account", "akun beban penyusutan"),
		"location": a("location", "lokasi")}},
	EntSalesInvoice: {Layout: LayoutGrouped, GroupBy: "number", Header: map[string][]string{
		"number": a("invoice number", "invoice no", "number", "nomor", "no faktur", "nomor faktur", "nomor invoice"),
		"date":   a("invoice date", "date", "tanggal", "tanggal faktur", "tanggal transaksi"), "due_date": a("due date", "jatuh tempo", "tanggal jatuh tempo"),
		"contact": a("customer", "customer name", "customer code", "pelanggan", "nama pelanggan", "kode pelanggan"), "status": a("status", "invoice status"),
		"reference": a("reference", "reference#", "reference number", "order number", "referensi", "no referensi"),
		"notes":     a("notes", "customer notes", "memo", "catatan", "pesan"), "faktur_number": a("tax invoice number", "nomor faktur pajak", "nsfp"),
		"prices_include_tax": a("prices include tax", "is inclusive tax", "harga termasuk pajak")},
		Line: map[string][]string{"item": a("item", "item name", "item code", "sku", "product", "produk", "kode produk", "kode barang"),
			"description": a("item desc", "item description", "line description", "deskripsi", "deskripsi produk"),
			"qty":         a("quantity", "qty", "kuantitas", "jumlah"), "unit": a("unit", "usage unit", "satuan"),
			"unit_price":       a("item price", "rate", "unit price", "price", "harga", "harga satuan"),
			"discount_percent": a("discount (%)", "discount percent", "diskon (%)", "diskon %"), "discount_amount": a("discount amount", "discount", "diskon"),
			"tax_percent": a("item tax %", "item tax%", "tax %", "tax percentage", "pajak (%)", "ppn (%)"), "account": a("account", "akun"),
			"warehouse": a("warehouse", "gudang")}},
	EntPurchaseBill: {Layout: LayoutGrouped, GroupBy: "number", Header: map[string][]string{
		"number": a("bill number", "bill no", "number", "nomor", "no faktur", "nomor tagihan", "nomor faktur pembelian"),
		"date":   a("bill date", "date", "tanggal", "tanggal faktur", "tanggal transaksi"), "due_date": a("due date", "jatuh tempo", "tanggal jatuh tempo"),
		"contact": a("vendor", "vendor name", "supplier", "supplier name", "supplier code", "pemasok", "nama pemasok", "kode pemasok", "vendor code"),
		"status":  a("status", "bill status"), "reference": a("reference", "reference#", "reference number", "referensi"),
		"notes": a("notes", "memo", "catatan"), "tax_invoice_number": a("tax invoice number", "nomor faktur pajak", "nsfp"),
		"tax_invoice_date": a("tax invoice date", "tanggal faktur pajak"), "prices_include_tax": a("prices include tax", "is inclusive tax", "harga termasuk pajak")},
		Line: map[string][]string{"item": a("item", "item name", "item code", "sku", "product", "produk", "kode produk", "kode barang"),
			"description": a("description", "item desc", "deskripsi"), "qty": a("quantity", "qty", "kuantitas", "jumlah"), "unit": a("unit", "satuan"),
			"unit_price":       a("rate", "unit price", "price", "item price", "harga", "harga satuan"),
			"discount_percent": a("discount (%)", "discount percent", "diskon (%)"), "discount_amount": a("discount amount", "discount", "diskon"),
			"tax_percent": a("tax percentage", "item tax %", "item tax%", "tax %", "pajak (%)", "ppn (%)"), "account": a("account", "akun"),
			"warehouse": a("warehouse", "gudang")}},
	EntSalesPayment: {Layout: LayoutGrouped, GroupBy: "number", Header: map[string][]string{
		"number": a("payment number", "payment no", "receipt number", "nomor", "nomor penerimaan", "no penerimaan"),
		"date":   a("date", "payment date", "tanggal", "tanggal pembayaran"), "contact": a("customer", "customer name", "customer code", "pelanggan", "nama pelanggan"),
		"account": a("deposit to", "deposit account", "bank account", "account", "setor ke", "akun kas", "kas/bank"),
		"method":  a("payment mode", "payment method", "metode pembayaran", "cara bayar"), "notes": a("description", "notes", "memo", "catatan"),
		"reference": a("reference number", "reference", "referensi"), "total": a("amount", "total", "jumlah", "total pembayaran")},
		Line: map[string][]string{"invoice": a("invoice number", "invoice no", "nomor faktur", "no faktur"),
			"amount": a("amount applied to invoice", "invoice amount applied", "amount applied", "jumlah dibayar", "dibayar", "nilai pembayaran")}},
	EntPurchasePayment: {Layout: LayoutGrouped, GroupBy: "number", Header: map[string][]string{
		"number": a("payment number", "payment no", "nomor", "nomor pembayaran", "no pembayaran"),
		"date":   a("date", "payment date", "tanggal", "tanggal pembayaran"), "contact": a("vendor", "vendor name", "supplier", "supplier name", "pemasok", "nama pemasok"),
		"account": a("paid through", "paid from", "bank account", "account", "bayar dari", "akun kas", "kas/bank"),
		"method":  a("payment mode", "payment method", "metode pembayaran", "cara bayar"), "notes": a("description", "notes", "memo", "catatan"),
		"reference": a("reference number", "reference", "referensi"), "total": a("amount", "total", "jumlah", "total pembayaran")},
		Line: map[string][]string{"invoice": a("bill number", "bill no", "nomor tagihan", "no faktur", "nomor faktur"),
			"amount": a("amount applied to bill", "bill amount applied", "amount applied", "jumlah dibayar", "dibayar", "nilai pembayaran")}},
	EntJournal: {Layout: LayoutGrouped, GroupBy: "number", Header: map[string][]string{
		"number": a("journal number", "journal no", "number", "nomor", "nomor jurnal", "no jurnal", "no transaksi", "nomor transaksi"),
		"date":   a("journal date", "date", "tanggal", "tanggal transaksi"), "memo": a("notes", "memo", "description", "keterangan", "catatan", "deskripsi"),
		"reference": a("reference number", "reference", "referensi")},
		Line: map[string][]string{"account": a("account", "account code", "akun", "kode akun", "nomor akun"),
			"debit": a("debit", "debet"), "credit": a("credit", "kredit"), "description": a("line description", "description (line)", "deskripsi baris"),
			"contact": a("contact name", "contact", "kontak", "nama kontak")}},
}

// genericSpec returns the generic spec of an entity for a preset.
func genericSpec(preset, entity string) Spec {
	g := generic[entity]
	g.ID, g.Preset, g.Entity, g.Label = preset+"_"+entity, preset, entity, entity
	if g.Layout == LayoutGrouped && g.GroupBy == "" {
		g.GroupBy = "number"
	}
	return g
}

// PresetB is the staged import of a second widely used cloud accounting
// app ("format B"). Its research notes give the stage order only, so every
// sheet goes through the generic column names (or a manual mapping), and
// entities are processed in that order.
var PresetB = Preset{
	ID: "preset_b", Label: "Ekspor spreadsheet aplikasi akuntansi (format B)", LabelEn: "Accounting app spreadsheet export (format B)",
	Description: "Impor bertahap: data master, pembelian, penjualan, persediaan, biaya, jurnal, lalu kas & bank. Kolom dipetakan otomatis dari nama kolom umum atau dipetakan manual.",
	Order:       stagedOrder,
}

// PresetC reads the per-list CSV exports of a third cloud accounting app
// ("format C"): references by display name, one row per document line.
var PresetC = Preset{
	ID: "preset_c", Label: "Ekspor CSV aplikasi akuntansi (format C)", LabelEn: "Accounting app CSV export (format C)",
	Description: "Berkas CSV per daftar: akun, kontak, barang, faktur, tagihan, pembayaran dan jurnal. Rujukan memakai nama tampilan.",
	Order:       defaultOrder,
	Specs: []Spec{
		withRequire(genericC(EntAccount), "c_accounts", "Akun", "account name", "account type"),
		withRequire(genericC(EntContact), "c_contacts", "Kontak", "display name"),
		withRequire(genericC(EntItem), "c_items", "Barang", "item name", "item type"),
		withRequire(genericC(EntSalesInvoice), "c_invoices", "Faktur penjualan", "invoice number", "invoice date"),
		withRequire(genericC(EntPurchaseBill), "c_bills", "Tagihan pembelian", "bill number", "bill date"),
		withRequire(genericC(EntSalesPayment), "c_customer_payments", "Penerimaan pelanggan", "payment number", "invoice number"),
		withRequire(genericC(EntPurchasePayment), "c_vendor_payments", "Pembayaran pemasok", "payment number", "bill number"),
		withRequire(genericC(EntJournal), "c_journals", "Jurnal", "journal number", "journal date"),
	},
}

func genericC(entity string) Spec { return genericSpec("preset_c", entity) }

func withRequire(s Spec, id, label string, req ...string) Spec {
	s.ID, s.Label, s.Require = id, label, req
	return s
}

// GenericPreset is the manual mapper: the user picks the entity per sheet.
var GenericPreset = Preset{
	ID: "generic", Label: "Spreadsheet umum (petakan kolom sendiri)", LabelEn: "Any spreadsheet (map the columns yourself)",
	Description: "Pilih jenis data per lembar; kolom dengan nama umum dipetakan otomatis, sisanya bisa dipetakan manual.",
	Order:       defaultOrder,
}

// Presets lists every preset.
var Presets = []Preset{PresetA, PresetB, PresetC, GenericPreset}

// PresetByID finds a preset.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// specFor returns the spec for a sheet given an explicit preset and entity:
// the preset's own spec when it has one, else the generic one.
func specFor(preset, entity, specID string) (Spec, bool) {
	p, ok := PresetByID(preset)
	if !ok {
		return Spec{}, false
	}
	for _, s := range p.Specs {
		if (specID != "" && s.ID == specID) || (specID == "" && s.Entity == entity) {
			s.Preset = preset
			return s, true
		}
	}
	if _, ok := generic[entity]; ok {
		return genericSpec(preset, entity), true
	}
	return Spec{}, false
}

// entityHint guesses an entity from a sheet or file name.
func entityHint(name string) string {
	n := strings.ToLower(name)
	hints := []struct {
		entity string
		words  []string
	}{
		{EntSalesPayment, a("customer payment", "penerimaan", "receive payment", "pembayaran pelanggan")},
		{EntPurchasePayment, a("vendor payment", "supplier payment", "pembayaran pemasok", "pembayaran pembelian", "purchase payment")},
		{EntSalesInvoice, a("invoice", "penjualan", "sales")},
		{EntPurchaseBill, a("bill", "pembelian", "purchase", "tagihan")},
		{EntJournal, a("journal", "jurnal", "biaya", "expense", "bank", "kas")},
		{EntOpening, a("opening", "saldo awal")},
		{EntStock, a("stock", "stok", "persediaan", "inventory")},
		{EntAsset, a("asset", "aset")},
		{EntItem, a("item", "product", "produk", "barang")},
		{EntContact, a("contact", "kontak", "customer", "pelanggan", "vendor", "supplier", "pemasok")},
		{EntAccount, a("account", "akun", "coa", "chart")},
	}
	for _, h := range hints {
		for _, w := range h.words {
			if strings.Contains(n, w) {
				return h.entity
			}
		}
	}
	return ""
}
