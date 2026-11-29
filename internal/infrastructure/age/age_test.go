package age

import (
	"bytes"
	"strings"
	"testing"
)

func TestSealOpen(t *testing.T) {
	id := NewIdentity()
	if !strings.HasPrefix(id, "AGE-SECRET-KEY-1") {
		t.Fatalf("identity = %q", id)
	}
	e, err := New(id)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := e.Seal([]byte("signing key"))
	if err != nil || bytes.Contains(sealed, []byte("signing key")) {
		t.Fatalf("sealed = %q, %v", sealed, err)
	}
	if plain, err := e.Open(sealed); err != nil || string(plain) != "signing key" {
		t.Errorf("opened = %q, %v", plain, err)
	}
	other, _ := New(NewIdentity())
	if _, err := other.Open(sealed); err == nil {
		t.Error("another key opened it")
	}
	if _, err := e.Open([]byte("junk")); err == nil {
		t.Error("junk opened")
	}
	if _, err := New("not a key"); err == nil || !strings.Contains(err.Error(), "KIPITID_SECRET_KEY") {
		t.Errorf("bad key: %v", err)
	}
}
