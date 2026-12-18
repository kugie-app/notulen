package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

// TokenByteLen is the size of the random material backing every token we
// issue (sessions, email verification, password reset, invites, CSRF, OAuth
// state). 32 bytes = 256 bits of entropy — well beyond brute-force reach.
const TokenByteLen = 32

// GenerateToken returns a cryptographically random URL-safe string suitable
// for putting in a URL or cookie, and the sha256 of its raw bytes for storage
// in the database. The plaintext is returned only once — only the hash is
// ever persisted.
func GenerateToken() (plaintext string, hash []byte, err error) {
	raw := make([]byte, TokenByteLen)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("auth.GenerateToken: %w", err)
	}
	plaintext = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256(raw)
	hash = sum[:]
	return plaintext, hash, nil
}

// HashToken returns the sha256 of plaintext's raw bytes — used during
// verification to look up the persisted hash.
func HashToken(plaintext string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(plaintext)
	if err != nil {
		return nil, fmt.Errorf("auth.HashToken: decode: %w", err)
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}
