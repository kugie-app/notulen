package coretax

import (
	"sort"
	"strings"
)

// Unit is a DJP unit-of-measure code for GoodService/Unit.
type Unit struct {
	Code string `json:"code"`
	Name string `json:"name"` // DJP's Indonesian name
}

// Common unit codes.
const (
	UnitMetricTon = "UM.0001"
	UnitKilogram  = "UM.0003"
	UnitLiter     = "UM.0007"
	UnitMeter     = "UM.0013"
	UnitUnit      = "UM.0018"
	UnitSet       = "UM.0019"
	UnitSheet     = "UM.0020"
	UnitPiece     = "UM.0021"
	UnitBox       = "UM.0022"
	UnitYear      = "UM.0023"
	UnitMonth     = "UM.0024"
	UnitDay       = "UM.0026"
	UnitHour      = "UM.0027"
	UnitActivity  = "UM.0030"
	UnitOther     = "UM.0033"
)

// Units lists the unit codes Coretax accepts. UM.0001-UM.0033 come from
// DJP's "Referensi Pengisian XML untuk Faktur Keluaran" workbook (sheet
// "Unit Ref", November 2024). UM.0034-UM.0039 were added in DJP's v1.6
// Excel template (September 2025); that template could not be downloaded
// for this package, so those six are taken from press coverage of it. See
// SOURCES.md.
var Units = []Unit{
	{"UM.0001", "Metrik Ton"},
	{"UM.0002", "Wet Ton"},
	{"UM.0003", "Kilogram"},
	{"UM.0004", "Gram"},
	{"UM.0005", "Karat"},
	{"UM.0006", "Kiloliter"},
	{"UM.0007", "Liter"},
	{"UM.0008", "Barrel"},
	{"UM.0009", "MMBTU"},
	{"UM.0010", "Ampere"},
	{"UM.0011", "Sentimeter Kubik"},
	{"UM.0012", "Meter Persegi"},
	{"UM.0013", "Meter"},
	{"UM.0014", "Inches"},
	{"UM.0015", "Sentimeter"},
	{"UM.0016", "Yard"},
	{"UM.0017", "Lusin"},
	{"UM.0018", "Unit"},
	{"UM.0019", "Set"},
	{"UM.0020", "Lembar"},
	{"UM.0021", "Piece"},
	{"UM.0022", "Boks"},
	{"UM.0023", "Tahun"},
	{"UM.0024", "Bulan"},
	{"UM.0025", "Minggu"},
	{"UM.0026", "Hari"},
	{"UM.0027", "Jam"},
	{"UM.0028", "Menit"},
	{"UM.0029", "Persen"},
	{"UM.0030", "Kegiatan"},
	{"UM.0031", "Laporan"},
	{"UM.0032", "Bahan"},
	{"UM.0033", "Lainnya"},
	{"UM.0034", "Meter Kubik"},
	{"UM.0035", "Sentimeter Persegi"},
	{"UM.0036", "Drum"},
	{"UM.0037", "Karton"},
	{"UM.0038", "Kwh"},
	{"UM.0039", "Roll"},
}

var unitByCode = func() map[string]Unit {
	m := make(map[string]Unit, len(Units))
	for _, u := range Units {
		m[u.Code] = u
	}
	return m
}()

// UnitByCode looks a unit code up.
func UnitByCode(code string) (Unit, bool) {
	u, ok := unitByCode[code]
	return u, ok
}

// GoodsServiceCode returns DJP's description of a 6-digit goods (kind A) or
// services (kind B) code, from the "BrgJasa Ref" list. "000000" is the
// generic code for either kind.
func GoodsServiceCode(kind ItemKind, code string) (string, bool) {
	d, ok := goodsServiceCodes[kind][code]
	return d, ok
}

// CodeRef is one DJP goods or service reference code.
type CodeRef struct {
	Kind        ItemKind `json:"kind"`
	Code        string   `json:"code"`
	Description string   `json:"description"`
}

// SearchGoodsServiceCodes returns up to limit codes of kind whose code starts
// with q or whose description contains q (case-insensitive), sorted by code.
func SearchGoodsServiceCodes(kind ItemKind, q string, limit int) []CodeRef {
	q = strings.ToLower(strings.TrimSpace(q))
	out := []CodeRef{}
	for code, desc := range goodsServiceCodes[kind] {
		if q == "" || strings.HasPrefix(code, q) || strings.Contains(strings.ToLower(desc), q) {
			out = append(out, CodeRef{Kind: kind, Code: code, Description: desc})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
