package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

var testKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))

func TestSealAndOpen(t *testing.T) {
	b, err := ParseKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal([]byte("sk-invented-test-key"), "llm_settings:1")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("invented")) {
		t.Error("the sealed value holds the plain text")
	}
	got, err := b.Open(sealed, "llm_settings:1")
	if err != nil || string(got) != "sk-invented-test-key" {
		t.Errorf("open: %q %v", got, err)
	}
	if _, err := b.Open(sealed, "llm_settings:2"); err == nil {
		t.Error("a value sealed for firm 1 opened for firm 2")
	}
	other, _ := ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	if _, err := other.Open(sealed, "llm_settings:1"); err == nil {
		t.Error("another master key opened the value")
	}
}

func TestNoOrBadKey(t *testing.T) {
	b, err := ParseKey("")
	if err != nil || b != nil {
		t.Fatalf("no key: %v %v", b, err)
	}
	if _, err := b.Seal([]byte("x"), "c"); !errors.Is(err, ErrNoKey) {
		t.Errorf("seal without a key: %v", err)
	}
	for _, bad := range []string{"not base64!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
