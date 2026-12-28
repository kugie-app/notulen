package toolleads

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"

	"github.com/google/uuid"
)

// What a token may be used for. The purpose is part of the signature, so one
// kind never works as the other.
const (
	purposeDownload    = "download"
	purposeUnsubscribe = "unsubscribe"
)

func sign(secret, purpose string, id uuid.UUID) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("notulen:tool-leads:" + purpose + ":"))
	m.Write(id[:])
	return m.Sum(nil)
}

// newToken returns the lead's token for purpose: its id and an HMAC of it.
func newToken(secret, purpose string, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(append(id[:], sign(secret, purpose, id)...))
}

// readToken returns the lead a token was issued for.
func readToken(secret, purpose, token string) (uuid.UUID, bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != 16+sha256.Size {
		return uuid.Nil, false
	}
	id := uuid.UUID(raw[:16])
	return id, hmac.Equal(raw[16:], sign(secret, purpose, id))
}
