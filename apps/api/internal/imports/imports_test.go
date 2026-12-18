package imports_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/kugie-app/notulen/apps/api/internal/imports"
	"github.com/kugie-app/notulen/apps/api/internal/money"
	"github.com/kugie-app/notulen/apps/api/internal/testutil/apitest"
)

// All fixtures here are synthetic: made-up companies, codes and amounts laid
// out like the export formats the presets read.

type sheet struct {
	name string
	rows [][]any
}

func xlsx(t *testing.T, sheets ...sheet) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, s := range sheets {
		if i == 0 {
			if err := f.SetSheetName("Sheet1", s.name); err != nil {
				t.Fatal(err)
			}
		} else if _, err := f.NewSheet(s.name); err != nil {
			t.Fatal(err)
		}
		for r, row := range s.rows {
			cell, _ := excelize.CoordinatesToCellName(1, r+1)
			if err := f.SetSheetRow(s.name, cell, &row); err != nil {
				t.Fatal(err)
			}
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func csvOf(rows ...string) []byte { return []byte(strings.Join(rows, "\n") + "\n") }

type upload struct {
	name string
	data []byte
}

type importView struct {
	ID      string
	Status  string
	Preset  string
	Error   string
	Sheets  []imports.Assignment
	Summary imports.Summary
}

// start uploads files into one import and returns it.
func start(t *testing.T, c *apitest.Client, preset, opening string, files ...upload) importView {
	t.Helper()
	fields := map[string]string{"opening_date": opening}
	if preset != "" {
		fields["preset"] = preset
	}
	st, body := c.Upload(c.B("/imports"), "file", files[0].name, files[0].data, fields)
	if st != 201 {
		t.Fatalf("upload %s: %d %s", files[0].name, st, body)
	}
	var imp importView
	_ = json.Unmarshal(body, &imp)
	for _, f := range files[1:] {
		st, body := c.Upload(c.B("/imports/"+imp.ID+"/files"), "file", f.name, f.data, nil)
		if st != 200 {
			t.Fatalf("add %s: %d %s", f.name, st, body)
		}
		_ = json.Unmarshal(body, &imp)
	}
	return imp
}

type preview struct {
	Summary imports.Summary
	Issues  []imports.Issue
}

func commit(t *testing.T, c *apitest.Client, id string) importView {
	t.Helper()
	st, body := c.Raw("POST", c.B("/imports/"+id+"/commit"), nil)
	if st != 200 {
		t.Fatalf("commit: %d %s", st, body)
	}
	var imp importView
	_ = json.Unmarshal(body, &imp)
	if imp.Status != "committed" {
		t.Fatalf("commit status %s: %s", imp.Status, imp.Error)
	}
	return imp
}

func mustClean(t *testing.T, c *apitest.Client, imp importView) {
	t.Helper()
	if imp.Summary.Errors == 0 {
		return
	}
	var log []imports.LogEntry
	c.Do("GET", c.B("/imports/"+imp.ID+"/log"), nil, &log)
	for _, l := range log {
		if l.Level == "error" {
			t.Errorf("%s %s %s: %s %s", l.Sheet, l.Cell, l.Level, l.Code, l.Message)
		}
	}
	t.FailNow()
}

func created(s imports.Summary) int {
	n := 0
	for _, c := range s.Entities {
		n += c.Created
	}
	return n
}

// tb is the trial balance by account code (debit minus credit), zero rows
// left out.
func tb(t *testing.T, c *apitest.Client) map[string]string {
	t.Helper()
	rows, err := c.Deps.Pool.Query(context.Background(), `
		SELECT a.code, sum(l.debit - l.credit) FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.business_id = $1 GROUP BY a.code HAVING sum(l.debit - l.credit) <> 0`, c.BusinessID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var code string
		var d money.D
		if err := rows.Scan(&code, &d); err != nil {
			t.Fatal(err)
		}
		out[code] = d.StringFixed(2)
	}
	return out
}

func tbString(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s ", k, m[k])
	}
	return b.String()
}

func expectTB(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()
	for code, w := range want {
		if got[code] != w {
			t.Errorf("account %s = %q, want %s", code, got[code], w)
		}
	}
	if t.Failed() {
		t.Fatalf("trial balance: %s", tbString(got))
	}
}

func sameTB(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	if tbString(a) != tbString(b) {
		t.Fatalf("%s: trial balance changed\nbefore %s\nafter  %s", what, tbString(a), tbString(b))
	}
}

type counts struct{ contacts, items, accounts, invoices, bills int }

func live(t *testing.T, c *apitest.Client) counts {
	t.Helper()
	var n counts
	err := c.Deps.Pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM contacts WHERE business_id = $1 AND NOT is_archived),
		(SELECT count(*) FROM items WHERE business_id = $1 AND NOT is_archived),
		(SELECT count(*) FROM accounts WHERE business_id = $1 AND NOT is_archived),
		(SELECT count(*) FROM sales_invoices WHERE business_id = $1 AND state <> 'void'),
		(SELECT count(*) FROM purchase_bills WHERE business_id = $1 AND status <> 'void')`, c.BusinessID).
		Scan(&n.contacts, &n.items, &n.accounts, &n.invoices, &n.bills)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// roundTrip checks the three promises of every preset: a re-run of the same
// import and a fresh import of the same files change nothing, and undo
// brings the books back.
func roundTrip(t *testing.T, c *apitest.Client, imp importView, before map[string]string, beforeN counts, files func() importView) {
	t.Helper()
	after := tb(t, c)
	afterN := live(t, c)

	again := commit(t, c, imp.ID)
	if n := created(again.Summary); n != 0 {
		t.Fatalf("re-running the import created %d records: %+v", n, again.Summary.Entities)
	}
	sameTB(t, "re-run", after, tb(t, c))
	if live(t, c) != afterN {
		t.Fatalf("re-run changed counts: %+v -> %+v", afterN, live(t, c))
	}

	second := files()
	second = commit(t, c, second.ID)
	if n := created(second.Summary); n != 0 {
		t.Fatalf("importing the same files again created %d records: %+v", n, second.Summary.Entities)
	}
	sameTB(t, "second import", after, tb(t, c))

	var undone importView
	c.Do("POST", c.B("/imports/"+imp.ID+"/undo"), nil, &undone)
	if undone.Status != "undone" {
		t.Fatalf("undo: %+v", undone)
	}
	sameTB(t, "undo", before, tb(t, c))
	if got := live(t, c); got != beforeN {
		t.Fatalf("undo left records: before %+v after %+v", beforeN, got)
	}
	var audit int
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE business_id = $1 AND actor_type = 'import'`, c.BusinessID).Scan(&audit)
	if audit == 0 {
		t.Fatal("no audit entries with actor_type import")
	}
}

