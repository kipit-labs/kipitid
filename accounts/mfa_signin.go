package accounts

import (
	"context"
	"errors"
	"strings"
)

// SecondStep is how a right first factor answers for an account with a second factor: no session yet. Token names
// the sign-in waiting for its second factor, for the browser alone to keep (a cookie, never the page); Methods are
// what can finish it ("totp", "recovery", "passkey"). Callers that don't know it see an error, and sign nobody in.
type SecondStep struct {
	Token   string
	Methods []string
}

func (*SecondStep) Error() string { return "a second factor is needed" }

// pendingSignIn is a sign-in between its first factor and its second. resetHash is the password a reset link chose,
// set once the second factor passes.
type pendingSignIn struct {
	userID    string
	amr       []string
	resetHash string
	// provider is what a provider said at the first step, for the session; it may hand the account over (LinkHome).
	provider *providerSession
}

// StartSecondStep starts the second step of u's sign-in, its first factor passed (first, its amr: the app's own way
// in, a provider), and returns the *SecondStep to answer with, or why it can't.
func (s *Service[U]) StartSecondStep(ctx context.Context, u U, first string) error {
	return s.secondStep(ctx, u, first, "", nil)
}

// secondStep starts the second step of u's sign-in after first, or after a reset link to resetHash. It replaces any
// other waiting for u, so a password can't fill the memory with them.
func (s *Service[U]) secondStep(ctx context.Context, u U, first, resetHash string, provider *providerSession) error {
	a := s.acct(&u)
	s.dropPending(a.ID)
	methods := s.methods(ctx, a)
	if len(methods) == 0 {
		return ErrNoSecondFactor
	}
	token := randomToken(32)
	s.pending.put(HashToken(token), pendingSignIn{userID: a.ID, amr: []string{first}, resetHash: resetHash, provider: provider}, s.now().Add(SecondStepTTL))
	detail := ""
	if resetHash != "" {
		detail = "reset"
	} else if first != amrPassword {
		detail = first
	}
	s.Record(ctx, AuditEvent{Kind: AuditSignInPending, Email: a.Email, Detail: detail})
	return &SecondStep{Token: token, Methods: methods}
}

// dropPending forgets the sign-ins of userID waiting for their second factor.
func (s *Service[U]) dropPending(userID string) {
	s.pending.drop(func(p pendingSignIn) bool { return p.userID == userID })
}

// ForgetSignIn ends the browser's sign-in waiting for its second factor (token), as it signs out.
func (s *Service[U]) ForgetSignIn(token string) {
	s.pending.take(HashToken(token))
}

// methods are the second factors a can pass: the app's codes when the server can check them, recovery codes while
// some are left, passkeys when they are on.
func (s *Service[U]) methods(ctx context.Context, a *Account) []string {
	out := []string{}
	if a.TOTPSecret != "" && s.opts.Secrets != nil {
		out = append(out, "totp")
	}
	if n, err := s.repo.CountRecoveryCodes(ctx, a.ID); err == nil && n > 0 {
		out = append(out, "recovery")
	}
	if ps, err := s.repo.ListPasskeys(ctx, a.ID); err == nil && len(ps) > 0 && s.opts.Passkeys != nil {
		out = append(out, "passkey")
	}
	return out
}

// pendingUser is the account the browser's pending sign-in (token) is for.
func (s *Service[U]) pendingUser(ctx context.Context, token string) (pendingSignIn, U, error) {
	var none U
	p, ok := s.pending.peek(HashToken(token))
	if !ok || token == "" {
		return pendingSignIn{}, none, ErrSignInExpired
	}
	u, err := s.repo.GetUser(ctx, p.userID)
	if errors.Is(err, ErrNotFound) {
		return pendingSignIn{}, none, ErrSignInExpired
	}
	return p, u, err
}

// PendingMethods are how the browser's pending sign-in can finish, nil without one.
func (s *Service[U]) PendingMethods(ctx context.Context, token string) []string {
	if _, u, err := s.pendingUser(ctx, token); err == nil {
		return s.methods(ctx, s.acct(&u))
	}
	return nil
}

// SecondStepOptions starts a passkey ceremony to finish the browser's pending sign-in with.
func (s *Service[U]) SecondStepOptions(ctx context.Context, token string) (Ceremony, error) {
	_, u, err := s.pendingUser(ctx, token)
	if err != nil {
		return Ceremony{}, err
	}
	return s.mfaOptions(ctx, s.acct(&u).ID)
}

// FinishSignIn passes the second factor of the browser's pending sign-in and signs in. Wrong codes count as verify
// says; the pending sign-in stays until it expires or passes.
func (s *Service[U]) FinishSignIn(ctx context.Context, token string, p Proof) (U, string, error) {
	var none U
	pend, u, err := s.pendingUser(ctx, token)
	if err != nil {
		return none, "", err
	}
	a := s.acct(&u)
	if a.BannedAt != nil {
		return none, "", Banned(a.BanReason)
	}
	signedIn := s.now()
	if pv := pend.provider; pv != nil && pv.home {
		if err := s.homeRefuses(u, pv.id); err != nil {
			s.pending.take(HashToken(token))
			return none, "", s.refused(ctx, s.home().Name, a.Email, err)
		}
		signedIn = s.signedInAt(pv.id.AuthTime)
	}
	method, err := s.verify(ctx, a, p)
	if err != nil {
		return none, "", err
	}
	if _, _, ok := s.pending.take(HashToken(token)); !ok {
		return none, "", ErrSignInExpired
	}
	if pend.resetHash != "" {
		if err := s.resetTo(ctx, a, pend.resetHash); err != nil {
			return none, "", err
		}
	}
	if pv := pend.provider; pv != nil && pv.link != nil {
		return s.linkHeld(ctx, s.home(), u, pv.id, *pv.link)
	}
	_ = s.repo.DeleteExpiredSessions(ctx)
	amr := addAMR(pend.amr, method, amrMFA)
	var id Identity
	home := false
	if pend.provider != nil {
		id, home = pend.provider.id, pend.provider.home
	}
	session, err := s.startProviderSession(ctx, a.ID, amr, signedIn, id, home)
	if err != nil {
		return none, "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSignIn, Email: a.Email, Detail: strings.Join(amr, " ")})
	return u, session, nil
}
