package accounts

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

const (
	// AdminMFAWindow is how long a second factor lets an admin's session act as admin, before it passes one again.
	AdminMFAWindow = 15 * time.Minute
	// ConfirmWindow is how long a confirmation another way (Session.ConfirmedAt) lets an account without a password
	// change how it signs in.
	ConfirmWindow = AdminMFAWindow
	// SecondStepTTL is how long a sign-in waits for its second factor after the first.
	SecondStepTTL     = 5 * time.Minute
	ceremonyTTL       = 5 * time.Minute
	totpSetupTTL      = 10 * time.Minute
	recoveryCodeCount = 10
)

// The amr values (RFC 8176) sessions record; a passkey adds "hwk" or "swk" (Passkey.AMR).
const (
	amrPassword = "pwd"
	amrOTP      = "otp" // a code of the authenticator app, or a recovery code
	amrMFA      = "mfa"
)

// openTOTP is a's authenticator app secret, unsealed.
// keyName is Options.KeyName, or what to call the key without one.
func (s *Service[U]) keyName(none string) string {
	if s.opts.KeyName == "" {
		return none
	}
	return s.opts.KeyName
}

func (s *Service[U]) openTOTP(a *Account) (string, error) {
	if s.opts.Secrets == nil {
		return "", errors.New("no " + s.keyName("key to open the TOTP secrets"))
	}
	sealed, err := base64.StdEncoding.DecodeString(a.TOTPSecret)
	if err != nil {
		return "", err
	}
	plain, err := s.opts.Secrets.Open(sealed)
	return string(plain), err
}

// Proof is a second factor: a Code (the authenticator app's, or a recovery code), or a passkey's answer (Credential)
// to the ceremony started for it.
type Proof struct {
	Code       string          `json:"code,omitempty"`
	Ceremony   string          `json:"ceremony,omitempty"`
	Credential json.RawMessage `json:"credential,omitempty"`
	// Device is the browser's device cookie (DeviceToken), set by the server, never the body: a known device passes
	// the account-wide lock.
	Device string `json:"-"`
}

// AdminAccess lets an admin's session act as admin: the account has a second factor, and the session passed it within
// AdminMFAWindow, so a stolen session alone can't. Checked before anything else, so a member learns nothing.
func (s *Service[U]) AdminAccess(me U, sess Session) error {
	m := s.acct(&me)
	switch {
	case !m.IsAdmin():
		return ErrNotAdmin
	case s.atHome(sess) && !slices.Contains(sess.AMR, amrMFA):
		return ErrProviderMFARequired
	case s.atHome(sess) && s.stale(sess):
		return ErrReauthRequired
	case s.atHome(sess):
		return nil
	case !m.MFA:
		return ErrMFASetupRequired
	case s.stale(sess):
		return ErrStepUpRequired
	}
	return nil
}

// stale is whether sess passed no second factor within AdminMFAWindow.
func (s *Service[U]) stale(sess Session) bool {
	return sess.MFAAt == nil || s.now().Sub(*sess.MFAAt) >= AdminMFAWindow
}

// ChangeFactors lets the session change how the account signs in, with the password (nil for no check; see
// confirmIdentity): once the account has a second factor, the session must also have passed it within
// AdminMFAWindow, so a stolen session and password can't swap one in. For the app's own ways in (linking a provider).
func (s *Service[U]) ChangeFactors(ctx context.Context, me U, sess Session, password *string) error {
	return s.changeFactors(ctx, s.acct(&me), sess, password)
}

func (s *Service[U]) changeFactors(ctx context.Context, me *Account, sess Session, password *string) error {
	if me.MFA && s.stale(sess) {
		return ErrStepUpRequired
	}
	if password == nil {
		return nil
	}
	return s.confirmIdentity(ctx, me, sess, *password)
}

// confirmIdentity checks it's me before a change to how the account signs in: its password, or for an account
// without one (or with passwords off), a second factor passed in this session within ConfirmWindow, or a
// confirmation another way (Session.ConfirmedAt). The session alone never does. An account the home provider signs
// in confirms there alone: this session signed in there within ReauthWindow, whatever else it has here.
func (s *Service[U]) confirmIdentity(ctx context.Context, me *Account, sess Session, password string) error {
	if home, err := s.homeOnly(ctx, me.ID); err != nil {
		return err
	} else if home {
		if sess.UserID != me.ID || !slices.Contains(sess.AMR, amrExternal) || s.now().Sub(sess.CreatedAt) > ReauthWindow {
			return ErrReauthRequired
		}
		return nil
	}
	if me.PasswordHash != "" && !s.opts.PasswordsOff {
		return s.checkCurrentPassword(ctx, me, password)
	}
	if me.MFA && sess.MFAAt != nil && s.now().Sub(*sess.MFAAt) < ConfirmWindow {
		return nil
	}
	if sess.ConfirmedAt == nil || s.now().Sub(*sess.ConfirmedAt) >= ConfirmWindow {
		return ErrConfirmRequired
	}
	return nil
}

// enrolled ends adding a second factor (amr method). The first one is passed by this session and signs out the
// others, as a new password does: whoever had only the password is out.
func (s *Service[U]) enrolled(ctx context.Context, me *Account, sess Session, method string) error {
	if me.MFA {
		return nil
	}
	if err := s.repo.DeleteUserSessions(ctx, me.ID, sess.TokenHash); err != nil {
		return err
	}
	return s.markMFA(ctx, sess, method)
}