// --- format A ---------------------------------------------------------------

func presetAFiles(t *testing.T) []upload {
	explain := sheet{"Penjelasan Kolom", [][]any{{"Keterangan: hanya sheet pertama yang diimpor"}, {"Nama Kolom", "Status", "Keterangan"}, {"Kode", "Wajib", "kode"}}}
	accounts := xlsx(t, sheet{"Data Akun", [][]any{
		{"Tipe Akun", "Kode Perkiraan", "Nama", "Akun Induk", "Mata Uang", "Saldo Awal", "Kurs Saldo", "per Tgl", "Cabang Saldo", "Catatan"},
		{"BANK", "110101", "Bank Contoh Rekening Giro", "", "IDR", "50000000", "1", "31/12/2025", "", ""},
		{"AREC", "110301", "Piutang Dagang", "", "IDR", "1000000", "1", "31/12/2025", "", "diabaikan"},
		{"INTR", "110401", "Persediaan Barang Dagang", "", "IDR", "", "", "", "", ""},
		{"APAY", "210101", "Utang Dagang", "", "IDR", "", "", "", "", ""},
		{"EQTY", "310101", "Modal Disetor", "", "IDR", "40000000", "1", "31/12/2025", "", ""},
		{"REVE", "410101", "Pendapatan Ongkos Kirim", "", "IDR", "", "", "", "", ""},
		{"EXPS", "610102", "Beban Pengiriman", "610100", "IDR", "", "", "", "", ""},
		{"EXPS", "610100", "Beban Operasional", "", "IDR", "", "", "", "", ""},
	}}, explain)
	customers := xlsx(t, sheet{"Pelanggan", [][]any{
		{"Kategori", "ID Pelanggan", "Nama", "Email", "Handphone", "No. Telp. Bisnis", "Saldo awal per tanggal", "Saldo awal", "No. Faktur Saldo", "Syarat Bayar Saldo",
			"Alamat Penagihan", "Kota", "Kode Pos", "Syarat Pembayaran", "Tipe Wajib Pajak", "Nomor Wajib Pajak", "Nama Wajib Pajak", "ID TKU",
			"Tipe Transaksi", "Detail Transaksi", "NPPKP", "Akun Piutang", "Default Total Faktur sudah termasuk Pajak", "Non Aktif"},
		{"Umum", "C.00001", "PT Contoh Maju", "keu@contoh-maju.test", "0811000001", "", "31/12/2025", "5.000.000", "OB-001", "30",
			"Jl. Contoh No. 1", "Jakarta", "10110", "Net 30", "NPWP", "01.234.567.8-901.000", "PT Contoh Maju", "",
			"CTAS_INVOICE", "CTAS_KEPADA_SELAIN_PEMUNGUT_PPN", "", "", "Tidak", "Tidak"},
		{"Umum", "C.00002", "CV Contoh Sentosa", "", "", "021-5550002", "", "", "", "", "Jl. Contoh No. 2", "Bandung", "", "", "", "", "", "", "", "", "", "", "", ""},
	}}, explain)
	suppliers := xlsx(t, sheet{"Pemasok", [][]any{
		{"Kategori", "ID Pemasok", "Nama", "Email", "Saldo awal per tanggal", "Saldo awal", "No. Faktur Saldo", "Syarat Pembayaran", "Tipe Wajib Pajak", "Nomor Wajib Pajak", "Akun Utang", "Non Aktif"},
		{"Umum", "V.00001", "PT Contoh Pemasok", "", "31/12/2025", "3000000", "OB-AP-1", "14", "", "", "210101", "Tidak"},
	}}, explain)
	items := xlsx(t, sheet{"Barang", [][]any{
		{"Kategori Barang", "Kode Barang", "Nama Barang", "Jenis Barang", "Satuan", "Satuan #2", "Rasio Satuan #2", "Def. Hrg. Jual Satuan #1", "Harga Beli",
			"Gudang Saldo Awal", "Kuantitas Saldo Awal", "Satuan Saldo Awal", "Nilai Satuan", "Per Tanggal", "Persediaan", "Non Aktif"},
		{"Minuman", "100001", "Kopi Contoh 250g", "INV", "PCS", "DUS", "12", "75000", "50000", "Gudang Utama", "2", "DUS", "600000", "31/12/2025", "110401", "Tidak"},
		{"Jasa", "100002", "Jasa Instalasi Contoh", "SVC", "JAM", "", "", "500000", "", "", "", "", "", "", "", "Tidak"},
	}}, explain)
	assets := xlsx(t, sheet{"Aset", [][]any{
		{"Kategori Aset", "Kode Aset", "Nama", "Kuantitas", "Umur Aset Bulan", "Umur Aset Tahun", "Tanggal Beli", "Tanggal Pakai", "Metode Penyusutan", "Jumlah",
			"Aset Tidak Berwujud", "Akun Aset", "Akun Akumulasi Penyusutan", "Akun Beban Penyusutan", "Catatan", "Nilai Sisa", "Akumulasi Penyusutan"},
		{"Peralatan Kantor", "FA-01", "Laptop Contoh", "1", "48", "", "01/01/2024", "01/01/2024", "STRAIGHTLINE", "24000000", "Tidak", "", "", "", "", "0", "12000000"},
	}}, explain)
	// Wide sales invoice layout: English headers, month-first dates, rows
	// with a blank header continue the document above.
	si := []any{"CUSTOMER NO", "NUMBER", "BRANCH", "DATE", "TAXABLE", "ADDRESS", "TOTAL INCLUDING VAT", "TAX INVOICE NUMBER", "DESCRIPTION", "DUE DATE",
		"ITEM:ITEM NO", "ITEM:QUANTITY", "ITEM:UNITPRICE", "ITEM:UNIT", "ITEM:WAREHOUSE NAME ", "ITEM:NAME", "ITEM:ITEM DISCOUNT (%)",
		"EXPENSE:ACCOUNT NO", "EXPENSE:EXPENSE VALUE", "EXPENSE:EXPENSE NAME"}
	invoices := xlsx(t, sheet{"Template", [][]any{si,
		{"C.00001", "SI-001", "Pusat", "01/15/2026", "Yes", "", "No", "", "Penjualan Januari", "02/14/2026", "100001", "4", "75000", "PCS", "Gudang Utama", "", "", "410101", "100000", "Ongkos kirim"},
		{"", "", "", "", "", "", "", "", "", "", "100002", "1", "500000", "", "", "Instalasi", "", "", "", ""},
		{"C.00002", "SI-002", "Pusat", "01/20/2026", "No", "", "", "", "", "", "100001", "2", "75000", "PCS", "", "", "", "", "", ""},
	}}, sheet{"Description of the column", [][]any{{"Remarks"}}})
	receipts := xlsx(t, sheet{"Template", [][]any{
		{"CUSTOMER NO", "NUMBER", "BRANCH", "DATE", "BANK ACCOUNT NO", "CURRENCY", "EXCHANGE RATE (IF FOREIGN)", "DESCRIPTION", "PAYMENT TOTAL", "INVOICE NUMBER", "PAYMENT VALUE", "PAYING BANK", "DISCOUNT ACCOUNT NO", "TOTAL DISCOUNT"},
		{"C.00001", "RCP-001", "Pusat", "02/01/2026", "110101", "", "", "Pelunasan saldo awal", "5,000,000", "OB-001", "5,000,000", "Transfer Bank", "", ""},
		{"C.00002", "RCP-002", "Pusat", "02/03/2026", "110101", "", "", "", "150000", "SI-002", "150000", "Tunai", "", ""},
	}})
	// Row-type purchase invoice: three title rows, data from row 4.
	bills := xlsx(t, sheet{"Template Faktur Pembelian", [][]any{
		{"HEADER", "No Form", "No Faktur", "Tgl Faktur", "No Pemasok", "Alamat Faktur", "Kena PPN", "Total Termasuk PPN", "Nomor Faktur Pajak", "Tagihan Dimuka",
			"Diskon Faktur (%)", "Diskon Faktur (Rp)", "Keterangan", "Nama Cabang", "Pengiriman", "Tgl Pengiriman", "FOB", "Syarat Pembayaran"},
		{"ITEM", "Kode Barang", "Nama Barang", "Kuantitas", "Satuan", "Harga Satuan", "Diskon Barang (%)", "Diskon Barang (Rp)", "Catatan Barang", "Nama Gudang"},
		{"EXPENSE", "No Biaya", "Nama Biaya", "Nilai Biaya", "Catatan Biaya"},
		{"HEADER", "PI-001", "INV-CP-77", "10/01/2026", "V.00001", "", "Tidak", "Tidak", "", "Tidak", "", "", "Pembelian kopi", "Pusat", "", "", "", "30"},
		{"ITEM", "100001", "Kopi Contoh 250g", "1", "DUS", "600000", "", "", "", "Gudang Utama"},
		{"EXPENSE", "610102", "Ongkos kirim", "25000", ""},
	}}, sheet{"Penjelasan Kolom Header", [][]any{{"Keterangan"}}})
	payments := xlsx(t, sheet{"Template Pembayaran Pembelian", [][]any{
		{"HEADER", "Kas/Bank", "Pembayaran ke", "Tanggal Bayar", "Total Pembayaran", "Metode Bayar", "Keterangan", "Cabang"},
		{"INVOICE", "No. Faktur", "Bayar", "No Akun Diskon", "Total Diskon", "Dipotong PPh", "No. Bukti Potong"},
		{"HEADER", "110101", "V.00001", "01-25-26", "3,000,000", "Transfer", "Pelunasan saldo awal", "Pusat"},
		{"INVOICE", "OB-AP-1", "3,000,000", "", "", "", ""},
	}})
	return []upload{{"akun.xlsx", accounts}, {"pelanggan.xlsx", customers}, {"pemasok.xlsx", suppliers}, {"barang.xlsx", items},
		{"aset-tetap.xlsx", assets}, {"faktur-penjualan.xlsx", invoices}, {"penerimaan-penjualan.xlsx", receipts},
		{"faktur-pembelian.xlsx", bills}, {"pembayaran-pembelian.xlsx", payments}}
}

