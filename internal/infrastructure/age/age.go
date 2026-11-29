// Package age is domain.Encryption with an age (filippo.io/age) X25519 identity, as kipitiny seals its secrets.
package age

import (
	"bytes"
	"fmt"
	"io"

	"filippo.io/age"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.Encryption = (*Encryption)(nil)

// Encryption seals to its identity's recipient and opens with the identity.
type Encryption struct {
	id *age.X25519Identity
}

// New parses identity, an "AGE-SECRET-KEY-1…" string (KIPITID_SECRET_KEY).
func New(identity string) (*Encryption, error) {
	id, err := age.ParseX25519Identity(identity)
	if err != nil {
		return nil, fmt.Errorf("KIPITID_SECRET_KEY is not an age secret key (make one with `kipitid secret-key`): %w", err)
	}
	return &Encryption{id: id}, nil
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
