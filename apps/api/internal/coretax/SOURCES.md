# Sources for package coretax

Retrieved 2026-12-18. pajak.go.id moved to a new site in 2026 and its old
`/sites/default/files/...` links now return 404, so the DJP files below were
fetched from the Internet Archive's copies of those exact DJP URLs (the
archived bytes are DJP's own files; the snapshot timestamp is given).

## Official DJP resources used

| What | DJP URL | Copy used | Used for |
| --- | --- | --- | --- |
| Coretax "Template XML dan Converter Excel ke XML" page | https://www.pajak.go.id/id/reformdjp/coretax/template-xml-dan-converter-excel-ke-xml | web.archive.org snapshots 20241225051039, 20250521013053, 20260402040218 | List of every published template; confirms there is no Faktur Pajak Masukan import template (only Retur Faktur PM and Dokumen Lain Masukan). |
| Sample Faktur PK Template v.1.4 (XML, Feb 2025) | https://pajak.go.id/sites/default/files/2025-03/Sample%20Faktur%20PK%20Template%20v.1.4.xml.zip | snapshot 20250527124116; vendored as `testdata/djp_sample_faktur_pk_v1.4.xml` | Element names, nesting and order of TaxInvoiceBulk, including `CustomDocMonthYear` (new in v1.4) and DJP's spelling `BuyerAdress`. A test asserts our output has the same structure. |
| Faktur Keluaran.xml + "Referensi Pengisian XML untuk Faktur Keluaran" workbook (Nov 2024) | https://pajak.go.id/sites/default/files/2024-11/Faktur%20Keluaran.xml_0.zip | snapshot 20250121065812 | Field guide per tag (16-digit TIN, NITKU = NPWP + 6 digits, BuyerTin `0000000000000000` when the buyer has no NPWP, Qty max 2 decimals, TotalDiscount max 2 decimals, TaxBase = Price × Qty − TotalDiscount, OtherTaxBase ≤ TaxBase, VAT = OtherTaxBase × VATRate, STLG = OtherTaxBase × STLGRate, AddInfo only for 07/08, FacilityStamp number matches AddInfo, CustomDoc only for certain AddInfo numbers); TrxCode list; AddInfo (TD.005nn) and FacilityStamp (TD.011nn) lists; country codes (IDN = Indonesia); unit codes UM.0001-UM.0033 (`units.go`); the 1,967 goods/services codes (`goodsservices_gen.go`). Its worked example writes `BuyerCountry` IDN. |
| BPPU Excel to XML v.3 converter (Sept 2025) | https://pajak.go.id/sites/default/files/2025-09/BPPU%20Excel%20to%20XML%20v.3.xlsx | snapshot 20250906165854 | The XSD embedded in its Excel XML map (`xl/xmlMaps.xml`, schema "BPU"), vendored verbatim as `testdata/BpuBulk.xsd`; field guide sheet "BPPU" (columns ↔ tags, required fields, rate must match the object code unless a facility is used, withholding date not before the period, Direct payment needs SP2D); REF sheet: 198 object codes with rates (`objectcodes_gen.go`), facility codes, payment options and reference document codes. |
| Mekanisme Upload Faktur via XML (PDF, Jan 2025) | https://www.pajak.go.id/sites/default/files/2025-01/Mekanisme%20Upload%20Faktur%20via%20XML.pdf | snapshot 20260421094347 | Import workflow: Impor Data → XML Monitoring (VALIDATING DATA / VALIDATING FAILED / CREATING INVOICE / CREATING INVOICE FINISHED) → select drafts → upload and sign with passphrase. |

The generated files were produced from those workbooks with a one-off script
(cell values copied as-is, whitespace collapsed). Regenerate if DJP updates
the lists.

## Secondary sources (not DJP)

- DDTCNews, 24 Sept 2025, "Perhatian, ada update template Excel faktur pajak
  keluaran": template v1.6 adds unit codes UM.0034 Meter Kubik, UM.0035
  Sentimeter Persegi, UM.0036 Drum, UM.0037 Karton, UM.0038 Kwh, UM.0039
  Roll; converter stays at v1.5.
  https://news.ddtc.co.id/berita/nasional/1813944/perhatian-ada-update-template-excel-faktur-pajak-keluaran
