// Package age is domain.Encryption with an age (filippo.io/age) X25519 identity, as kipitiny seals its secrets.
package age

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.Encryption = (*Encryption)(nil)

// Encryption seals to its identity's recipient and opens with the identity.
type Encryption struct {
	id *age.X25519Identity
}

// zeroKey is the identity of 32 zero bytes, which no generator makes: a placeholder, refused.
var zeroKey = strings.ToUpper(bech32Encode("age-secret-key-", make([]byte, 32)))

// New parses KIPITID_SECRET_KEY: an age identity ("AGE-SECRET-KEY-1…"), or its 32 bytes as 64 hex characters, all
// lowercase or all uppercase. Errors never quote the key.
func New(key string) (*Encryption, error) {
	if len(key) == 64 {
		b, err := hex.DecodeString(key)
		if err != nil || (key != strings.ToLower(key) && key != strings.ToUpper(key)) {
			return nil, errors.New("KIPITID_SECRET_KEY is 64 characters but not hex, in one case")
		}
		key = strings.ToUpper(bech32Encode("age-secret-key-", b))
	}
	id, err := age.ParseX25519Identity(key)
	if err != nil {
		return nil, fmt.Errorf("KIPITID_SECRET_KEY is neither an age secret key nor 64 hex characters (make one with `kipitid secret-key`): %w", err)
	}
	if id.String() == zeroKey {
		return nil, errors.New("KIPITID_SECRET_KEY is all zeros: make a real one with `kipitid secret-key`")
	}
	return &Encryption{id: id}, nil
}

// NewHexKey makes a new secret key in its hex form, for KIPITID_SECRET_KEY.
func NewHexKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand doesn't fail
	return hex.EncodeToString(b)
}

// NewIdentity makes a new secret key, for KIPITID_SECRET_KEY.
func NewIdentity() string {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		panic(err) // crypto/rand doesn't fail
	}
	return id.String()
}

func (e *Encryption) Seal(plain []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, e.id.Recipient())
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (e *Encryption) Open(sealed []byte) ([]byte, error) {
	r, err := age.Decrypt(bytes.NewReader(sealed), e.id)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}
