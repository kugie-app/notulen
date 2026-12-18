package auth

import "testing"

func TestHashAndVerifyPassword(t *testing.T) {
	t.Parallel()

	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if hash == "correct horse battery staple" {
		t.Fatal("hash equals plaintext — that's bad")
	}

	ok, err := VerifyPassword("correct horse battery staple", hash)
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if !ok {
		t.Fatal("VerifyPassword returned false for correct password")
	}

	ok, err = VerifyPassword("wrong password", hash)
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if ok {
		t.Fatal("VerifyPassword returned true for wrong password")
	}
}

func TestHashPassword_DifferentSaltsEachCall(t *testing.T) {
	t.Parallel()
	a, _ := HashPassword("password")
	b, _ := HashPassword("password")
	if a == b {
		t.Fatal("two HashPassword calls produced identical output — salt isn't random")
	}
}

func TestHashPassword_RejectsEmpty(t *testing.T) {
	t.Parallel()
	if _, err := HashPassword(""); err == nil {
		t.Fatal("expected error for empty password")
	}
}

func TestVerifyPassword_RejectsMalformedHash(t *testing.T) {
	t.Parallel()
	_, err := VerifyPassword("anything", "not a valid argon hash")
	if err == nil {
		t.Fatal("expected error for malformed hash")
	}
}