// StepUp passes a second factor again in the signed-in session, as admin actions need one within AdminMFAWindow.
func (s *Service[U]) StepUp(ctx context.Context, me U, sess Session, p Proof) error {
	if s.atHome(sess) {
		return ErrReauthRequired // its second factor is the provider's
	}
	m := s.acct(&me)
	method, err := s.verify(ctx, m, p)
	if err != nil {
		return err
	}
	if err := s.markMFA(ctx, sess, method); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditStepUp, Email: m.Email, Detail: method})
	return nil
}

// StepUpOptions starts a passkey ceremony to step up with.
func (s *Service[U]) StepUpOptions(ctx context.Context, me U) (Ceremony, error) {
	return s.mfaOptions(ctx, s.acct(&me).ID)
}

// markMFA records that the session passed a second factor (amr method) just now.
func (s *Service[U]) markMFA(ctx context.Context, sess Session, method string) error {
	return s.repo.SetSessionMFA(ctx, sess.TokenHash, addAMR(sess.AMR, method, amrMFA), s.now())
}

// addAMR appends the methods amr doesn't hold yet.
func addAMR(amr []string, methods ...string) []string {
	out := slices.Clone(amr)
	for _, m := range methods {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// verify checks a second factor of a and returns the amr value it adds. Wrong ones are logged and counted on the
// account, as wrong passwords are: maxFailures within lockWindow from one network lock its second factor there, and
// emailFailures within emailWindow from anywhere lock it for every browser but its known devices, so whoever has the
// password can't lock the owner out. Checks under way count as failures until they end, so concurrent guesses can't
// all pass the lock before any is recorded.
func (s *Service[U]) verify(ctx context.Context, a *Account, p Proof) (string, error) {
	net, err := clientNet(ctx)
	if err != nil {
		return "", err
	}
	busy := s.startVerify(a.ID)
	defer s.endVerify(a.ID)
	err = s.lock(ctx, AuditMFAFailed, a.Email, net, maxFailures-busy, lockWindow)
	if err == nil && !s.knownDevice(p.Device, a.ID) {
		err = s.lock(ctx, AuditMFAFailed, a.Email, "", emailFailures-busy, emailWindow)
	}
	if errors.Is(err, ErrLocked) {
		return "", ErrMFALocked
	} else if err != nil {
		return "", err
	}
	method, err := s.checkProof(ctx, a, p)
	if errors.Is(err, ErrWrongCode) || errors.Is(err, ErrCodeUsed) || errors.Is(err, ErrPasskeyRefused) {
		s.Record(ctx, AuditEvent{Kind: AuditMFAFailed, Email: a.Email})
	}
	return method, err
}

func (s *Service[U]) checkProof(ctx context.Context, a *Account, p Proof) (string, error) {
	if p.Ceremony != "" {
		pk, err := s.finishLogin(ctx, p.Ceremony, purposeMFA, a.ID, p.Credential, func(_, userID string) ([]Passkey, error) {
			if userID != a.ID {
				return nil, ErrNotFound
			}
			return s.repo.ListPasskeys(ctx, a.ID)
		})
		return pk.AMR(), err
	}
	if a.TOTPSecret != "" {
		// A secret that doesn't open (the key gone or changed) passes no code: recovery codes still work.
		secret, err := s.openTOTP(a)
		if err != nil {
			s.log.Error("authenticator app secret doesn't open: is "+s.keyName("the key")+" the one it was sealed with?", "user", a.ID, "err", err)
		} else if step, ok := totpMatch(secret, p.Code, s.now()); ok {
			if err := s.repo.UseTOTPStep(ctx, a.ID, step); errors.Is(err, ErrConflict) {
				return "", ErrCodeUsed
			} else if err != nil {
				return "", err
			}
			return amrOTP, nil
		}
	}
	code := normalizeRecoveryCode(p.Code)
	if len(code) != recoveryCodeLen {
		return "", ErrWrongCode
	}
	if err := s.repo.UseRecoveryCode(ctx, a.ID, HashToken(code)); errors.Is(err, ErrNotFound) {
		return "", ErrWrongCode
	} else if err != nil {
		return "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRecoveryCodeUsed, Email: a.Email})
	return amrOTP, nil
}

// Recovery codes: 16 letters and digits of an unambiguous alphabet, shown as xxxx-xxxx-xxxx-xxxx (about 80 bits
// each).
const (
	recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	recoveryCodeLen  = 16
)

func newRecoveryCodes() (codes, hashes []string) {
	for range recoveryCodeCount {
		b := make([]byte, recoveryCodeLen)
		_, _ = rand.Read(b)
		for i := range b {
			b[i] = recoveryAlphabet[int(b[i])%len(recoveryAlphabet)] // 256 % 31 leaves a slight bias, irrelevant here
		}
		code := string(b)
		codes = append(codes, code[:4]+"-"+code[4:8]+"-"+code[8:12]+"-"+code[12:])
		hashes = append(hashes, HashToken(code))
	}
	return codes, hashes
}

func normalizeRecoveryCode(code string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

// startVerify counts a check of userID's second factor, and returns how many others were under way.
func (s *Service[U]) startVerify(userID string) int {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	s.verifying[userID]++
	return s.verifying[userID] - 1
}

func (s *Service[U]) endVerify(userID string) {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	if s.verifying[userID]--; s.verifying[userID] == 0 {
		delete(s.verifying, userID)
	}
}
