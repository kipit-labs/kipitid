package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const (
	// AdminMFAWindow is how long a second factor lets an admin's session act as admin, before it passes one again.
	AdminMFAWindow = 15 * time.Minute
	// SecondStepTTL is how long a sign-in waits for its second factor after the password.
	SecondStepTTL     = 5 * time.Minute
	ceremonyTTL       = 5 * time.Minute
	totpSetupTTL      = 10 * time.Minute
	recoveryCodeCount = 10
)

// The amr values (RFC 8176) sessions record; a passkey adds "hwk" or "swk" (domain.Passkey.AMR).
const (
	amrPassword = "pwd"
	amrOTP      = "otp" // a code of the authenticator app, or a recovery code
	amrMFA      = "mfa"
)

var (
	ErrMFASetupRequired = domain.Coded(domain.ErrForbidden, "mfa_setup_required", "admins need a second factor: add an authenticator app or a passkey first")
	ErrStepUpRequired   = domain.Coded(domain.ErrForbidden, "step_up_required", "confirm it's you with your second factor first")
	ErrWrongCode        = domain.Coded(domain.ErrInvalid, "wrong_code", "wrong code")
	ErrCodeUsed         = domain.Coded(domain.ErrInvalid, "code_used", "this code was already used: wait for the next one")
	ErrMFALocked        = domain.Coded(domain.ErrLimited, "mfa_locked", "too many wrong codes: try again later")
	ErrTOTPOn           = domain.Coded(domain.ErrConflict, "totp_on", "the authenticator app is already set up")
	ErrTOTPOff          = domain.Coded(domain.ErrConflict, "totp_off", "no authenticator app is set up")
	ErrTOTPSetupExpired = domain.Coded(domain.ErrInvalid, "totp_setup_expired", "the setup expired: start again")
	ErrTOTPNeedsKey     = domain.Coded(domain.ErrInvalid, "totp_needs_key", "authenticator apps need KIPITID_SECRET_KEY on the server")
)

// openTOTP is u's authenticator app secret, unsealed.
func (s *Service) openTOTP(u domain.User) (string, error) {
	if s.opts.Secrets == nil {
		return "", errors.New("no KIPITID_SECRET_KEY")
	}
	sealed, err := base64.StdEncoding.DecodeString(u.TOTPSecret)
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
func (s *Service) AdminAccess(me domain.User, sess domain.Session) error {
	switch {
	case !me.IsAdmin():
		return ErrNotAdmin
	case !me.MFA:
		return ErrMFASetupRequired
	case s.stale(sess):
		return ErrStepUpRequired
	}
	return nil
}

// stale is whether sess passed no second factor within AdminMFAWindow.
func (s *Service) stale(sess domain.Session) bool {
	return sess.MFAAt == nil || s.now().Sub(*sess.MFAAt) >= AdminMFAWindow
}

// changeFactors lets the session change the account's second factors with the password (nil for no check; see
// confirmIdentity): once the account has one, the session must also have passed it within AdminMFAWindow, so a stolen
// session and password can't swap one in.
func (s *Service) changeFactors(ctx context.Context, me domain.User, sess domain.Session, password *string) error {
	if me.MFA && s.stale(sess) {
		return ErrStepUpRequired
	}
	if password == nil {
		return nil
	}
	return s.confirmIdentity(ctx, me, sess, *password)
}

// confirmIdentity checks it's me before a change to how the account signs in: its password, or for an account
// without one (or with passwords off), a second factor passed in this session within ConfirmWindow, or a sign-in
// again at one of its providers (StartConfirm). The session alone never does.
func (s *Service) confirmIdentity(ctx context.Context, me domain.User, sess domain.Session, password string) error {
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
func (s *Service) enrolled(ctx context.Context, me domain.User, sess domain.Session, method string) error {
	if me.MFA {
		return nil
	}
	if err := s.repos.DeleteUserSessions(ctx, me.ID, sess.TokenHash); err != nil {
		return err
	}
	return s.markMFA(ctx, sess, method)
}

// StepUp passes a second factor again in the signed-in session, as admin actions need one within AdminMFAWindow.
func (s *Service) StepUp(ctx context.Context, me domain.User, sess domain.Session, p Proof) error {
	method, err := s.verify(ctx, me, p)
	if err != nil {
		return err
	}
	if err := s.markMFA(ctx, sess, method); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditStepUp, Email: me.Email, Detail: method})
	return nil
}

