package accounts

import "time"

// What the tests (package accounts_test) reach of the internals.

var (
	ErrPasswordShort = errPasswordShort
	ErrPasswordLong  = errPasswordLong
	ErrVerifyFirst   = errVerifyFirst
	TOTPEncoding     = totpEncoding
	TOTPURI          = totpURI
	TOTPMatch        = totpMatch
)

const (
	MaxFailures       = maxFailures
	EmailFailures     = emailFailures
	LockWindow        = lockWindow
	MaxEmailBytes     = maxEmailBytes
	MaxDetailBytes    = maxDetailBytes
	MaxBanReason      = maxBanReason
	MaxPasskeyName    = maxPasskeyName
	MaxAuditSearch    = maxAuditSearch
	RecoveryCodeCount = recoveryCodeCount
	TOTPSetupTTL      = totpSetupTTL
	MaxExpiring       = maxExpiring
	TouchInterval     = touchInterval
)

// SetOptions changes the service's options after New, as a hoster changing settings between restarts would.
func (s *Service[U]) SetOptions(change func(*Options[U])) { change(&s.opts) }

// SetupToken is the token the first admin needs, "" once used.
func (s *Service[U]) SetupToken() string {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.setupToken
}

// KnownDevice is knownDevice.
func (s *Service[U]) KnownDevice(token, userID string) bool { return s.knownDevice(token, userID) }

// Expiring is an expiring map of ints, and its size.
type Expiring struct{ e *expiring[int] }

func NewExpiring(now func() time.Time) Expiring { return Expiring{newExpiring[int](now)} }

func (e Expiring) Put(key string, v int, exp time.Time) { e.e.put(key, v, exp) }
func (e Expiring) Peek(key string) (int, bool)          { return e.e.peek(key) }
func (e Expiring) Take(key string) (int, bool) {
	v, _, ok := e.e.take(key)
	return v, ok
}
func (e Expiring) Drop(match func(int) bool) { e.e.drop(match) }
func (e Expiring) Len() int {
	e.e.mu.Lock()
	defer e.e.mu.Unlock()
	return len(e.e.m)
}

// RenderEmails renders every email in every language with name, pitch and link, as subject and body pairs.
func RenderEmails(name, pitch, link string) [][2]string {
	var out [][2]string
	for _, set := range emails {
		for _, e := range []email{set.passwordReset, set.adminReset, set.invite, set.recoveryLink, set.passkeyReset,
			set.adminPasskeyReset, set.signUp, set.signUpTaken} {
			subject, body := e.render(name, pitch, link)
			out = append(out, [2]string{subject, body})
		}
	}
	return out
}
