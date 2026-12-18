package email

// Customer-facing sales emails (PRO-2000). Data: Business, Customer, Number,
// Amount (formatted total or amount paid), Balance, DueDate (formatted), URL
// (public invoice link, may be empty), Message (optional note from the
// sender), and for receipts PaymentNumber and PaidDate.
func init() {
	Templates["invoice"] = map[string]Template{
		"id": {
			Subject: "Faktur {{.Number}} dari {{.Business}}",
			Body: `<p>Halo {{.Customer}},</p>{{if .Message}}<p>{{.Message}}</p>{{end}}<p>Berikut faktur <b>{{.Number}}</b> sebesar <b>{{.Amount}}</b>, jatuh tempo {{.DueDate}}.</p>` +
				`{{if .URL}}{{button .URL "Lihat dan bayar faktur"}}{{end}}<p class="dim">Terima kasih,<br>{{.Business}}</p>`,
			Text: "Halo {{.Customer}},\n\n{{if .Message}}{{.Message}}\n\n{{end}}Faktur {{.Number}} sebesar {{.Amount}}, jatuh tempo {{.DueDate}}.\n{{if .URL}}Lihat faktur: {{.URL}}\n{{end}}\nTerima kasih,\n{{.Business}}",
		},
		"en": {
			Subject: "Invoice {{.Number}} from {{.Business}}",
			Body: `<p>Hi {{.Customer}},</p>{{if .Message}}<p>{{.Message}}</p>{{end}}<p>Here is invoice <b>{{.Number}}</b> for <b>{{.Amount}}</b>, due {{.DueDate}}.</p>` +
				`{{if .URL}}{{button .URL "View and pay invoice"}}{{end}}<p class="dim">Thank you,<br>{{.Business}}</p>`,
			Text: "Hi {{.Customer}},\n\n{{if .Message}}{{.Message}}\n\n{{end}}Invoice {{.Number}} for {{.Amount}}, due {{.DueDate}}.\n{{if .URL}}View invoice: {{.URL}}\n{{end}}\nThank you,\n{{.Business}}",
		},
	}
	Templates["payment_reminder"] = map[string]Template{
		"id": {
			Subject: "Pengingat: faktur {{.Number}} jatuh tempo {{.DueDate}}",
			Body: `<p>Halo {{.Customer}},</p>{{if .Message}}<p>{{.Message}}</p>{{end}}<p>Kami mengingatkan faktur <b>{{.Number}}</b> dengan sisa tagihan <b>{{.Balance}}</b>, jatuh tempo {{.DueDate}}.</p>` +
				`{{if .URL}}{{button .URL "Lihat faktur"}}{{end}}<p class="dim">Abaikan email ini jika Anda sudah membayar. Terima kasih,<br>{{.Business}}</p>`,
			Text: "Halo {{.Customer}},\n\n{{if .Message}}{{.Message}}\n\n{{end}}Faktur {{.Number}} dengan sisa tagihan {{.Balance}} jatuh tempo {{.DueDate}}.\n{{if .URL}}Lihat faktur: {{.URL}}\n{{end}}\nAbaikan email ini jika Anda sudah membayar.\n{{.Business}}",
		},
		"en": {
			Subject: "Reminder: invoice {{.Number}} due {{.DueDate}}",
			Body: `<p>Hi {{.Customer}},</p>{{if .Message}}<p>{{.Message}}</p>{{end}}<p>This is a reminder that invoice <b>{{.Number}}</b> has <b>{{.Balance}}</b> outstanding, due {{.DueDate}}.</p>` +
				`{{if .URL}}{{button .URL "View invoice"}}{{end}}<p class="dim">Please ignore this email if you have already paid. Thank you,<br>{{.Business}}</p>`,
			Text: "Hi {{.Customer}},\n\n{{if .Message}}{{.Message}}\n\n{{end}}Invoice {{.Number}} has {{.Balance}} outstanding, due {{.DueDate}}.\n{{if .URL}}View invoice: {{.URL}}\n{{end}}\nPlease ignore this email if you have already paid.\n{{.Business}}",
		},
	}
	Templates["payment_receipt"] = map[string]Template{
		"id": {
			Subject: "Pembayaran {{.Number}} diterima",
			Body:    `<p>Halo {{.Customer}},</p><p>Pembayaran sebesar <b>{{.Amount}}</b> pada {{.PaidDate}} untuk <b>{{.Number}}</b> sudah kami terima (bukti {{.PaymentNumber}}).</p><p class="dim">Terima kasih,<br>{{.Business}}</p>`,
			Text:    "Halo {{.Customer}},\n\nPembayaran sebesar {{.Amount}} pada {{.PaidDate}} untuk {{.Number}} sudah kami terima (bukti {{.PaymentNumber}}).\n\nTerima kasih,\n{{.Business}}",
		},
		"en": {
			Subject: "Payment for {{.Number}} received",
			Body:    `<p>Hi {{.Customer}},</p><p>We have received your payment of <b>{{.Amount}}</b> on {{.PaidDate}} for <b>{{.Number}}</b> (receipt {{.PaymentNumber}}).</p><p class="dim">Thank you,<br>{{.Business}}</p>`,
			Text:    "Hi {{.Customer}},\n\nWe have received your payment of {{.Amount}} on {{.PaidDate}} for {{.Number}} (receipt {{.PaymentNumber}}).\n\nThank you,\n{{.Business}}",
		},
	}
}
