package auth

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

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// Login checks an email and password and returns the user and a new session token. device is the browser's device
// cookie (DeviceToken), "" for none. Two locks, counted by email whether it has an account or not, so they tell
// nothing of who has one: maxFailures wrong passwords from one network lock the email there; emailFailures from
// anywhere lock it for every browser but the account's known devices. Neither lets anyone lock the owner out of the
// browsers they use.
func (s *Service) Login(ctx context.Context, email, password, device string) (domain.User, string, error) {
	if s.opts.PasswordsOff {
		return domain.User{}, "", ErrPasswordsOff
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return domain.User{}, "", ErrWrongCredentials
	}
	net := domain.NetOf(domain.ClientFrom(ctx).IP)
	if err := s.lock(ctx, domain.AuditSignInFailed, email, net, maxFailures, lockWindow); err != nil {
		return domain.User{}, "", err
	}
	u, err := s.repos.GetUserByEmail(ctx, email)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", err
	}
	if u.ID == "" || !s.knownDevice(device, u.ID) {
		if err := s.lock(ctx, domain.AuditSignInFailed, email, "", emailFailures, emailWindow); err != nil {
			return domain.User{}, "", err
		}
	}
	if u.ID == "" {
		_ = s.hasher.Compare(s.dummyHash(), password)
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignInFailed, Email: email})
		return domain.User{}, "", ErrWrongCredentials
	}
	if u.PasswordHash == "" { // an account made by a provider: as slow as any other wrong password
		_ = s.hasher.Compare(s.dummyHash(), password)
	}
	if u.PasswordHash == "" || s.hasher.Compare(u.PasswordHash, password) != nil {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignInFailed, Email: email})
		return domain.User{}, "", ErrWrongCredentials
	}
	// Told only with the right password: the reason is theirs.
	if u.BannedAt != nil {
		return domain.User{}, "", banned(u.BanReason)
	}
	if u.MFA {
		return domain.User{}, "", s.secondStep(ctx, u, amrPassword, "")
	}
	_ = s.repos.DeleteExpiredSessions(ctx)
	token, err := s.newSession(ctx, u.ID)
	if err != nil {
		return domain.User{}, "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: email})
	return u, token, nil
}

// lock refuses, and logs, when email has limit failures of kind within window (from net, or anywhere for "").
func (s *Service) lock(ctx context.Context, kind domain.AuditKind, email, net string, limit int, window time.Duration) error {
	n, err := s.repos.Failures(ctx, kind, email, net, s.now().Add(-window))
	if err != nil {
		return err
	}
	if n < limit {
		return nil
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditLocked, Email: email})
	return ErrLocked
}

// checkCurrentPassword checks the signed-in user's current password, before a change only they may make. Wrong ones are
// counted on the account, so a stolen session can't guess it.
func (s *Service) checkCurrentPassword(ctx context.Context, me domain.User, password string) error {
	if err := s.lock(ctx, domain.AuditPasswordCheckFailed, me.Email, "", maxFailures, lockWindow); err != nil {
		return err
	}
	if s.hasher.Compare(me.PasswordHash, password) != nil {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasswordCheckFailed, Email: me.Email})
		return ErrWrongPassword
	}
	return nil
}

// DeviceToken is the device cookie of a browser user userID signed in on: it lets the right password through the
// per-email lock from that browser, for DeviceTTL. Signed, so it holds no secret and can't be made for another user.
func (s *Service) DeviceToken(userID string) string {
	exp := strconv.FormatInt(s.now().Add(DeviceTTL).Unix(), 10)
	return exp + "." + s.deviceMAC(userID, exp)
}

func (s *Service) knownDevice(token, userID string) bool {
	exp, mac, ok := strings.Cut(token, ".")
	t, err := strconv.ParseInt(exp, 10, 64)
	return ok && err == nil && s.now().Unix() < t && hmac.Equal([]byte(mac), []byte(s.deviceMAC(userID, exp)))
}

