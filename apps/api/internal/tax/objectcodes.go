package tax

// ObjectCode is a DJP income tax object code (Kode Objek Pajak, KOP) used on
// withholding slips (bukti potong) in e-Bupot Unifikasi / Coretax.
//
// Source: the KOP table in Lampiran huruf B of PER-11/PJ/2025 (Coretax
// reporting, 22 May 2025; art. 18(6)), as amended by PER-12/PJ/2026, which
// keeps the numbering of the earlier PER-24/PJ/2021 Lampiran B. Rates are the
// statutory rates for payees with an NPWP (PPh 23 is 100% higher without
// one, UU PPh art. 23(1a)); PPh 26 may be reduced by a tax treaty.
// Descriptions are Notulen's own short wording. This is a subset of common
// codes; PPh 21 codes (PER-11 Lampiran A) are not included.
type ObjectCode struct {
	Code string `json:"code"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	Rate string `json:"rate"` // statutory percent
	// SelfDeposit means the payee deposits the tax itself rather than the
	// payer withholding it.
	SelfDeposit bool `json:"self_deposit,omitempty"`
}

// Object codes used by the seeded taxes.
const (
	ObjectCodeJasaKonsultan     = "24-104-03"
	ObjectCodeJasaTeknik        = "24-104-01"
	ObjectCodeJasaManajemen     = "24-104-02"
	ObjectCodeJasaSoftware      = "24-104-24"
	ObjectCodeSewaHarta         = "24-100-02"
	ObjectCodeRoyalti           = "24-103-01"
	ObjectCodeSewaTanahBangunan = "28-403-02"
	ObjectCodeUMKM              = "28-423-01"
	ObjectCodePPh22BUMN         = "22-900-01"
)

// ObjectCodes is the static list served by GET /tax/pph-object-codes.
var ObjectCodes = []ObjectCode{
	// PPh 23
	{"24-101-01", KindPPH23, "Dividen", "15", false},
	{"24-102-01", KindPPH23, "Bunga, selain yang dikenai PPh Pasal 4 ayat (2)", "15", false},
	{"24-103-01", KindPPH23, "Royalti", "15", false},
	{"24-100-01", KindPPH23, "Hadiah, penghargaan dan bonus selain yang dipotong PPh Pasal 21", "15", false},
	{"24-100-02", KindPPH23, "Sewa dan penggunaan harta selain tanah dan/atau bangunan", "2", false},
	{"24-104-01", KindPPH23, "Jasa teknik", "2", false},
	{"24-104-02", KindPPH23, "Jasa manajemen", "2", false},
	{"24-104-03", KindPPH23, "Jasa konsultan", "2", false},
	{"24-104-06", KindPPH23, "Jasa akuntansi, pembukuan dan atestasi laporan keuangan", "2", false},
	{"24-104-07", KindPPH23, "Jasa hukum", "2", false},
	{"24-104-10", KindPPH23, "Jasa perancang (desain)", "2", false},
	{"24-104-17", KindPPH23, "Jasa penyediaan tenaga kerja dan/atau tenaga ahli (outsourcing)", "2", false},
	{"24-104-18", KindPPH23, "Jasa perantara dan/atau keagenan", "2", false},
	{"24-104-23", KindPPH23, "Jasa pembuatan sarana promosi", "2", false},
	{"24-104-24", KindPPH23, "Jasa perangkat lunak, perangkat keras dan sistem komputer, termasuk perawatannya", "2", false},
	{"24-104-25", KindPPH23, "Jasa pembuatan dan/atau pengelolaan situs web", "2", false},
	{"24-104-26", KindPPH23, "Jasa internet termasuk sambungannya", "2", false},
	{"24-104-27", KindPPH23, "Jasa penyimpanan, pengolahan dan/atau penyaluran data (hosting)", "2", false},
	{"24-104-28", KindPPH23, "Jasa instalasi mesin, listrik, AC dan sejenisnya (bukan konstruksi)", "2", false},
	{"24-104-29", KindPPH23, "Jasa perawatan atau perbaikan mesin, peralatan dan bangunan (bukan konstruksi)", "2", false},
	{"24-104-30", KindPPH23, "Jasa perawatan kendaraan dan/atau alat transportasi", "2", false},
	{"24-104-31", KindPPH23, "Jasa maklon", "2", false},
	{"24-104-32", KindPPH23, "Jasa penyelidikan dan keamanan", "2", false},
	{"24-104-33", KindPPH23, "Jasa penyelenggara kegiatan (event organizer)", "2", false},
	{"24-104-34", KindPPH23, "Jasa penyediaan tempat dan/atau waktu di media (periklanan)", "2", false},
	{"24-104-36", KindPPH23, "Jasa kebersihan (cleaning service)", "2", false},
	{"24-104-39", KindPPH23, "Jasa katering atau tata boga", "2", false},
	{"24-104-40", KindPPH23, "Jasa freight forwarding", "2", false},
	{"24-104-41", KindPPH23, "Jasa logistik", "2", false},
	{"24-104-56", KindPPH23, "Jasa pengangkutan atau ekspedisi selain yang dikenai PPh Pasal 15", "2", false},
	{"24-104-60", KindPPH23, "Jasa pelatihan dan/atau kursus", "2", false},
	// PPh 4(2)
	{"28-403-02", KindPPH4_2, "Persewaan tanah dan/atau bangunan", "10", false},
	{"28-423-01", KindPPH4_2, "Penghasilan dari usaha WP UMKM dengan surat keterangan (PP 55/2022)", "0.5", false},
	{"28-404-01", KindPPH4_2, "Bunga deposito dan tabungan dalam negeri", "20", false},
	{"28-405-01", KindPPH4_2, "Hadiah undian", "25", false},
	{"28-402-01", KindPPH4_2, "Pengalihan hak atas tanah dan/atau bangunan", "2.5", true},
	{"28-409-22", KindPPH4_2, "Pekerjaan konstruksi, kualifikasi usaha kecil atau sertifikat kompetensi perorangan", "1.75", false},
	{"28-409-23", KindPPH4_2, "Pekerjaan konstruksi tanpa sertifikat badan usaha atau kompetensi kerja", "4", false},
	{"28-409-24", KindPPH4_2, "Pekerjaan konstruksi, sertifikat selain kualifikasi kecil atau perorangan", "2.65", false},
	{"28-409-25", KindPPH4_2, "Pekerjaan konstruksi terintegrasi dengan sertifikat badan usaha", "2.65", false},
	{"28-409-26", KindPPH4_2, "Pekerjaan konstruksi terintegrasi tanpa sertifikat badan usaha", "4", false},
	{"28-409-27", KindPPH4_2, "Konsultansi konstruksi dengan sertifikat", "3.5", false},
	{"28-409-28", KindPPH4_2, "Konsultansi konstruksi tanpa sertifikat", "6", false},
	// PPh 22
	{"22-900-01", KindPPH22, "Pembelian barang oleh BUMN atau badan usaha tertentu", "1.5", false},
	{"23-100-04", KindPPH22, "Impor oleh importir dengan API", "2.5", false},
	{"23-100-05", KindPPH22, "Impor oleh importir tanpa API", "7.5", false},
	{"23-100-01", KindPPH22, "Impor barang tertentu dengan tarif 10%", "10", false},
	// PPh 15
	{"28-410-02", KindPPH15, "Imbalan kepada perusahaan pelayaran dalam negeri", "1.2", false},
	{"29-101-01", KindPPH15, "Carter pesawat kepada perusahaan penerbangan dalam negeri", "1.8", false},
	// PPh 26
	{"27-104-01", KindPPH26, "Imbalan jasa kepada wajib pajak luar negeri", "20", false},
}

// ObjectCodeByCode looks up a code.
func ObjectCodeByCode(code string) (ObjectCode, bool) {
	for _, c := range ObjectCodes {
		if c.Code == code {
			return c, true
		}
	}
	return ObjectCode{}, false
}
