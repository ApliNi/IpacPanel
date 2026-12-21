package config

import (
	"testing"
	"time"
)

func TestValidateUserNameRejectsWhitespaceAndControlChars(t *testing.T) {
	invalid := []string{
		"a b",
		"a\tb",
		"a\nb",
		"a\rb",
		"a\x00b",
		"a\x1bb",
	}
	for _, name := range invalid {
		if err := ValidateUserName(name); err == nil {
			t.Fatalf("expected %q to be rejected", name)
		}
	}

	valid := []string{"admin", "中文用户", "user-1", "user.name", "user_name"}
	for _, name := range valid {
		if err := ValidateUserName(name); err != nil {
			t.Fatalf("expected %q to be valid, got: %v", name, err)
		}
	}
}

func TestIsStoredPasswordHash(t *testing.T) {
	hash, err := HashPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	if !IsStoredPasswordHash(hash) {
		t.Fatal("hashed password must be recognized")
	}
	for _, stored := range []string{"", "secret", "$2a$10$7EqJtq98hPqEX7fNZaFWoOhi5wJkR.u44G25m/xL60/1G/o.K.XWy", "HASH/P2/not-a-hash"} {
		if IsStoredPasswordHash(stored) {
			t.Fatalf("expected %q to be rejected", stored)
		}
	}
}

func TestVerifyDummyPasswordRunsBcrypt(t *testing.T) {
	start := time.Now()
	VerifyDummyPassword("not-the-password")
	if elapsed := time.Since(start); elapsed < 5*time.Millisecond {
		t.Fatalf("dummy password check returned in %v, bcrypt was skipped", elapsed)
	}
}
