// Package security holds the ports of the accounts module that are cryptography: bcrypt for the passwords
// (accounts.Hasher) and AES-256-GCM for the authenticator apps' keys (accounts.Secrets).
package security

import "golang.org/x/crypto/bcrypt"

// BcryptHasher is an accounts.Hasher. Bcrypt ignores what is past 72 bytes: the module refuses longer passwords.
type BcryptHasher struct {
	cost int
}

// NewBcryptHasher hashes at cost, bcrypt.DefaultCost when 0; tests take bcrypt.MinCost, which is fast.
func NewBcryptHasher(cost int) *BcryptHasher {
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	return &BcryptHasher{cost: cost}
}

func (h *BcryptHasher) Hash(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), h.cost)
	return string(b), err
}

func (h *BcryptHasher) Compare(hash, password string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}
