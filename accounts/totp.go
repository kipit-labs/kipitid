package accounts

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP per RFC 6238 with the parameters every authenticator app supports: SHA-1, 6 digits, 30-second steps.
const (
	totpPeriod = 30
	totpDigits = 6
	// totpSkew accepts the step before and after, for clock drift.
	totpSkew = 1
)

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return totpEncoding.EncodeToString(b)
}

// totpURI is what the QR code holds for an authenticator app to scan.
func totpURI(issuer, secret, email string) string {
	q := url.Values{"secret": {secret}, "issuer": {issuer}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+email) + "?" + q.Encode()
}

func totpCode(secret string, step int64) (string, error) {
	key, err := totpEncoding.DecodeString(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha1.New, key)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(step)))
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000), nil
}

// TOTPCode is the code an authenticator app shows for secret at t, for tests and tools.
func TOTPCode(secret string, t time.Time) string {
	c, _ := totpCode(secret, t.Unix()/totpPeriod)
	return c
}

// totpMatch returns the time step code is valid for at t, if any.
func totpMatch(secret, code string, t time.Time) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	now := t.Unix() / totpPeriod
	for step := now - totpSkew; step <= now+totpSkew; step++ {
		want, err := totpCode(secret, step)
		if err == nil && hmac.Equal([]byte(want), []byte(code)) {
			return step, true
		}
	}
	return 0, false
}

// MFAState is the signed-in account's second factors.
type MFAState struct {
	TOTP bool `json:"totp"`
	// RecoveryCodes is how many unused recovery codes are left.
	RecoveryCodes int       `json:"recoveryCodes"`
	Passkeys      []Passkey `json:"passkeys"`
}

func (s *Service[U]) MFAState(ctx context.Context, me U) (MFAState, error) {
	m := s.acct(&me)
	n, err := s.repo.CountRecoveryCodes(ctx, m.ID)
	if err != nil {
		return MFAState{}, err
	}
	ps, err := s.repo.ListPasskeys(ctx, m.ID)
	if ps == nil {
		ps = []Passkey{}
	}
	return MFAState{TOTP: m.TOTPSecret != "", RecoveryCodes: n, Passkeys: ps}, err
}

type TOTPSetup struct {
	Secret string `json:"secret"`
	// URI is the otpauth:// link the QR code holds.
	URI string `json:"uri"`
}

// BeginTOTP makes a secret for an authenticator app, once the account gives its password (and, with a passkey,
// passed a second factor lately); EnableTOTP turns it on with a first code from the app.
func (s *Service[U]) BeginTOTP(ctx context.Context, me U, sess Session, password string) (TOTPSetup, error) {
	m := s.acct(&me)
	if err := s.notAtHome(ctx, m.ID); err != nil {
		return TOTPSetup{}, err
	}
	if m.TOTPSecret != "" {
		return TOTPSetup{}, ErrTOTPOn
	}
	if s.opts.Secrets == nil {
		return TOTPSetup{}, s.errTOTPNeedsKey()
	}
	if err := s.changeFactors(ctx, m, sess, &password); err != nil {
		return TOTPSetup{}, err
	}
	secret := newTOTPSecret()
	s.totpSetups.put(m.ID, secret, s.now().Add(totpSetupTTL))
	return TOTPSetup{Secret: secret, URI: totpURI(s.opts.Name, secret, m.Email)}, nil
}

// EnableTOTP turns TOTP on with a code from the secret BeginTOTP made, and returns the recovery codes, shown this once.
// When it is the account's first factor, the session has just passed it.
func (s *Service[U]) EnableTOTP(ctx context.Context, me U, sess Session, code string) ([]string, error) {
	m := s.acct(&me)
	if err := s.notAtHome(ctx, m.ID); err != nil {
		return nil, err
	}
	secret, exp, ok := s.totpSetups.take(m.ID)
	if !ok {
		return nil, ErrTOTPSetupExpired
	}
	step, ok := totpMatch(secret, code, s.now())
	if !ok {
		s.totpSetups.put(m.ID, secret, exp)
		return nil, ErrWrongCode
	}
	sealed, err := s.opts.Secrets.Seal([]byte(secret))
	if err != nil {
		return nil, err
	}
	codes, hashes := newRecoveryCodes()
	if err := s.repo.SetTOTP(ctx, m.ID, base64.StdEncoding.EncodeToString(sealed), hashes); err != nil {
		return nil, err
	}
	// The code that turned it on doesn't sign in again.
	if err := s.repo.UseTOTPStep(ctx, m.ID, step); err != nil {
		return nil, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditTOTPEnabled, Email: m.Email})
	return codes, s.enrolled(ctx, m, sess, amrOTP)
}

// DisableTOTP turns TOTP off, with a code (counted as a second factor) or the password in a session that passed a
// second factor lately.
func (s *Service[U]) DisableTOTP(ctx context.Context, me U, sess Session, password, code string) error {
	m := s.acct(&me)
	if m.TOTPSecret == "" {
		return ErrTOTPOff
	}
	var err error
	if code != "" {
		_, err = s.verify(ctx, m, Proof{Code: code})
	} else {
		err = s.changeFactors(ctx, m, sess, &password)
	}
	if err != nil {
		return err
	}
	if err := s.repo.SetTOTP(ctx, m.ID, "", nil); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditTOTPDisabled, Email: m.Email})
	return nil
}
