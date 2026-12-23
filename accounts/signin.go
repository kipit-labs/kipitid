package accounts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Login checks an email and password and returns the account and a new session token. device is the browser's device
// cookie (DeviceToken), "" for none. Two locks, counted by email whether it has an account or not, so they tell
// nothing of who has one: maxFailures wrong passwords from one network lock the email there; emailFailures from
// anywhere lock it for every browser but the account's known devices. Neither lets anyone lock the owner out of the
// browsers they use. An account with a second factor gets *SecondStep instead of a session.
func (s *Service[U]) Login(ctx context.Context, email, password, device string) (U, string, error) {
	var none U
	if err := s.localOff(); err != nil {
		return none, "", err
	}
	if s.opts.PasswordsOff {
		return none, "", ErrPasswordsOff
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return none, "", ErrWrongCredentials
	}
	if err := s.netLock(ctx, email); err != nil {
		return none, "", err
	}
	u, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return none, "", err
	}
	a := s.acct(&u)
	if err := s.checkSignInPassword(ctx, email, a, password, device); err != nil {
		return none, "", err
	}
	// Told only with the right password: the reason is theirs.
	if a.BannedAt != nil {
		return none, "", Banned(a.BanReason)
	}
	if a.MFA {
		return none, "", s.StartSecondStep(ctx, u, amrPassword)
	}
	_ = s.repo.DeleteExpiredSessions(ctx)
	token, err := s.newSession(ctx, a.ID)
	if err != nil {
		return none, "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSignIn, Email: email})
	return u, token, nil
}

// netLock refuses a sign-in to email from a network with too many wrong passwords for it.
func (s *Service[U]) netLock(ctx context.Context, email string) error {
	net, err := clientNet(ctx)
	if err != nil {
		return err
	}
	return s.lock(ctx, AuditSignInFailed, email, net, maxFailures, lockWindow)
}

// checkSignInPassword checks password is a's (none: no account has email), past the email's lock unless the browser
// is a known device of a's. A wrong one is logged, and as slow whether the account exists or has a password.
func (s *Service[U]) checkSignInPassword(ctx context.Context, email string, a *Account, password, device string) error {
	if a.ID == "" || !s.knownDevice(device, a.ID) {
		if err := s.lock(ctx, AuditSignInFailed, email, "", emailFailures, emailWindow); err != nil {
			return err
		}
	}
	hash := a.PasswordHash
	// An account the home provider signs in has no password here, whatever its row says: whoever made it there with
	// someone else's email can't share it through a password set some other way.
	if home, err := s.homeOnly(ctx, a.ID); err != nil {
		return err
	} else if home {
		hash = ""
	}
	if hash == "" { // no account, or one made by a provider
		_ = s.opts.Hasher.Compare(s.dummyHash(), password)
	}
	if hash == "" || s.opts.Hasher.Compare(hash, password) != nil {
		s.Record(ctx, AuditEvent{Kind: AuditSignInFailed, Email: email})
		return ErrWrongCredentials
	}
	return nil
}

// lock refuses, and logs, when email has limit failures of kind within window (from net, or anywhere for "").
func (s *Service[U]) lock(ctx context.Context, kind AuditKind, email, net string, limit int, window time.Duration) error {
	n, err := s.repo.Failures(ctx, kind, email, net, s.now().Add(-window))
	if err != nil {
		return err
	}
	if n < limit {
		return nil
	}
	s.Record(ctx, AuditEvent{Kind: AuditLocked, Email: email})
	return ErrLocked
}

// checkCurrentPassword checks the signed-in account's current password, before a change only they may make. Wrong
// ones are counted on the account, so a stolen session can't guess it.
func (s *Service[U]) checkCurrentPassword(ctx context.Context, me *Account, password string) error {
	if err := s.lock(ctx, AuditPasswordCheckFailed, me.Email, "", maxFailures, lockWindow); err != nil {
		return err
	}
	if s.opts.Hasher.Compare(me.PasswordHash, password) != nil {
		s.Record(ctx, AuditEvent{Kind: AuditPasswordCheckFailed, Email: me.Email})
		return ErrWrongPassword
	}
	return nil
}

