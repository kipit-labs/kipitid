package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// Login checks an email and password and returns the user and a new session token. After maxFailures wrong
// passwords within lockWindow the account is locked, whoever asks and from wherever, until the window has passed or
// the password is reset.
func (s *Service) Login(ctx context.Context, email, password string) (domain.User, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	// Counted by email, known or not, so the lock tells nothing of who has an account.
	n, err := s.repos.FailedSignIns(ctx, email, s.now().Add(-lockWindow))
	if err != nil {
		return domain.User{}, "", err
	}
	if n >= maxFailures {
		return domain.User{}, "", ErrLocked
	}
	u, err := s.repos.GetUserByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		_ = s.hasher.Compare(s.dummyHash(), password)
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignInFailed, Email: email})
		return domain.User{}, "", ErrWrongCredentials
	}
	if err != nil {
		return domain.User{}, "", err
	}
	if s.hasher.Compare(u.PasswordHash, password) != nil {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignInFailed, Email: email})
		return domain.User{}, "", ErrWrongCredentials
	}
	// Told only with the right password: the reason is theirs.
	if u.BannedAt != nil {
		return domain.User{}, "", banned(u.BanReason)
	}
	_ = s.repos.DeleteExpiredSessions(ctx)
	token, err := s.newSession(ctx, u.ID)
	if err != nil {
		return domain.User{}, "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: email})
	return u, token, nil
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

func (s *Service) newSession(ctx context.Context, userID string) (string, error) {
	token := randomToken(32)
	now, c := s.now(), domain.ClientFrom(ctx)
	err := s.repos.CreateSession(ctx, domain.Session{ID: ids.New(), TokenHash: hashToken(token), UserID: userID,
		UserAgent: truncate(c.UserAgent, maxUserAgentLength), IP: c.IP, CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(SessionTTL)})
	return token, err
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
	out := make([]SessionView, len(list))
	for i, sess := range list {
		out[i] = SessionView{Session: sess, Current: sess.ID == current.ID}
	}
	return out, err
}

// RevokeSession signs one of the user's other browsers out; the current one signs out instead.
func (s *Service) RevokeSession(ctx context.Context, me domain.User, current domain.Session, id string) error {
	if id == current.ID {
		return ErrCurrentSession
	}
	return s.repos.DeleteSessionByID(ctx, me.ID, id)
}

// RevokeOtherSessions signs the user out everywhere but here.
func (s *Service) RevokeOtherSessions(ctx context.Context, me domain.User, current domain.Session) error {
	return s.repos.DeleteUserSessions(ctx, me.ID, current.TokenHash)
}