func (s *Service) deviceMAC(userID, exp string) string {
	m := hmac.New(sha256.New, s.opts.DeviceKey)
	m.Write([]byte(userID + "|" + exp))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Authenticate returns the user a session token belongs to, and the session.
func (s *Service) Authenticate(ctx context.Context, token string) (domain.User, domain.Session, error) {
	if token == "" {
		return domain.User{}, domain.Session{}, ErrSignedOut
	}
	sess, err := s.repos.GetSession(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, domain.Session{}, ErrSignedOut
	}
	if err != nil {
		return domain.User{}, domain.Session{}, err
	}
	u, err := s.repos.GetUser(ctx, sess.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, domain.Session{}, ErrSignedOut
	}
	if err != nil {
		return domain.User{}, domain.Session{}, err
	}
	// Banning deletes the sessions; this covers a ban racing a sign-in.
	if u.BannedAt != nil {
		return domain.User{}, domain.Session{}, ErrSignedOut
	}
	if s.now().Sub(sess.LastUsedAt) >= IdleTTL {
		_ = s.repos.ExpireSession(ctx, sess.TokenHash)
		return domain.User{}, domain.Session{}, ErrSignedOut
	}
	if now := s.now(); now.Sub(sess.LastUsedAt) >= touchInterval {
		ip := domain.ClientFrom(ctx).IP
		// Only informs the sessions list: not worth failing the request.
		if err := s.repos.TouchSession(ctx, sess.TokenHash, now, ip); err != nil {
			s.log.Warn("touch session", "err", err)
		}
		sess.LastUsedAt, sess.IP = now, ip
	}
	return u, sess, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repos.DeleteSession(ctx, hashToken(token))
}

// newSession starts a session signed in with a password.
func (s *Service) newSession(ctx context.Context, userID string) (string, error) {
	return s.newSessionWith(ctx, userID, []string{amrPassword})
}

// newSessionWith starts a session signed in the ways amr says; with "mfa" among them, its second factor is now.
func (s *Service) newSessionWith(ctx context.Context, userID string, amr []string) (string, error) {
	return s.createSession(ctx, userID, amr, s.now())
}

// createSession starts a session signed in the ways amr says, at signedIn (when the person proved who they are).
func (s *Service) createSession(ctx context.Context, userID string, amr []string, signedIn time.Time) (string, error) {
	token := randomToken(32)
	now, c := s.now(), domain.ClientFrom(ctx)
	sess := domain.Session{ID: ids.New(), TokenHash: hashToken(token), UserID: userID, UserAgent: truncate(c.UserAgent, maxUserAgentLength),
		IP: c.IP, CreatedAt: signedIn, LastUsedAt: now, ExpiresAt: now.Add(SessionTTL), AMR: amr}
	if slices.Contains(amr, amrMFA) {
		sess.MFAAt = &now
	}
	return token, s.repos.CreateSession(ctx, sess)
}

// SessionView is a session as its owner sees it.
type SessionView struct {
	domain.Session
	// Current is the session the list was asked from.
	Current bool `json:"current"`
}

// Sessions lists the user's live sessions, most recently used first; current is the one asking.
func (s *Service) Sessions(ctx context.Context, me domain.User, current domain.Session) ([]SessionView, error) {
	list, err := s.repos.ListSessions(ctx, me.ID)
	out := []SessionView{}
	for _, sess := range list {
		if s.now().Sub(sess.LastUsedAt) < IdleTTL { // idle ones are over, deleted on their next use
			out = append(out, SessionView{Session: sess, Current: sess.ID == current.ID})
		}
	}
	return out, err
}

// RevokeSession signs one of the user's other browsers out; the current one signs out instead.
func (s *Service) RevokeSession(ctx context.Context, me domain.User, current domain.Session, id string) error {
	if id == current.ID {
		return ErrCurrentSession
	}
	if err := s.repos.DeleteSessionByID(ctx, me.ID, id); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSessionRevoked, Email: me.Email})
	return nil
}

// RevokeOtherSessions signs the user out everywhere but here.
func (s *Service) RevokeOtherSessions(ctx context.Context, me domain.User, current domain.Session) error {
	if err := s.repos.DeleteUserSessions(ctx, me.ID, current.TokenHash); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditOtherSessionsRevoked, Email: me.Email})
	return nil
}
