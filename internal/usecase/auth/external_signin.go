package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

const (
	// ExternalCallbackPath is where providers send the browser back: admins register AppURL+ExternalCallbackPath as
	// the redirect URI.
	ExternalCallbackPath = "/api/auth/external/callback"
	// externalFlowTTL bounds the time spent at the provider.
	externalFlowTTL = 10 * time.Minute
	// externalFreshness is how long before a fresh sign-in started the provider's credentials may have been given
	// (clock skew between it and kipitid).
	externalFreshness = time.Minute
	// amrExternal is a sign-in through an external provider. RFC 8176 has no value for it; "ext" says it isn't one of
	// kipitid's own factors, and never counts as a second one.
	amrExternal = "ext"
	// appSignIn resumes an app's sign-in request once signed in (delivery/oidc's login route).
	appSignIn = "/oidc/login?id="
)

var (
	ErrExternalExpired         = domain.Coded(domain.ErrUnauthorized, "external_expired", "this sign-in expired or was started in another browser: start again")
	ErrProviderRefused         = domain.Coded(domain.ErrUnauthorized, "provider_refused", "the provider refused the sign-in")
	ErrExternalNotLinked       = domain.Coded(domain.ErrUnauthorized, "external_not_linked", "no account here is linked to this one: sign in another way and link it from your account, or ask for an invite")
	ErrExternalUnverified      = domain.Coded(domain.ErrForbidden, "external_unverified", "the provider didn't confirm this email: no account is made from it")
	ErrExternalDomain          = domain.Coded(domain.ErrForbidden, "external_domain", "accounts aren't made for this email's domain")
	ErrExternalEmailTaken      = domain.Coded(domain.ErrConflict, "external_email_taken", "an account uses this email: sign in to it, then link the provider from your account")
	ErrExternalLinkedElsewhere = domain.Coded(domain.ErrConflict, "external_linked_elsewhere", "this account at the provider is linked to another kipitid account")
	ErrExternalNotFresh        = domain.Coded(domain.ErrUnauthorized, "external_not_fresh", "the provider didn't ask for your credentials again: sign out of it and retry")
	ErrLastSignIn              = domain.Coded(domain.ErrConflict, "last_sign_in", "it's how you sign in: set a password or link another first")
)

// What a flow is for.
const (
	extSignIn  = "sign-in"
	extLink    = "link"    // link the identity to the signed-in account
	extInvite  = "invite"  // create the invited account, linked to the identity
	extConfirm = "confirm" // an account without a password confirms it's them (confirmIdentity)
)

// externalFlow is a sign-in at a provider between its two requests, kept by its state's hash: the browser that
// started it holds the state in a cookie, so a link carrying someone else's code signs no one in.
type externalFlow struct {
	purpose, providerID string
	flow                domain.ExternalFlow
	// page is where the flow started, a path on kipitid: failures and the second step show there.
	page    string
	started time.Time
	// Link: the account and its session's token hash, still signed in at the end.
	userID, sessionHash string
	// Invite: its token, and the name and username given.
	invite, name, username string
}

// ExternalStart is where to send the browser; State goes in its cookie.
type ExternalStart struct {
	URL   string `json:"url"`
	State string `json:"-"`
}

// ExternalDone is a flow come back from its provider. Page is where it started, Next where the browser goes once it
// passed; a sign-in has a Session (its token) for User.
type ExternalDone struct {
	Page, Next string
	User       domain.User
	Session    string
}

// StartExternal starts signing in through a provider from page, in the browser of sessionToken ("" for none). When
// page resumes an app's request wanting a more recent sign-in than the browser's session, the provider is asked for
// the credentials again, and the sign-in refused unless it did.
func (s *Service) StartExternal(ctx context.Context, providerID, page, sessionToken string) (ExternalStart, error) {
	page = localPath(page)
	fresh, err := s.needsFresh(ctx, page, sessionToken)
	if err != nil {
		return ExternalStart{}, err
	}
	return s.startExternal(ctx, externalFlow{purpose: extSignIn, providerID: providerID, page: page,
		flow: domain.ExternalFlow{Fresh: fresh}})
}

// needsFresh is whether the app request page resumes (?authRequest=) wants a sign-in more recent than the session of
// sessionToken: prompt=login or max_age. The browser has no say.
func (s *Service) needsFresh(ctx context.Context, page, sessionToken string) (bool, error) {
	u, err := url.Parse(page)
	id := ""
	if err == nil {
		id = u.Query().Get("authRequest")
	}
	if id == "" {
		return false, nil
	}
	r, err := s.repos.GetAuthRequest(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) {
		return false, nil // nothing to resume: the sign-in lands on kipitid
	}
	if err != nil || r.MaxAge == nil {
		return false, err
	}
	if _, sess, err := s.Authenticate(ctx, sessionToken); err == nil {
		return !r.SignedInRecently(sess.CreatedAt, s.now()), nil
	}
	return true, nil // no session: whoever signs in now must be fresh
}