// DeviceToken is the device cookie of a browser account userID signed in on: it lets the right password through the
// per-email lock from that browser, for DeviceTTL. Signed, so it holds no secret and can't be made for another
// account.
func (s *Service[U]) DeviceToken(userID string) string {
	exp := strconv.FormatInt(s.now().Add(DeviceTTL).Unix(), 10)
	return exp + "." + s.deviceMAC(userID, exp)
}

func (s *Service[U]) knownDevice(token, userID string) bool {
	exp, mac, ok := strings.Cut(token, ".")
	t, err := strconv.ParseInt(exp, 10, 64)
	return ok && err == nil && s.now().Unix() < t && hmac.Equal([]byte(mac), []byte(s.deviceMAC(userID, exp)))
}

func (s *Service[U]) deviceMAC(userID, exp string) string {
	m := hmac.New(sha256.New, s.opts.DeviceKey)
	m.Write([]byte(userID + "|" + exp))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Authenticate returns the account a session token belongs to, and the session. Anything but a live session of an
// unbanned account is ErrSignedOut.
func (s *Service[U]) Authenticate(ctx context.Context, token string) (U, Session, error) {
	u, sess, err := s.CheckSession(ctx, token)
	if err != nil {
		return u, sess, err
	}
	if now := s.now(); now.Sub(sess.LastUsedAt) >= touchInterval {
		ip := ClientFrom(ctx).IP
		// Only informs the sessions list: not worth failing the request.
		if err := s.repo.TouchSession(ctx, sess.TokenHash, now, ip); err != nil {
			s.log.Warn("touch session", "err", err)
		}
		sess.LastUsedAt, sess.IP = now, ip
	}
	return u, sess, nil
}

// CheckSession is Authenticate for the app itself asking whether a session still holds (an open WebSocket's), not the
// person: the same refusals, but it isn't a use, so it neither keeps an idle session alive nor records an address.
func (s *Service[U]) CheckSession(ctx context.Context, token string) (U, Session, error) {
	var none U
	if token == "" {
		return none, Session{}, ErrSignedOut
	}
	sess, err := s.repo.GetSession(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return none, Session{}, ErrSignedOut
	}
	if err != nil {
		return none, Session{}, err
	}
	u, err := s.repo.GetUser(ctx, sess.UserID)
	if errors.Is(err, ErrNotFound) {
		return none, Session{}, ErrSignedOut
	}
	if err != nil {
		return none, Session{}, err
	}
	// Banning deletes the sessions; this covers a ban racing a sign-in.
	if s.acct(&u).BannedAt != nil {
		return none, Session{}, ErrSignedOut
	}
	if err := s.homeSession(ctx, &u, sess); err != nil {
		return none, Session{}, err
	}
	if s.now().Sub(sess.LastUsedAt) >= IdleTTL {
		_ = s.repo.ExpireSession(ctx, sess.TokenHash)
		return none, Session{}, ErrSignedOut
	}
	return u, sess, nil
}

func (s *Service[U]) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	sess, err := s.repo.GetSession(ctx, HashToken(token)) // whose; nobody's when it is over already
	if err := s.repo.DeleteSession(ctx, HashToken(token)); err != nil {
		return err
	}
	if err == nil {
		s.sessionsEnded(ctx, sess.UserID)
	}
	return nil
}

// sessionsEnded tells the app (Options.OnSessionsEnded) that sessions of userID are gone, whatever becomes of the
// request.
func (s *Service[U]) sessionsEnded(ctx context.Context, userID string) {
	if s.opts.OnSessionsEnded != nil {
		s.opts.OnSessionsEnded(context.WithoutCancel(ctx), userID)
	}
}

