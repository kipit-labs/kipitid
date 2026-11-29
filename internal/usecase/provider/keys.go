package provider

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// Algorithm signs every token: RS256, the one every OpenID Connect library verifies.
const Algorithm = "RS256"

const keyBits = 2048

// PublicKey verifies tokens signed by the private key of the same ID.
type PublicKey struct {
	ID  string
	Key *rsa.PublicKey
}

// EnsureKey makes the first signing key on first start, and checks KIPITID_SECRET_KEY opens the current one.
func (s *Service) EnsureKey(ctx context.Context) error {
	keys, err := s.repos.ListSigningKeys(ctx)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		_, err = s.newKey(ctx)
		return err
	}
	_, err = s.open(keys[0])
	return err
}

// RotateKey makes a new signing key, which signs from now on; the old one stays published for KeyGrace, until
// the tokens it signed have expired.
func (s *Service) RotateKey(ctx context.Context) (string, error) {
	id, err := s.newKey(ctx)
	if err != nil {
		return "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditKeyRotated, Detail: id})
	return id, nil
}

func (s *Service) newKey(ctx context.Context) (string, error) {
	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return "", err
	}
	priv, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	sealed, err := s.crypt.Seal(priv)
	if err != nil {
		return "", err
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", err
	}
	id := ids.New()
	return id, s.repos.CreateSigningKey(ctx, domain.SigningKey{ID: id, Algorithm: Algorithm, PublicKey: pub,
		PrivateKey: sealed, CreatedAt: s.now()})
}

// SigningKey is the newest key, which signs. Read on every token, so a key rotated by `kipitid keys rotate`
// signs at once, without a restart.
func (s *Service) SigningKey(ctx context.Context) (string, *rsa.PrivateKey, error) {
	keys, err := s.repos.ListSigningKeys(ctx)
	if err != nil {
		return "", nil, err
	}
	if len(keys) == 0 {
		return "", nil, errors.New("no signing key")
	}
	key, err := s.open(keys[0])
	return keys[0].ID, key, err
}

// open unseals a private key, once per key.
func (s *Service) open(k domain.SigningKey) (*rsa.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key, ok := s.keys[k.ID]; ok {
		return key, nil
	}
	der, err := s.crypt.Open(k.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("signing key %s: KIPITID_SECRET_KEY doesn't open it (restore the key that made it, "+
			"or run `kipitid keys rotate` to sign with a new one): %w", k.ID, err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	key, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return nil, fmt.Errorf("signing key %s: not an RSA key: %w", k.ID, err)
	}
	s.keys[k.ID] = key
	return key, nil
}

// PublicKeys are the keys apps verify tokens with: the newest, and those replaced less than KeyGrace ago.
func (s *Service) PublicKeys(ctx context.Context) ([]PublicKey, error) {
	return s.publicKeys(ctx, true)
}

// AllPublicKeys are every key kipitid ever signed with, for its own reading of an expired ID token sent back as a
// sign-out hint: apps keep sessions far longer than tokens last.
func (s *Service) AllPublicKeys(ctx context.Context) ([]PublicKey, error) {
	return s.publicKeys(ctx, false)
}

func (s *Service) publicKeys(ctx context.Context, published bool) ([]PublicKey, error) {
	keys, err := s.repos.ListSigningKeys(ctx)
	if err != nil {
		return nil, err
	}
	var out []PublicKey
	for i, k := range keys {
		// keys[i-1] replaced k when it was made.
		if published && i > 0 && s.now().Sub(keys[i-1].CreatedAt) >= KeyGrace {
			break
		}
		pub, err := x509.ParsePKIXPublicKey(k.PublicKey)
		key, ok := pub.(*rsa.PublicKey)
		if err != nil || !ok {
			return nil, fmt.Errorf("signing key %s: not an RSA public key: %w", k.ID, err)
		}
		out = append(out, PublicKey{ID: k.ID, Key: key})
	}
	return out, nil
}