// StepUpOptions starts a passkey ceremony to step up with.
func (s *Service) StepUpOptions(ctx context.Context, me domain.User) (Ceremony, error) {
	return s.mfaOptions(ctx, me)
}

// markMFA records that the session passed a second factor (amr method) just now.
func (s *Service) markMFA(ctx context.Context, sess domain.Session, method string) error {
	return s.repos.SetSessionMFA(ctx, sess.TokenHash, addAMR(sess.AMR, method, amrMFA), s.now())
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

// verify checks a second factor of u and returns the amr value it adds. Wrong ones are logged and counted on the
// account, as wrong passwords are: maxFailures within lockWindow from one network lock its second factor there, and
// emailFailures within emailWindow from anywhere lock it for every browser but its known devices, so whoever has the
// password can't lock the owner out. Checks under way count as failures until they end, so concurrent guesses can't
// all pass the lock before any is recorded.
func (s *Service) verify(ctx context.Context, u domain.User, p Proof) (string, error) {
	busy := s.startVerify(u.ID)
	defer s.endVerify(u.ID)
	net := domain.NetOf(domain.ClientFrom(ctx).IP)
	err := s.lock(ctx, domain.AuditMFAFailed, u.Email, net, maxFailures-busy, lockWindow)
	if err == nil && !s.knownDevice(p.Device, u.ID) {
		err = s.lock(ctx, domain.AuditMFAFailed, u.Email, "", emailFailures-busy, emailWindow)
	}
	if errors.Is(err, ErrLocked) {
		return "", ErrMFALocked
	} else if err != nil {
		return "", err
	}
	method, err := s.checkProof(ctx, u, p)
	if errors.Is(err, ErrWrongCode) || errors.Is(err, ErrCodeUsed) || errors.Is(err, ErrPasskeyRefused) {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditMFAFailed, Email: u.Email})
	}
	return method, err
}

