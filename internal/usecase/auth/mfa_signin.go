package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrSignInExpired is a second step that waited too long, or whose browser never had a first.
var ErrSignInExpired = domain.Coded(domain.ErrUnauthorized, "sign_in_expired", "the sign-in expired: enter your password again")

// ErrNoSecondFactor is a right password on an account none of whose second factors works on this server now: its
// passkeys alone, and passkeys off.
var ErrNoSecondFactor = domain.Coded(domain.ErrForbidden, "mfa_unavailable", "none of your second factors works on this server now: ask your admin")

// SecondStep is how a right password answers for an account with a second factor: no session yet. Token names the
// sign-in waiting for its second factor, for the browser alone to keep (a cookie, never the page); Methods are what
// can finish it ("totp", "recovery", "passkey"). Callers that don't know it see an error, and sign nobody in.
type SecondStep struct {
	Token   string
	Methods []string
}

func (*SecondStep) Error() string { return "a second factor is needed" }

// pendingSignIn is a sign-in between its password and its second factor. resetHash is the password a reset link
// chose, set once the second factor passes.
type pendingSignIn struct {
	userID    string
	amr       []string
	resetHash string
}

// secondStep starts the second step of u's sign-in, its first factor (amr) passed: the password, a reset link to
// resetHash (else ""), or an external provider. It replaces any other waiting for u, so a password can't fill the
// memory with them.
func (s *Service) secondStep(ctx context.Context, u domain.User, first, resetHash string) error {
	s.dropPending(u.ID)
	methods := s.methods(ctx, u)
	if len(methods) == 0 {
		return ErrNoSecondFactor
	}
	token := randomToken(32)
	s.pending.put(hashToken(token), pendingSignIn{userID: u.ID, amr: []string{first}, resetHash: resetHash}, s.now().Add(SecondStepTTL))
	detail := ""
	if resetHash != "" {
		detail = "reset"
	} else if first == amrExternal {
		detail = amrExternal
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignInPending, Email: u.Email, Detail: detail})
	return &SecondStep{Token: token, Methods: methods}
}

// dropPending forgets the sign-ins of userID waiting for their second factor.
func (s *Service) dropPending(userID string) {
	s.pending.drop(func(p pendingSignIn) bool { return p.userID == userID })
}

// ForgetSignIn ends the browser's sign-in waiting for its second factor (token), as it signs out.
func (s *Service) ForgetSignIn(token string) {
	s.pending.take(hashToken(token))
}

// methods are the second factors u can pass: the app's codes when the server can check them, recovery codes while
// some are left, passkeys when they are on.
func (s *Service) methods(ctx context.Context, u domain.User) []string {
	out := []string{}
	if u.TOTPSecret != "" && s.opts.Secrets != nil {
		out = append(out, "totp")
	}
	if n, err := s.repos.CountRecoveryCodes(ctx, u.ID); err == nil && n > 0 {
		out = append(out, "recovery")
	}
	if ps, err := s.repos.ListPasskeys(ctx, u.ID); err == nil && len(ps) > 0 && s.opts.Passkeys != nil {
		out = append(out, "passkey")
	}
	return out
}

// pendingUser is the account the browser's pending sign-in (token) is for.
func (s *Service) pendingUser(ctx context.Context, token string) (pendingSignIn, domain.User, error) {
	p, ok := s.pending.peek(hashToken(token))
	if !ok || token == "" {
		return pendingSignIn{}, domain.User{}, ErrSignInExpired
	}
	u, err := s.repos.GetUser(ctx, p.userID)
	if errors.Is(err, domain.ErrNotFound) {
		return pendingSignIn{}, domain.User{}, ErrSignInExpired
	}
	return p, u, err
}

// PendingMethods are how the browser's pending sign-in can finish, nil without one.
func (s *Service) PendingMethods(ctx context.Context, token string) []string {
	if _, u, err := s.pendingUser(ctx, token); err == nil {
		return s.methods(ctx, u)
	}
	return nil
}

// SecondStepOptions starts a passkey ceremony to finish the browser's pending sign-in with.
func (s *Service) SecondStepOptions(ctx context.Context, token string) (Ceremony, error) {
	_, u, err := s.pendingUser(ctx, token)
	if err != nil {
		return Ceremony{}, err
	}
	return s.mfaOptions(ctx, u)
}

// FinishSignIn passes the second factor of the browser's pending sign-in and signs in. Wrong codes count as verify
// says; the pending sign-in stays until it expires or passes.
func (s *Service) FinishSignIn(ctx context.Context, token string, p Proof) (domain.User, string, error) {
	pend, u, err := s.pendingUser(ctx, token)
	if err != nil {
		return domain.User{}, "", err
	}
	if u.BannedAt != nil {
		return domain.User{}, "", banned(u.BanReason)
	}
	method, err := s.verify(ctx, u, p)
	if err != nil {
		return domain.User{}, "", err
	}
	if _, _, ok := s.pending.take(hashToken(token)); !ok {
		return domain.User{}, "", ErrSignInExpired
	}
	if pend.resetHash != "" {
		if err := s.resetTo(ctx, u, pend.resetHash); err != nil {
			return domain.User{}, "", err
		}
	}
	_ = s.repos.DeleteExpiredSessions(ctx)
	amr := addAMR(pend.amr, method, amrMFA)
	session, err := s.newSessionWith(ctx, u.ID, amr)
	if err != nil {
		return domain.User{}, "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: u.Email, Detail: strings.Join(amr, " ")})
	return u, session, nil
}
