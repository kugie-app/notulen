// Package coretax writes the XML files that DJP Coretax accepts for bulk
// import, and checks them first. It is pure: no database, no HTTP. Callers
// (sales, purchases, expenses, the VAT worksheet) map their documents to the
// plain input types here.
//
// # What Coretax accepts
//
// Coretax (coretaxdjp.pajak.go.id) replaced the CSV imports of e-Faktur
// Desktop and e-Bupot with XML. DJP publishes sample XML files and Excel
// converter workbooks, not a full schema for every file; SOURCES.md lists
// exactly what was used and how sure each part is. This package covers:
//
//   - Faktur Pajak Keluaran (output VAT invoices): root TaxInvoiceBulk,
//     written by TaxInvoicesXML. Imported in Coretax under e-Faktur >
//     Pajak Keluaran > Impor Data. At most MaxInvoicesPerFile per file.
//   - Bukti Potong Unifikasi (BPPU: PPh 4(2), 15, 22, 23 withheld from
//     residents): root BpuBulk, written by WithholdingsXML. Imported under
//     e-Bupot > BPPU > Impor Data. PPh 26 (non-residents) is a different
//     file (BpnrBulk) that this package does not write yet.
//
// Input VAT (Faktur Pajak Masukan) is not imported: Coretax fills the
// buyer's input VAT list from the sellers' approved invoices, and the buyer
// only credits them. Notulen reconciles its bills against that list instead.
//
// # Workflow
//
//  1. The user exports an XML file from Notulen (output VAT invoices for a
//     period, or withholding slips).
//  2. In Coretax they import it, watch "XML Monitoring" until it reads
//     CREATING INVOICE FINISHED (or fix the rows VALIDATING FAILED shows),
//     then select the drafts and upload/sign them with their passphrase.
//  3. Coretax assigns the tax invoice number (NSFP) or slip number on
//     approval. Notulen does not talk to Coretax.
//  4. The user records that number back on the Notulen document. RefDesc
//     carries Notulen's own invoice number so the two can be matched.
//
// # Numbers
//
// Amounts are written as plain decimals: '.' as the decimal separator, no
// thousands separators, no exponent, trailing zeros dropped ("15000",
// "2.5"). Tax bases, VAT and PPnBM must be whole rupiah: internal/tax
// truncates them that way, and the line helpers here take its results
// as-is (see LineFromCalc). Price, quantity and discount allow 2 decimals.
// Dates are YYYY-MM-DD.
//
// # Validation
//
// TaxInvoicesXML and WithholdingsXML validate first and return a
// *ValidationError listing every field error (path like
// "invoices.2.lines.0.unit", code like "invalid_unit"), so a user can fix
// a whole file in one pass instead of round-tripping through Coretax.
package coretax