// StartExternalInvite starts accepting an invite with a provider instead of a password.
func (s *Service) StartExternalInvite(ctx context.Context, providerID, token, name, username string) (ExternalStart, error) {
	name = strings.TrimSpace(name)
	if len([]rune(name)) > accounts.MaxName {
		return ExternalStart{}, ErrNameTooLong
	}
	username, err := s.Username(username)
	if err != nil {
		return ExternalStart{}, err
	}
	return s.startExternal(ctx, externalFlow{purpose: extInvite, providerID: providerID, invite: token, name: name, username: username,
		page: "/invite#token=" + url.QueryEscape(token)})
}

// StartLink starts linking an identity at a provider to the signed-in account, as changing a second factor does: with
// the password when the account has one, and its second factor lately when it has one.
func (s *Service) StartLink(ctx context.Context, me domain.User, sess domain.Session, providerID, password string) (ExternalStart, error) {
	if err := s.ChangeFactors(ctx, me, sess, &password); err != nil {
		return ExternalStart{}, err
	}
	return s.startExternal(ctx, externalFlow{purpose: extLink, providerID: providerID, page: "/", userID: me.ID,
		sessionHash: sess.TokenHash})
}

func (s *Service) startExternal(ctx context.Context, f externalFlow) (ExternalStart, error) {
	if s.opts.Secrets == nil {
		return ExternalStart{}, ErrProviderUnavailable
	}
	p, err := s.repos.GetProvider(ctx, f.providerID)
	if err != nil {
		return ExternalStart{}, err
	}
	if p.SignInOff {
		return ExternalStart{}, ErrProviderSignInOff
	}
	state := randomToken(24)
	f.flow = domain.ExternalFlow{State: state, Nonce: randomToken(24), Verifier: randomToken(48),
		RedirectURL: s.opts.AppURL + ExternalCallbackPath, Fresh: f.flow.Fresh}
	to, err := s.opts.Federation.AuthURL(ctx, p, f.flow)
	if err != nil {
		s.log.Warn("provider", "issuer", p.Issuer, "err", err)
		return ExternalStart{}, ErrProviderUnavailable
	}
	f.started = s.now()
	s.externals.put(accounts.HashToken(state), f, f.started.Add(externalFlowTTL))
	return ExternalStart{URL: to, State: state}, nil
}

// FinishExternal ends the flow the provider sent the browser back with (response, its query), the browser's cookie
// holding cookieState. Page and Next are set whatever happens; a sign-in finding a second factor returns
// *SecondStep. Refusals are audited.
func (s *Service) FinishExternal(ctx context.Context, cookieState string, response url.Values) (ExternalDone, error) {
	state := response.Get("state")
	f, _, ok := s.externals.take(accounts.HashToken(state))
	if !ok || state == "" { // anyone can send one: not audited, the callback's limiter counts it
		return ExternalDone{Page: "/", Next: "/"}, ErrExternalExpired
	}
	done := ExternalDone{Page: f.page, Next: "/"}
	if f.purpose == extSignIn {
		done.Next = resume(f.page)
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(cookieState)) != 1 {
		return done, s.refused(ctx, "", "", ErrExternalExpired)
	}
	p, err := s.repos.GetProvider(ctx, f.providerID)
	if domain.IsKind(err, domain.ErrNotFound) { // removed meanwhile
		return done, s.refused(ctx, "", "", ErrExternalExpired)
	}
	if err != nil {
		return done, err
	}
	if p.SignInOff { // turned off meanwhile
		return done, s.refused(ctx, p.Name, "", ErrProviderSignInOff)
	}
	c, err := s.claims(ctx, p, f, response)
	switch {
	case err != nil:
	case f.purpose == extLink:
		done.User, err = s.link(ctx, p, f, c)
	case f.purpose == extInvite:
		done.User, done.Session, err = s.acceptExternalInvite(ctx, p, f, c)
	case f.purpose == extConfirm:
		done.User, err = s.confirm(ctx, p, f, c)
	default:
		done.User, done.Session, err = s.externalSignIn(ctx, p, c)
	}
	if errors.Is(err, domain.ErrProviderGone) { // removed since GetProvider: nothing was written
		err = ErrExternalExpired
	}
	return done, s.refused(ctx, p.Name, c.Email, err)
}

