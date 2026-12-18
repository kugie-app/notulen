package auth

import (
	"bytes"
	"testing"
)

func TestGenerateToken(t *testing.T) {
	t.Parallel()

	plaintext1, hash1, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if plaintext1 == "" {
		t.Fatal("plaintext is empty")
	}
	if len(hash1) != 32 {
		t.Fatalf("hash length = %d, want 32", len(hash1))
	}

	plaintext2, hash2, _ := GenerateToken()
	if plaintext1 == plaintext2 {
		t.Fatal("two GenerateToken calls produced identical plaintexts")
	}
	if bytes.Equal(hash1, hash2) {
		t.Fatal("two GenerateToken calls produced identical hashes")
	}

	rehash, err := HashToken(plaintext1)
	if err != nil {
		t.Fatalf("HashToken: %v", err)
	}
	if !bytes.Equal(rehash, hash1) {
		t.Fatal("HashToken did not match GenerateToken's returned hash")
	}
}

func TestHashToken_RejectsBadEncoding(t *testing.T) {
	t.Parallel()
	if _, err := HashToken("!!!not-base64-url!!!"); err == nil {
		t.Fatal("expected error for non-base64url input")
	}
}