// newSession starts a session signed in with a password.
func (s *Service[U]) newSession(ctx context.Context, userID string) (string, error) {
	return s.startSession(ctx, userID, []string{amrPassword}, s.now())
}

// Errors of an app starting a session itself (NewSession): programmer errors, answered as internal ones.
var (
	ErrSecondStepRequired = errors.New("accounts: the account has a second factor: call StartSecondStep, not NewSession")
	ErrMFAClaimed         = errors.New("accounts: only the module's second step marks a second factor passed: no \"mfa\" in amr")
)

// NewSession starts a session of account userID signed in by the app's own way in (amr, a provider's "ext"), at
// signedIn (when the person proved who they are there), and returns its token. Only for an account without a second
// factor: ErrSecondStepRequired for one with, which StartSecondStep signs in; ErrMFAClaimed when amr says "mfa".
func (s *Service[U]) NewSession(ctx context.Context, userID string, amr []string, signedIn time.Time) (string, error) {
	if slices.Contains(amr, amrMFA) {
		return "", ErrMFAClaimed
	}
	u, err := s.repo.GetUser(ctx, userID)
	if err != nil {
		return "", err
	}
	if s.acct(&u).MFA {
		return "", ErrSecondStepRequired
	}
	return s.startSession(ctx, userID, amr, signedIn)
}

// startSession starts a session of userID signed in the ways amr says (with "mfa" among them, its second factor is
// now), at signedIn, and returns its token.
func (s *Service[U]) startSession(ctx context.Context, userID string, amr []string, signedIn time.Time) (string, error) {
	return s.startSessionWith(ctx, Session{UserID: userID, AMR: amr, CreatedAt: signedIn})
}

// startSessionWith starts sess, its account, amr, sign-in time and what a provider said of it given, and returns its
// token.
func (s *Service[U]) startSessionWith(ctx context.Context, sess Session) (string, error) {
	if err := needClient(ctx); err != nil {
		return "", err
	}
	token := randomToken(32)
	now, c := s.now(), ClientFrom(ctx)
	sess.ID, sess.TokenHash, sess.UserAgent, sess.IP = s.opts.NewID(), HashToken(token), truncate(c.UserAgent, maxUserAgentLength), c.IP
	sess.LastUsedAt, sess.ExpiresAt = now, now.Add(SessionTTL)
	if sess.MFAAt == nil && slices.Contains(sess.AMR, amrMFA) {
		sess.MFAAt = &now
	}
	return token, s.repo.CreateSession(ctx, sess)
}

// Sessions lists the account's live sessions, most recently used first; current is the one asking.
func (s *Service[U]) Sessions(ctx context.Context, me U, current Session) ([]SessionView, error) {
	list, err := s.repo.ListSessions(ctx, s.acct(&me).ID)
	out := []SessionView{}
	for _, sess := range list {
		if s.now().Sub(sess.LastUsedAt) < IdleTTL { // idle ones are over, deleted on their next use
			out = append(out, SessionView{Session: sess, Current: sess.ID == current.ID})
		}
	}
	return out, err
}

// RevokeSession signs one of the account's other browsers out; the current one signs out instead.
func (s *Service[U]) RevokeSession(ctx context.Context, me U, current Session, id string) error {
	if id == current.ID {
		return ErrCurrentSession
	}
	a := s.acct(&me)
	if err := s.repo.DeleteSessionByID(ctx, a.ID, id); err != nil {
		return err
	}
	s.sessionsEnded(ctx, a.ID)
	s.Record(ctx, AuditEvent{Kind: AuditSessionRevoked, Email: a.Email})
	return nil
}

// RevokeOtherSessions signs the account out everywhere but here.
func (s *Service[U]) RevokeOtherSessions(ctx context.Context, me U, current Session) error {
	a := s.acct(&me)
	if err := s.endSessions(ctx, a.ID, current.TokenHash); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditOtherSessionsRevoked, Email: a.Email})
	return nil
}
