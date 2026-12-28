package email

// The copy of a document made with a free tool on the marketing site. Anyone
// can type anyone's address there, so nothing the visitor typed may appear in
// the subject or body. Data: Document (our own name for the document), URL
// (sign-up) and UnsubscribeURL.
func init() {
	Templates["tool_document"] = map[string]Template{
		"id": {
			Subject: "Salinan {{.Document}} dari alat gratis Notulen",
			Body: `<p>Halo,</p><p>Salinan {{.Document}} Anda terlampir di email ini.</p>` +
				`<p>Dokumen ini dibuat dengan alat gratis di notulen.id oleh seseorang yang memasukkan alamat email ini. Notulen tidak menerbitkan dokumen ini dan bukan pihak di dalamnya. Abaikan email ini jika bukan Anda yang membuatnya.</p>` +
				`<p>Ingin dokumen, pembayaran, dan pembukuan tercatat di satu tempat? Notulen gratis untuk dicoba.</p>{{button .URL "Lanjut di Notulen, gratis"}}` +
				`<p class="dim">Tidak ingin menerima kabar dari Notulen? <a href="{{.UnsubscribeURL}}">Berhenti berlangganan</a>.</p>`,
			Text: "Halo,\n\nSalinan {{.Document}} Anda terlampir di email ini.\n\n" +
				"Dokumen ini dibuat dengan alat gratis di notulen.id oleh seseorang yang memasukkan alamat email ini. Notulen tidak menerbitkan dokumen ini dan bukan pihak di dalamnya. Abaikan email ini jika bukan Anda yang membuatnya.\n\n" +
				"Lanjut di Notulen, gratis: {{.URL}}\n\nBerhenti berlangganan kabar dari Notulen: {{.UnsubscribeURL}}",
		},
		"en": {
			Subject: "Your {{.Document}} from Notulen's free tools",
			Body: `<p>Hello,</p><p>A copy of your {{.Document}} is attached to this email.</p>` +
				`<p>It was made with a free tool on notulen.id by someone who entered this email address. Notulen did not issue this document and is not a party to it. If this wasn't you, please ignore this email.</p>` +
				`<p>Want your documents, payments and books in one place? Notulen is free to try.</p>{{button .URL "Continue in Notulen, free"}}` +
				`<p class="dim">Don't want news from Notulen? <a href="{{.UnsubscribeURL}}">Unsubscribe</a>.</p>`,
			Text: "Hello,\n\nA copy of your {{.Document}} is attached to this email.\n\n" +
				"It was made with a free tool on notulen.id by someone who entered this email address. Notulen did not issue this document and is not a party to it. If this wasn't you, please ignore this email.\n\n" +
				"Continue in Notulen, free: {{.URL}}\n\nUnsubscribe from Notulen news: {{.UnsubscribeURL}}",
		},
	}
}