- DDTCNews, 26 Jan 2026, template v1.6.1 adds AddInfo TD.00531 / stamp
  TD.01131 (PPN DTP, PMK 90/2025).
  https://news.ddtc.co.id/berita/nasional/1816871/perhatian-djp-kembali-update-template-xml-faktur-keluaran
- Tax press coverage of the Coretax import (web search, 2026-12-18): at most
  1,000 invoices per XML file (`MaxInvoicesPerFile`).
- BuyerDocument values "National ID" and "Other ID": DJP's 2024 field guide
  words the options "TIN, NIK, Passport, Other", but the values DJP's
  converter template writes (v1.5/v1.6 REF sheet, which could not be
  downloaded) are reported by several independent open-source
  implementations as `TIN`, `National ID`, `Passport`, `Other ID`. Notulen
  uses the latter.

## Not obtained

- **The official TaxInvoice.xsd.** DJP's samples reference it, but it is not
  published on its own, and the converter zips that may contain it
  (`ConverterEfakturCoretax_v1.5.zip`, `ConverterEfakturCoretax__v1.6.zip`)
  were not archived. `testdata/TaxInvoice.notulen.xsd` is a schema Notulen
  wrote from the v1.4 sample and the field guide; it is labelled as not
  official, and DJP's own sample validates against it.
- The v1.6 / v1.6.1 Excel template (sheets Faktur, DetailFaktur, Ref,
  Keterangan), so no XLSX export in the converter's column layout yet.
- The official `bppu.zip` sample XML (not archived). Element order comes from
  the converter's embedded XSD instead.

## Known uncertainties

1. **Reference document codes (BpuBulk/Document).** The XSD embedded in the
   BPPU v.3 converter still lists an older set with typos (`Announchment`,
   `DeedofEngangement`, `DeedofGeneralMeetingStakeholder`, `BankAccountNumber`)
   while the converter's REF sheet offers `Announcement`, `DeedOfEngagement`,
   `DeedOfGeneral`, `CurrentAccount`, `Decree`, `Other`, `OtherFacilityDoc`,
   `TaxRegulationDoc`, `TradeConfirmation`. The map has export validation
   off, so the REF values are what the converter produces; Notulen follows
   them. `CommercialInvoice`, `Contract`, `PaymentProof`, `StatementLetter`,
   `TaxInvoice` are in both.
2. **SP2DNumber** is written as `<SP2DNumber xsi:nil="true"></SP2DNumber>`
   when empty (it is nillable in the XSD; Excel writes nillable empty cells
   that way).
3. **Code 04 VAT.** internal/tax computes PPN on the exact DPP nilai lain
   (Rp1.000.000 → 110.000), while DJP's guide says VAT = OtherTaxBase ×
   VATRate (916.666 × 12% = 109.999,92). Validation accepts up to 1 rupiah
   difference either way; whether Coretax flags the 1-rupiah case is
   untested.
4. **PPnBM base under code 04**: DJP's guide uses OtherTaxBase, internal/tax
   uses the DPP. Both are accepted.
5. **Code 04 ratio**: validation enforces OtherTaxBase = floor(TaxBase ×
   11/12) only when VATRate is 12 (PMK 131/2024). Other code 04/05 bases are
   only checked to be ≤ TaxBase.
6. **Goods/services and object code lists** are snapshots (Nov 2024 and Sept
   2025). An unknown code is a validation error; regenerate when DJP adds
   codes (PER-12/PJ/2026 may have added object codes).
7. **PPh 26** (non-residents) is imported as BpnrBulk (separate "BPNR Excel
   to XML" converter), not BpuBulk; not implemented here.
8. **Faktur Pajak Masukan** cannot be imported: Coretax pre-populates input
   VAT from sellers' invoices (no such template exists on DJP's list).