// claims redeems the response at p and checks the sign-in is as fresh as the flow asked.
func (s *Service) claims(ctx context.Context, p domain.ExternalProvider, f externalFlow, response url.Values) (domain.ExternalClaims, error) {
	if s.opts.Secrets == nil {
		return domain.ExternalClaims{}, ErrProviderUnavailable
	}
	secret, err := s.opts.Secrets.Open(p.ClientSecret)
	if err != nil {
		s.log.Error("a provider's secret doesn't open: is KIPITID_SECRET_KEY the one it was sealed with?", "provider", p.Name, "err", err)
		return domain.ExternalClaims{}, ErrProviderUnavailable
	}
	c, err := s.opts.Federation.Finish(ctx, p, string(secret), f.flow, response)
	if err != nil {
		s.log.Warn("provider sign-in", "provider", p.Name, "err", err)
		if errors.Is(err, domain.ErrProviderRefused) {
			return c, ErrProviderRefused
		}
		return c, ErrProviderUnavailable
	}
	if f.flow.Fresh {
		if c.AuthTime.IsZero() || c.AuthTime.Before(f.started.Add(-externalFreshness)) {
			return c, ErrExternalNotFresh
		}
		// This flow's sign-in: it starts now, after the app's request, whatever the provider's clock and rounding.
		c.AuthTime = s.now()
	}
	return c, nil
}

// refused audits err when it is a refusal the person sees (a coded error), and returns it.
func (s *Service) refused(ctx context.Context, provider, email string, err error) error {
	var ce *domain.Error
	if errors.As(err, &ce) {
		detail := ce.Code
		if provider != "" {
			detail = provider + ": " + detail
		}
		s.Record(ctx, domain.AuditEvent{Kind: domain.AuditExternalRefused, Email: email, Detail: detail})
	}
	return err
}

// externalSignIn signs in the account the identity is linked to, or makes one when p's policy says so.
func (s *Service) externalSignIn(ctx context.Context, p domain.ExternalProvider, c domain.ExternalClaims) (domain.User, string, error) {
	i, err := s.repos.GetIdentity(ctx, p.Issuer, c.Subject)
	if domain.IsKind(err, domain.ErrNotFound) {
		return s.createExternal(ctx, p, c)
	}
	if err != nil {
		return domain.User{}, "", err
	}
	u, err := s.repos.GetUser(ctx, i.UserID)
	if err != nil {
		return domain.User{}, "", err
	}
	if u.BannedAt != nil {
		return domain.User{}, "", accounts.Banned(u.BanReason)
	}
	if err := s.repos.IdentityUsed(ctx, i.ID, c.Email, s.now()); err != nil {
		s.log.Warn("identity used", "err", err)
	}
	return s.externalSession(ctx, u, p, c.AuthTime)
}

// createExternal makes an account for someone unknown, from an email the provider verified, of its domains. An
// account with that email is never linked this way: its owner links the provider while signed in to it.
func (s *Service) createExternal(ctx context.Context, p domain.ExternalProvider, c domain.ExternalClaims) (domain.User, string, error) {
	if p.Policy != domain.ExternalCreate {
		return domain.User{}, "", ErrExternalNotLinked
	}
	email, err := accounts.NormalizeEmail(c.Email)
	if err != nil || !c.EmailVerified {
		return domain.User{}, "", ErrExternalUnverified
	}
	if _, host, _ := strings.Cut(email, "@"); len(p.Domains) > 0 && !slices.Contains(p.Domains, host) {
		return domain.User{}, "", ErrExternalDomain
	}
	if _, err := s.repos.GetUserByEmail(ctx, email); err == nil {
		return domain.User{}, "", ErrExternalEmailTaken
	} else if !domain.IsKind(err, domain.ErrNotFound) {
		return domain.User{}, "", err
	}
	name := strings.TrimSpace(c.Name)
	if r := []rune(name); len(r) > accounts.MaxName {
		name = string(r[:accounts.MaxName])
	}
	verified := s.now()
	u := domain.User{Account: accounts.Account{Email: email, EmailVerifiedAt: &verified, Name: name}}
	u.Username, _ = s.Username(c.Username) // the provider's when it's one, else none: its owner picks one later
	ext := domain.ExternalIdentity{Issuer: p.Issuer, Subject: c.Subject, Email: c.Email}
	created, err := s.repos.CreateExternalUser(ctx, u, ext)
	if errors.Is(err, domain.ErrUsernameTaken) {
		u.Username = ""
		created, err = s.repos.CreateExternalUser(ctx, u, ext)
	}
	u = created
	if domain.IsKind(err, domain.ErrConflict) {
		return domain.User{}, "", ErrExternalEmailTaken
	}
	if err != nil {
		return domain.User{}, "", err
	}
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditRegistered, Email: u.Email, Detail: p.Name})
	return s.externalSession(ctx, u, p, c.AuthTime)
}

