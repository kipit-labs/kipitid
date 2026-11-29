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

// A fixed key in both forms (the age string made by age's own bech32).
const (
	knownHex = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"
	knownAge = "AGE-SECRET-KEY-1QYPQXPQ9QCRSSZG2PVXQ6RS0ZQG3YYC5Z5TPWXQERGD3C8G7RUSQGPQYEE"
)

func TestNewKeyForms(t *testing.T) {
	for _, c := range []struct {
		name, key string
		ok        bool
	}{
		{"age key", knownAge, true},
		{"new age key", NewIdentity(), true},
		{"hex", knownHex, true},
		{"uppercase hex", strings.ToUpper(knownHex), true},
		{"new hex", NewHexKey(), true},
		{"mixed case hex", "0102030405060708090A0b0c0d0e0f101112131415161718191a1b1c1d1e1f20", false},
		{"lowercase age key", strings.ToLower(knownAge), false},
		{"hex too short", knownHex[:62], false},
		{"hex too long", knownHex + "21", false},
		{"not hex", "g" + knownHex[1:], false},
		{"zero hex", strings.Repeat("0", 64), false},
		{"zero age key", "AGE-SECRET-KEY-1QQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQ8H00W3", false},
		{"bad checksum", knownAge[:len(knownAge)-1] + "Q", false},
		{"empty", "", false},
	} {
		_, err := New(c.key)
		if c.ok != (err == nil) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "KIPITID_SECRET_KEY") || (len(c.key) > 8 && strings.Contains(err.Error(), c.key[len(c.key)-8:]))) {
			t.Errorf("%s: error %q doesn't name the setting, or shows the key", c.name, err)
		}
	}
}

// The hex form and its age form are the same identity: what one seals, the other opens.
func TestHexAndAgeFormsInterchange(t *testing.T) {
	hexKey, ageKey := mustNew(t, knownHex), mustNew(t, knownAge)
	for _, pair := range [][2]*Encryption{{hexKey, ageKey}, {ageKey, hexKey}} {
		sealed, err := pair[0].Seal([]byte("totp secret"))
		if err != nil {
			t.Fatal(err)
		}
		if plain, err := pair[1].Open(sealed); err != nil || string(plain) != "totp secret" {
			t.Errorf("opened = %q, %v", plain, err)
		}
	}
}

func mustNew(t *testing.T, key string) *Encryption {
	t.Helper()
	e, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
