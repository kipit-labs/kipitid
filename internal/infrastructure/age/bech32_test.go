package age

import (
	"encoding/hex"
	"strings"
	"testing"

	"filippo.io/age"
)

// bech32Decode is the inverse of bech32Encode, to check it against age's own keys. It checks no checksum: the
// round trip back to age's string does.
func bech32Decode(t *testing.T, s string) (string, []byte) {
	t.Helper()
	s = strings.ToLower(s)
	pos := strings.LastIndexByte(s, '1')
	var acc, bits uint32
	var out []byte
	for _, c := range s[pos+1 : len(s)-6] {
		acc = acc<<5 | uint32(strings.IndexRune(bech32Charset, c))
		if bits += 5; bits >= 8 {
			bits -= 8
			out = append(out, byte(acc>>bits))
		}
	}
	return s[:pos], out
}

func TestBech32Vectors(t *testing.T) {
	// BIP-173's valid strings, and a key age made from known bytes.
	data, _ := hex.DecodeString("00443214c74254b635cf84653a56d7c675be77df")
	for _, c := range []struct {
		hrp  string
		data []byte
		want string
	}{
		{"a", nil, "a12uel5l"},
		{"abcdef", data, "abcdef1qpzry9x8gf2tvdw0s3jn54khce6mua7lmqqqxw"},
		{"age-secret-key-", must(hex.DecodeString(knownHex)), strings.ToLower(knownAge)},
	} {
		if got := bech32Encode(c.hrp, c.data); got != c.want {
			t.Errorf("%s: %s, want %s", c.hrp, got, c.want)
		}
	}
}

// Keys age generates decode to 32 bytes that encode back to the same key.
func TestBech32RoundTripsAgeKeys(t *testing.T) {
	for range 20 {
		id, err := age.GenerateX25519Identity()
		if err != nil {
			t.Fatal(err)
		}
		hrp, key := bech32Decode(t, id.String())
		if len(key) != 32 || hrp != "age-secret-key-" {
			t.Fatalf("decoded %s %x", hrp, key)
		}
		if got := strings.ToUpper(bech32Encode(hrp, key)); got != id.String() {
			t.Errorf("re-encoded %s, want %s", got, id.String())
		}
		if e := mustNew(t, hex.EncodeToString(key)); e.id.String() != id.String() {
			t.Errorf("hex form is %s, want %s", e.id, id)
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