// externalSession signs u in through p: the provider stands in for the password, so an account with a second factor
// passes it next. The session dates from when the person signed in there, so an app's max_age counts from then.
func (s *Service) externalSession(ctx context.Context, u domain.User, p domain.ExternalProvider, authTime time.Time) (domain.User, string, error) {
	if u.MFA {
		return domain.User{}, "", s.StartSecondStep(ctx, u, amrExternal)
	}
	at := s.now()
	switch {
	case authTime.IsZero():
		// It didn't say when the person gave their credentials: as long ago as a session lasts, so no app's max_age
		// takes this sign-in for a recent one.
		at = at.Add(-SessionTTL)
	case authTime.Before(at):
		at = authTime
	}
	_ = s.repos.DeleteExpiredSessions(ctx)
	token, err := s.NewSession(ctx, u.ID, []string{amrExternal}, at)
	if err != nil {
		return domain.User{}, "", err
	}
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: u.Email, Detail: amrExternal + " " + p.Name})
	return u, token, nil
}

// flowUser is the account that started f, still signed in in the session it started from.
func (s *Service) flowUser(ctx context.Context, f externalFlow) (domain.User, error) {
	sess, err := s.repos.GetSession(ctx, f.sessionHash)
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && sess.UserID != f.userID {
		return domain.User{}, ErrExternalExpired
	}
	if err != nil {
		return domain.User{}, err
	}
	return s.repos.GetUser(ctx, f.userID)
}

// link links the identity to the account that started the flow, still signed in.
func (s *Service) link(ctx context.Context, p domain.ExternalProvider, f externalFlow, c domain.ExternalClaims) (domain.User, error) {
	u, err := s.flowUser(ctx, f)
	if err != nil {
		return domain.User{}, err
	}
	if i, err := s.repos.GetIdentity(ctx, p.Issuer, c.Subject); err == nil {
		if i.UserID == u.ID {
			return u, nil
		}
		return domain.User{}, ErrExternalLinkedElsewhere
	} else if !domain.IsKind(err, domain.ErrNotFound) {
		return domain.User{}, err
	}
	_, err = s.repos.LinkIdentity(ctx, domain.ExternalIdentity{UserID: u.ID, Issuer: p.Issuer, Subject: c.Subject, Email: c.Email})
	if domain.IsKind(err, domain.ErrConflict) {
		return domain.User{}, ErrExternalLinkedElsewhere
	}
	if err != nil {
		return domain.User{}, err
	}
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditExternalLinked, Email: u.Email, Detail: p.Name})
	return u, nil
}

// acceptExternalInvite creates the invited account, with no password, linked to the identity, and signs it in.
func (s *Service) acceptExternalInvite(ctx context.Context, p domain.ExternalProvider, f externalFlow, c domain.ExternalClaims) (domain.User, string, error) {
	if _, err := s.repos.GetIdentity(ctx, p.Issuer, c.Subject); err == nil {
		return domain.User{}, "", ErrExternalLinkedElsewhere
	} else if !domain.IsKind(err, domain.ErrNotFound) {
		return domain.User{}, "", err
	}
	u, err := s.repos.AcceptExternalInvite(ctx, accounts.HashToken(f.invite),
		domain.User{Account: accounts.Account{Name: f.name, Username: f.username}}, domain.ExternalIdentity{Issuer: p.Issuer, Subject: c.Subject, Email: c.Email})
	switch {
	case domain.IsKind(err, domain.ErrNotFound):
		return domain.User{}, "", ErrInvalidInvite
	case errors.Is(err, domain.ErrUsernameTaken):
		return domain.User{}, "", err
	case domain.IsKind(err, domain.ErrConflict):
		return domain.User{}, "", ErrEmailTaken
	case err != nil:
		return domain.User{}, "", err
	}
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditInviteAccepted, Email: u.Email, Detail: p.Name})
	return s.externalSession(ctx, u, p, c.AuthTime)
}

// resume is where a sign-in from page lands: back to the app that sent the browser (?authRequest=), else page.
func resume(page string) string {
	if u, err := url.Parse(page); err == nil && u.Query().Get("authRequest") != "" {
		return appSignIn + url.QueryEscape(u.Query().Get("authRequest"))
	}
	return page
}

// localPath keeps p if it is a path on kipitid, so a sign-in can't be made to land elsewhere. Browsers read a
// backslash as a slash and drop tabs and newlines, so /\x and /<tab>/x would go to host x: none of them passes.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") ||
		strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
		return "/"
	}
	return p
}