func TestPresetA(t *testing.T) {
	c := apitest.New(t)
	before, beforeN := tb(t, c), live(t, c)
	files := presetAFiles(t)
	imp := start(t, c, "", "2025-12-31", files...)
	if imp.Preset != "preset_a" {
		t.Fatalf("detected preset %q", imp.Preset)
	}
	want := map[string]string{"akun.xlsx": "account", "pelanggan.xlsx": "contact", "pemasok.xlsx": "contact", "barang.xlsx": "item",
		"aset-tetap.xlsx": "asset", "faktur-penjualan.xlsx": "sales_invoice", "penerimaan-penjualan.xlsx": "sales_payment",
		"faktur-pembelian.xlsx": "purchase_bill", "pembayaran-pembelian.xlsx": "purchase_payment"}
	for _, s := range imp.Sheets {
		if strings.HasPrefix(s.Sheet, "Penjelasan") || strings.HasPrefix(s.Sheet, "Description") {
			if s.Entity != "" {
				t.Fatalf("explanation sheet %s/%s mapped to %s", s.File, s.Sheet, s.Entity)
			}
			continue
		}
		if s.Entity != want[s.File] {
			t.Fatalf("%s/%s detected as %q, want %q", s.File, s.Sheet, s.Entity, want[s.File])
		}
	}

	var p preview
	c.Do("GET", c.B("/imports/"+imp.ID+"/preview"), nil, &p)
	for _, is := range p.Issues {
		if is.Level == "error" {
			t.Errorf("preview: %s %s: %s", is.Sheet, is.Cell, is.Message)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	sameTB(t, "preview", before, tb(t, c))
	if p.Summary.Entities["sales_invoice"].Created != 2 {
		t.Fatalf("preview summary %+v", p.Summary.Entities["sales_invoice"])
	}

	imp = commit(t, c, imp.ID)
	mustClean(t, c, imp)
	got := tb(t, c)
	expectTB(t, got, map[string]string{
		"110101": "52150000.00",  // 50 jt opening + 5 jt + 150 rb received - 3 jt paid
		"310101": "-40000000.00", // capital
		"3-9000": "-25200000.00", // 10 jt accounts + 5 jt AR - 3 jt AP + 1,2 jt stock + 12 jt asset
		"1-1200": "996000.00",    // SI-001: 800 rb items + 12% VAT + 100 rb freight
		"2-1300": "-96000.00",    // output VAT
		"110401": "1500000.00",   // 24 pcs opening + 12 bought - 6 sold, at 50 rb
		"210101": "-625000.00",   // PI-001: 600 rb + 25 rb freight (supplier's AP account)
		"410101": "-100000.00",
		"4-1000": "-450000.00", // goods
		"4-1001": "-500000.00", // services
		"5-1000": "300000.00",  // cost of the 6 pcs sold
		"610102": "25000.00",
		"1-2004": "24000000.00",
		"1-2104": "-12000000.00",
	})
	// The receivable account row's own opening amount is not posted: it comes
	// from the open invoice instead.
	if _, ok := got["110301"]; ok {
		t.Fatal("AR account opening was posted twice")
	}
	var parent string
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT p.code FROM accounts a JOIN accounts p ON p.id = a.parent_id WHERE a.business_id = $1 AND a.code = '610102'`, c.BusinessID).Scan(&parent)
	if parent != "610100" {
		t.Fatalf("parent of 610102 = %q", parent)
	}
	var npwp, txCode string
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT tax_id_number, sales_transaction_code FROM contacts WHERE business_id = $1 AND code = 'C.00001'`, c.BusinessID).Scan(&npwp, &txCode)
	if npwp != "0012345678901000" || txCode != "01" {
		t.Fatalf("tax identity %q %q", npwp, txCode)
	}
	var ref, due string
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT reference, due_date::text FROM sales_invoices WHERE business_id = $1 AND reference = 'SI-001'`, c.BusinessID).Scan(&ref, &due)
	if due != "2026-02-14" {
		t.Fatalf("SI-001 due %q (month-first dates)", due)
	}

	roundTrip(t, c, imp, before, beforeN, func() importView { return start(t, c, "preset_a", "2025-12-31", files...) })

	// After an undo the same files import again, reusing the masters the
	// undo had to archive.
	again := commit(t, c, start(t, c, "preset_a", "2025-12-31", files...).ID)
	mustClean(t, c, again)
	sameTB(t, "import after undo", got, tb(t, c))
}

// --- format B: one workbook, a sheet per stage, generic column names --------

func presetBFile(t *testing.T) []upload {
	return []upload{{"data-awal.xlsx", xlsx(t,
		sheet{"Daftar Akun", [][]any{
			{"Kode Akun", "Nama Akun", "Kategori Akun", "Saldo Awal"},
			{"1101", "Kas Kecil Contoh", "Kas & Bank", "2000000"},
			{"3101", "Modal Pemilik Contoh", "Ekuitas", "2000000"},
			{"4101", "Pendapatan Lain Contoh", "Pendapatan", ""},
			{"6101", "Beban Listrik Contoh", "Beban", ""},
		}},
		sheet{"Kontak", [][]any{
			{"Nama Tampilan", "Tipe Kontak", "Email", "NPWP", "Saldo Awal", "Tanggal Saldo Awal"},
			{"PT Pelanggan Satu Contoh", "Pelanggan", "satu@contoh.test", "", "1000000", "31/12/2025"},
			{"CV Pemasok Dua Contoh", "Pemasok", "", "", "", ""},
		}},
		sheet{"Produk", [][]any{
			{"Kode Produk", "Nama Produk", "Jenis Barang", "Satuan", "Harga Jual", "Harga Beli", "Stok Awal", "Harga Pokok Awal"},
			{"P-01", "Teh Contoh", "Barang Persediaan", "PCS", "20000", "8000", "10", "8000"},
			{"J-01", "Jasa Konsultasi Contoh", "Jasa", "", "1000000", "", "", ""},
		}},
		sheet{"Penjualan", [][]any{
			{"Nomor Faktur", "Tanggal Faktur", "Pelanggan", "Jatuh Tempo", "Kode Produk", "Kuantitas", "Harga Satuan", "Pajak (%)"},
			{"INV-B-1", "2026-01-10", "PT Pelanggan Satu Contoh", "2026-02-10", "P-01", "3", "20000", "0"},
			{"INV-B-1", "2026-01-10", "PT Pelanggan Satu Contoh", "2026-02-10", "J-01", "1", "1000000", "12"},
			{"INV-B-2", "2026-01-12", "PT Pelanggan Satu Contoh", "", "P-01", "2", "20000", ""},
		}},
		sheet{"Jurnal Umum", [][]any{
			{"Nomor Jurnal", "Tanggal", "Keterangan", "Akun", "Debit", "Kredit"},
			{"JU-1", "31/01/2026", "Bayar listrik", "6101", "300000", ""},
			{"JU-1", "31/01/2026", "Bayar listrik", "1101", "", "300000"},
		}},
	)}}
}

func TestPresetB(t *testing.T) {
	c := apitest.New(t)
	before, beforeN := tb(t, c), live(t, c)
	files := presetBFile(t)
	imp := start(t, c, "preset_b", "2025-12-31", files...)
	want := map[string]string{"Daftar Akun": "account", "Kontak": "contact", "Produk": "item", "Penjualan": "sales_invoice", "Jurnal Umum": "journal"}
	for _, s := range imp.Sheets {
		if s.Entity != want[s.Sheet] {
			t.Fatalf("sheet %s detected as %q, want %q (matched %v)", s.Sheet, s.Entity, want[s.Sheet], s.Matched)
		}
	}
	imp = commit(t, c, imp.ID)
	mustClean(t, c, imp)
	expectTB(t, tb(t, c), map[string]string{
		"1101":   "1700000.00",
		"3101":   "-2000000.00",
		"3-9000": "-1080000.00", // 1 jt receivable + 80 rb stock
		"1-1200": "2210000.00",  // 1 jt opening + 1.170.000 + 40 rb
		"2-1300": "-110000.00",  // 12% on the 11/12 other base
		"4-1000": "-100000.00",
		"4-1001": "-1000000.00",
		"1-1300": "40000.00",
		"5-1000": "40000.00",
		"6101":   "300000.00",
	})
	roundTrip(t, c, imp, before, beforeN, func() importView { return start(t, c, "preset_b", "2025-12-31", files...) })
}

// --- format C: CSV per list, references by name -----------------------------

func presetCFiles() []upload {
	return []upload{
		{"Chart_of_Accounts.csv", csvOf(
			"Account Name,Account Code,Description,Account Type,Parent Account",
			"Bank Operasional Contoh,1-1105,,Bank,",
			"Owner's Equity Contoh,3-1100,,Equity,",
			"Consulting Income,4-1100,,Income,",
			"Office Supplies,,Alat tulis,Expense,",
		)},
		{"Contacts.csv", csvOf(
			"Display Name,Company Name,EmailID,Phone,Contact Type,Billing Address,Payment Terms,Opening Balance",
			`Toko Contoh Tiga,Toko Contoh Tiga,tiga@contoh.test,0812000003,customer,"Jl. Tiga, No. 3",15,750000`,
			"Supplier Contoh Empat,,,,vendor,,,",
		)},
		{"Items.csv", csvOf(
			"Item Name,SKU,Rate,Purchase Rate,Item Type,Usage unit,Opening Stock,Opening Stock Value",
			"Kertas A4 Contoh,KRT-A4,55000,40000,Inventory,rim,5,200000",
			"Jasa Desain Contoh,,1500000,,Service,,,",
		)},
		{"Invoice.csv", csvOf(
			"Invoice Date,Invoice Number,Invoice Status,Customer Name,Due Date,Item Name,Quantity,Item Price,Item Tax %,Account",
			"2026-01-05,INV-000001,Sent,Toko Contoh Tiga,2026-01-20,Kertas A4 Contoh,2,55000,0,",
			"2026-01-05,INV-000001,Sent,Toko Contoh Tiga,2026-01-20,Jasa Desain Contoh,1,1500000,12,",
			"2026-01-05,INV-000001,Sent,Toko Contoh Tiga,2026-01-20,,1,250000,,Consulting Income",
			"2026-01-08,INV-000002,Void,Toko Contoh Tiga,2026-01-20,Kertas A4 Contoh,1,55000,0,",
		)},
		{"Customer_Payment.csv", csvOf(
			"Date,Payment Number,Customer Name,Deposit To,Payment Mode,Amount,Invoice Number,Amount Applied to Invoice",
			"2026-01-25,PMT-1,Toko Contoh Tiga,Bank Operasional Contoh,Bank Transfer,500000,INV-000001,500000",
		)},
		{"Journal.csv", csvOf(
			"Journal Date,Journal Number,Notes,Account,Debit,Credit",
			"2025-12-31,JRN-1,Setoran modal,Bank Operasional Contoh,10000000,",
			"2025-12-31,JRN-1,Setoran modal,Owner's Equity Contoh,,10000000",
			"2026-01-10,JRN-2,Beli ATK,Office Supplies,150000,",
			"2026-01-10,JRN-2,Beli ATK,Bank Operasional Contoh,,150000",
		)},
	}
}

func TestPresetC(t *testing.T) {
	c := apitest.New(t)
	before, beforeN := tb(t, c), live(t, c)
	files := presetCFiles()
	imp := start(t, c, "", "2025-12-31", files...)
	if imp.Preset != "preset_c" {
		t.Fatalf("detected preset %q", imp.Preset)
	}
	imp = commit(t, c, imp.ID)
	mustClean(t, c, imp)
	if s := imp.Summary.Entities["sales_invoice"]; s.Created != 1 || s.Skipped != 1 {
		t.Fatalf("void invoice should be skipped: %+v", s)
	}
	expectTB(t, tb(t, c), map[string]string{
		"1-1105":          "10350000.00",
		"3-1100":          "-10000000.00",
		"OFFICE-SUPPLIES": "150000.00",
		"3-9000":          "-950000.00", // 750 rb receivable + 200 rb stock
		"1-1200":          "2275000.00", // 750 rb + 2.025.000 - 500 rb
		"2-1300":          "-165000.00", // 12% on the 11/12 other base
		"4-1000":          "-110000.00",
		"4-1001":          "-1500000.00",
		"4-1100":          "-250000.00",
		"1-1300":          "120000.00",
		"5-1000":          "80000.00",
	})
	roundTrip(t, c, imp, before, beforeN, func() importView { return start(t, c, "preset_c", "2025-12-31", files...) })
}

// --- preview, mapping and undo guards ---------------------------------------

func TestPreviewReportsCells(t *testing.T) {
	c := apitest.New(t)
	imp := start(t, c, "preset_c", "2025-12-31",
		upload{"Contacts.csv", csvOf("Display Name,Contact Type", "Toko Contoh Lima,customer")},
		upload{"Invoice.csv", csvOf(
			"Invoice Date,Invoice Number,Customer Name,Item Name,Quantity,Item Price,Account",
			"2026-13-45,INV-1,Toko Contoh Lima,,1,100000,4-1000",
			"2026-01-05,INV-2,Pelanggan Tidak Ada,,1,100000,4-1000",
			"2026-01-05,INV-3,Toko Contoh Lima,,abc,100000,4-1000",
			"2026-01-05,INV-4,Toko Contoh Lima,,1,100000,Akun Tidak Ada",
		)})
	var p preview
	c.Do("GET", c.B("/imports/"+imp.ID+"/preview"), nil, &p)
	cells := map[string]string{}
	for _, is := range p.Issues {
		if is.Level == "error" {
			cells[is.Cell] = is.Code
		}
	}
	want := map[string]string{"A2": "invalid_date", "C3": "contact_not_found", "E4": "invalid_number", "G5": "account_not_found"}
	for cell, code := range want {
		if cells[cell] != code {
			t.Errorf("cell %s: got %q, want %q (all: %v)", cell, cells[cell], code, cells)
		}
	}
	if p.Summary.Entities["contact"].Created != 1 || p.Summary.Errors != 4 {
		t.Fatalf("summary: %d contacts, %d errors: %+v", p.Summary.Entities["contact"].Created, p.Summary.Errors, p.Issues)
	}
	// The preview wrote nothing.
	if n := live(t, c); n.contacts != 0 {
		t.Fatalf("preview left %d contacts", n.contacts)
	}

	// Row-type sheets: a line before any HEADER row is reported at its row
	// and blocks the commit until the user accepts skipping it.
	bad := xlsx(t, sheet{"Template", [][]any{
		{"HEADER", "Kas/Bank", "Pembayaran ke", "Tanggal Bayar", "Total Pembayaran"},
		{"INVOICE", "No. Faktur", "Bayar"},
		{"INVOICE", "PI-9", "1000"},
	}})
	imp2 := start(t, c, "preset_a", "", upload{"pembayaran.xlsx", bad})
	c.Do("GET", c.B("/imports/"+imp2.ID+"/preview"), nil, &p)
	if len(p.Issues) == 0 || p.Issues[0].Cell != "A3" || p.Issues[0].Code != "line_without_header" {
		t.Fatalf("row-type issues %+v", p.Issues)
	}
	if st, body := c.Raw("POST", c.B("/imports/"+imp2.ID+"/commit"), nil); st != 409 || !strings.Contains(string(body), "file_has_errors") {
		t.Fatalf("commit with unreadable rows: %d %s", st, body)
	}
}

func TestManualMapping(t *testing.T) {
	c := apitest.New(t)
	// Headers no preset knows: the user maps the sheet and its columns.
	imp := start(t, c, "generic", "2025-12-31", upload{"pelanggan-lama.csv", csvOf(
		"Nama Pelanggan;Kode Lama;Piutang Awal",
		"Warung Contoh Enam;OLD-6;125.000,00",
	)})
	if imp.Sheets[0].Entity != "" {
		t.Fatalf("unexpected detection %+v", imp.Sheets[0])
	}
	// An unplaced sheet still offers its column titles for the mapping screen.
	if h := imp.Sheets[0].Headers; len(h) != 3 || h[0] != "Nama Pelanggan" || imp.Sheets[0].Rows != 1 {
		t.Fatalf("guessed headers %+v", imp.Sheets[0])
	}
	a := imp.Sheets[0]
	a.Entity = "contact"
	a.Columns = map[string]string{"name": "Nama Pelanggan", "code": "B", "opening_balance": "Piutang Awal"}
	var mapped importView
	c.Do("PUT", c.B("/imports/"+imp.ID+"/mapping"), map[string]any{"sheets": []imports.Assignment{a}}, &mapped)
	if mapped.Sheets[0].Matched["code"] != "B" || mapped.Sheets[0].Rows != 1 {
		t.Fatalf("mapping %+v", mapped.Sheets[0])
	}
	imp = commit(t, c, imp.ID)
	mustClean(t, c, imp)
	var code string
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT code FROM contacts WHERE business_id = $1 AND name = 'Warung Contoh Enam'`, c.BusinessID).Scan(&code)
	if code != "OLD-6" {
		t.Fatalf("contact code %q", code)
	}
	if got := tb(t, c)["1-1200"]; got != "125000.00" {
		t.Fatalf("opening receivable %q", got)
	}
}

