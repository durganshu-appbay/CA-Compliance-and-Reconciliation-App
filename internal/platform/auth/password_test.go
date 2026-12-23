package auth

import (
	"strings"
	"testing"
)

func TestHashPasswordVerifies(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Errorf("hash %q is not argon2id", hash)
	}
	if !verifyPassword(hash, "correct horse battery staple") {
		t.Error("correct password rejected")
	}
	if verifyPassword(hash, "correct horse battery stapler") {
		t.Error("wrong password accepted")
	}
}

func TestHashPasswordUsesSalt(t *testing.T) {
	a, _ := HashPassword("same password here")
	b, _ := HashPassword("same password here")
	if a == b {
		t.Error("two hashes of the same password are equal; salt missing")
	}
}

func TestHashPasswordRejectsShort(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Error("want error for a password under the minimum length")
	}
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	for _, h := range []string{"", "plain", "$argon2id$v=19$m=1,t=1,p=1$bad$bad", "$bcrypt$x"} {
		if verifyPassword(h, "anything at all") {
			t.Errorf("malformed hash %q verified", h)
		}
	}
}