func (s *Service) checkProof(ctx context.Context, u domain.User, p Proof) (string, error) {
	if p.Ceremony != "" {
		pk, err := s.finishLogin(ctx, p.Ceremony, purposeMFA, u.ID, p.Credential, func(_, userID string) ([]domain.Passkey, error) {
			if userID != u.ID {
				return nil, domain.ErrNotFound
			}
			return s.repos.ListPasskeys(ctx, u.ID)
		})
		return pk.AMR(), err
	}
	if u.TOTPSecret != "" {
		// A secret that doesn't open (KIPITID_SECRET_KEY gone or changed) passes no code: recovery codes still work.
		secret, err := s.openTOTP(u)
		if err != nil {
			s.log.Error("authenticator app secret doesn't open: is KIPITID_SECRET_KEY the one it was sealed with?", "user", u.ID, "err", err)
		} else if step, ok := totpMatch(secret, p.Code, s.now()); ok {
			if err := s.repos.UseTOTPStep(ctx, u.ID, step); errors.Is(err, domain.ErrConflict) {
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
	if err := s.repos.UseRecoveryCode(ctx, u.ID, hashToken(code)); errors.Is(err, domain.ErrNotFound) {
		return "", ErrWrongCode
	} else if err != nil {
		return "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRecoveryCodeUsed, Email: u.Email})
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
		hashes = append(hashes, hashToken(code))
	}
	return codes, hashes
}

func normalizeRecoveryCode(code string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

// startVerify counts a check of userID's second factor, and returns how many others were under way.
func (s *Service) startVerify(userID string) int {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	s.verifying[userID]++
	return s.verifying[userID] - 1
}

func (s *Service) endVerify(userID string) {
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	if s.verifying[userID]--; s.verifying[userID] == 0 {
		delete(s.verifying, userID)
	}
}

// MFAState is the signed-in user's second factors.
type MFAState struct {
	TOTP bool `json:"totp"`
	// RecoveryCodes is how many unused recovery codes are left.
	RecoveryCodes int              `json:"recoveryCodes"`
	Passkeys      []domain.Passkey `json:"passkeys"`
}

func (s *Service) MFAState(ctx context.Context, me domain.User) (MFAState, error) {
	n, err := s.repos.CountRecoveryCodes(ctx, me.ID)
	if err != nil {
		return MFAState{}, err
	}
	ps, err := s.repos.ListPasskeys(ctx, me.ID)
	if ps == nil {
		ps = []domain.Passkey{}
	}
	return MFAState{TOTP: me.TOTPSecret != "", RecoveryCodes: n, Passkeys: ps}, err
}

type TOTPSetup struct {
	Secret string `json:"secret"`
	// URI is the otpauth:// link the QR code holds.
	URI string `json:"uri"`
}

// BeginTOTP makes a secret for an authenticator app, once the user gives their password (and, with a passkey, passed
// a second factor lately); EnableTOTP turns it on with a first code from the app.
func (s *Service) BeginTOTP(ctx context.Context, me domain.User, sess domain.Session, password string) (TOTPSetup, error) {
	if me.TOTPSecret != "" {
		return TOTPSetup{}, ErrTOTPOn
	}
	if s.opts.Secrets == nil {
		return TOTPSetup{}, ErrTOTPNeedsKey
	}
	if err := s.changeFactors(ctx, me, sess, &password); err != nil {
		return TOTPSetup{}, err
	}
	secret := newTOTPSecret()
	s.totpSetups.put(me.ID, secret, s.now().Add(totpSetupTTL))
	return TOTPSetup{Secret: secret, URI: totpURI(secret, me.Email)}, nil
}

// EnableTOTP turns TOTP on with a code from the secret BeginTOTP made, and returns the recovery codes, shown this once.
// When it is the account's first factor, the session has just passed it.
func (s *Service) EnableTOTP(ctx context.Context, me domain.User, sess domain.Session, code string) ([]string, error) {
	secret, exp, ok := s.totpSetups.take(me.ID)
	if !ok {
		return nil, ErrTOTPSetupExpired
	}
	step, ok := totpMatch(secret, code, s.now())
	if !ok {
		s.totpSetups.put(me.ID, secret, exp)
		return nil, ErrWrongCode
	}
	sealed, err := s.opts.Secrets.Seal([]byte(secret))
	if err != nil {
		return nil, err
	}
	codes, hashes := newRecoveryCodes()
	if err := s.repos.SetTOTP(ctx, me.ID, base64.StdEncoding.EncodeToString(sealed), hashes); err != nil {
		return nil, err
	}
	// The code that turned it on doesn't sign in again.
	if err := s.repos.UseTOTPStep(ctx, me.ID, step); err != nil {
		return nil, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditTOTPEnabled, Email: me.Email})
	return codes, s.enrolled(ctx, me, sess, amrOTP)
}

// DisableTOTP turns TOTP off, with a code (counted as a second factor) or the password in a session that passed a
// second factor lately.
func (s *Service) DisableTOTP(ctx context.Context, me domain.User, sess domain.Session, password, code string) error {
	if me.TOTPSecret == "" {
		return ErrTOTPOff
	}
	var err error
	if code != "" {
		_, err = s.verify(ctx, me, Proof{Code: code})
	} else {
		err = s.changeFactors(ctx, me, sess, &password)
	}
	if err != nil {
		return err
	}
	if err := s.repos.SetTOTP(ctx, me.ID, "", nil); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditTOTPDisabled, Email: me.Email})
	return nil
}