func TestUndoRefusedAfterChange(t *testing.T) {
	c := apitest.New(t)
	imp := commit(t, c, start(t, c, "preset_c", "", upload{"Contacts.csv", csvOf("Display Name,Contact Type", "Toko Contoh Tujuh,customer")}).ID)
	var id string
	_ = c.Deps.Pool.QueryRow(context.Background(), `SELECT id::text FROM contacts WHERE business_id = $1 AND name = 'Toko Contoh Tujuh'`, c.BusinessID).Scan(&id)
	c.Do("PUT", c.B("/contacts/"+id), map[string]any{"name": "Toko Contoh Tujuh Baru", "is_customer": true}, nil)
	st, body := c.Raw("POST", c.B("/imports/"+imp.ID+"/undo"), nil)
	if st != 409 || !strings.Contains(string(body), "changed_since_import") {
		t.Fatalf("undo after a change: %d %s", st, body)
	}
}

func TestDateRange(t *testing.T) {
	c := apitest.New(t)
	files := presetCFiles()
	imp := start(t, c, "preset_c", "2025-12-31", files...)
	var out importView
	st, body := c.Raw("POST", c.B("/imports/"+imp.ID+"/commit"), map[string]any{"options": map[string]any{"opening_date": "2025-12-31", "from": "2026-01-01", "to": "2026-01-09"}})
	if st != 200 {
		t.Fatalf("commit: %d %s", st, body)
	}
	_ = json.Unmarshal(body, &out)
	// JRN-1 (31 Dec), JRN-2 (10 Jan) and PMT-1 (25 Jan) fall outside.
	if s := out.Summary.Entities["journal"]; s.Created != 0 || s.Skipped != 2 {
		t.Fatalf("journals %+v", s)
	}
	if s := out.Summary.Entities["sales_payment"]; s.Created != 0 || s.Skipped != 1 {
		t.Fatalf("payments %+v", s)
	}
	if s := out.Summary.Entities["sales_invoice"]; s.Created != 1 {
		t.Fatalf("invoices %+v", s)
	}
}
