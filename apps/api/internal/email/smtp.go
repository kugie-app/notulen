package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/kugie-app/notulen/apps/api/internal/integrations/infobip"
)

// SMTP is a Transport for any SMTP server: self-hosted installs and Mailpit.
type SMTP struct {
	Host, User, Pass string
	Port             int
}

// Send implements Transport.
func (s SMTP) Send(_ context.Context, req infobip.SendRequest) (*infobip.SendResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	from, err := mail.ParseAddress(req.From)
	if err != nil {
		return nil, fmt.Errorf("smtp: from: %w", err)
	}
	var buf bytes.Buffer
	boundary := randomHex(12)
	h := func(k, v string) { fmt.Fprintf(&buf, "%s: %s\r\n", k, v) }
	h("From", req.From)
	h("To", strings.Join(req.To, ", "))
	if len(req.CC) > 0 {
		h("Cc", strings.Join(req.CC, ", "))
	}
	if req.ReplyTo != "" {
		h("Reply-To", req.ReplyTo)
	}
	h("Subject", mime.QEncoding.Encode("utf-8", req.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	if req.MessageID != "" {
		h("Message-ID", "<"+req.MessageID+"@notulen>")
	}
	h("MIME-Version", "1.0")
	h("Content-Type", "multipart/mixed; boundary="+boundary)
	buf.WriteString("\r\n")

	alt := randomHex(12)
	fmt.Fprintf(&buf, "--%s\r\nContent-Type: multipart/alternative; boundary=%s\r\n\r\n", boundary, alt)
	if req.Text != "" {
		fmt.Fprintf(&buf, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", alt, req.Text)
	}
	if req.HTML != "" {
		fmt.Fprintf(&buf, "--%s\r\nContent-Type: text/html; charset=utf-8\r\n\r\n%s\r\n", alt, req.HTML)
	}
	fmt.Fprintf(&buf, "--%s--\r\n", alt)
	for _, a := range req.Attachments {
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		fmt.Fprintf(&buf, "--%s\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=%q\r\n\r\n", boundary, ct, a.FileName)
		enc := base64.StdEncoding.EncodeToString(a.Content)
		for len(enc) > 76 {
			buf.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		buf.WriteString(enc + "\r\n")
	}
	fmt.Fprintf(&buf, "--%s--\r\n", boundary)

	var auth smtp.Auth
	if s.User != "" {
		auth = smtp.PlainAuth("", s.User, s.Pass, s.Host)
	}
	rcpt := append(append([]string{}, req.To...), req.CC...)
	rcpt = append(rcpt, req.BCC...)
	if err := smtp.SendMail(fmt.Sprintf("%s:%d", s.Host, s.Port), auth, from.Address, rcpt, buf.Bytes()); err != nil {
		return nil, fmt.Errorf("smtp: send: %w", err)
	}
	return &infobip.SendResponse{}, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
