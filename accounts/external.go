package accounts

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"net/url"
	"strings"
	"time"
)

// What a flow at an outside provider is for.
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
	flow                Flow
	// page is where the flow started, a path on the app: failures and the second step show there.
	page    string
	started time.Time
	// Link and confirm: the account and its session's token hash, still signed in at the end.
	userID, sessionHash string
	// Invite: its token, and the name and username given.
	invite, name, username string
}

// ExternalDone is a flow come back from its provider. Page is where it started, Next where the browser goes once it
// passed (the page, for a sign-in); a sign-in has a Session (its token) for User.
type ExternalDone[U any] struct {
	Page, Next string
	User       U
	Session    string
}

// StartExternal starts signing in through an outside provider from page (a path on the app), in the browser of
// sessionToken ("" for none). When Options.NeedsFresh says page wants a more recent sign-in than the browser's
// session, the provider is asked for the credentials again, and the sign-in refused unless it did.
func (s *Service[U]) StartExternal(ctx context.Context, providerID, page, sessionToken string) (ExternalStart, error) {
	page = localPath(page)
	fresh := false
	if s.opts.NeedsFresh != nil {
		var err error
		if fresh, err = s.opts.NeedsFresh(ctx, page, sessionToken); err != nil {
			return ExternalStart{}, err
		}
	}
	return s.startExternal(ctx, externalFlow{purpose: extSignIn, providerID: providerID, page: page, flow: Flow{Fresh: fresh}})
}

// StartExternalInvite starts accepting an invite with a provider instead of a password.
func (s *Service[U]) StartExternalInvite(ctx context.Context, providerID, token, name, username string) (ExternalStart, error) {
	if err := s.localOff(); err != nil {
		return ExternalStart{}, err
	}
	name = strings.TrimSpace(name)
	if len([]rune(name)) > MaxName {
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
func (s *Service[U]) StartLink(ctx context.Context, me U, sess Session, providerID, password string) (ExternalStart, error) {
	if err := s.ChangeFactors(ctx, me, sess, &password); err != nil {
		return ExternalStart{}, err
	}
	return s.startExternal(ctx, externalFlow{purpose: extLink, providerID: providerID, page: s.accountPage(), userID: s.acct(&me).ID,
		sessionHash: sess.TokenHash})
}

// StartConfirm has an account without a password confirm it's them: a fresh sign-in at one of its own identities,
// recorded on sess, stands in for the password for ConfirmWindow.
func (s *Service[U]) StartConfirm(ctx context.Context, me U, sess Session, providerID string) (ExternalStart, error) {
	return s.startExternal(ctx, externalFlow{purpose: extConfirm, providerID: providerID, page: s.accountPage(), userID: s.acct(&me).ID,
		sessionHash: sess.TokenHash, flow: Flow{Fresh: true}})
}

// accountPage is where the account page's own flows come back to.
func (s *Service[U]) accountPage() string { return cmp.Or(s.opts.AccountPage, "/") }

func (s *Service[U]) startExternal(ctx context.Context, f externalFlow) (ExternalStart, error) {
	if s.opts.Secrets == nil || s.opts.Providers == nil || s.opts.Federation == nil { // no key to open their secrets
		return ExternalStart{}, ErrProviderUnavailable
	}
	p, err := s.opts.Providers.GetProvider(ctx, f.providerID)
	if err != nil {
		return ExternalStart{}, err
	}
	if p.SignInOff {
		return ExternalStart{}, ErrProviderSignInOff
	}
	state := randomToken(24)
	f.flow = Flow{State: state, Nonce: randomToken(24), Verifier: randomToken(48),
		RedirectURL: s.opts.AppURL + s.opts.ProviderCallback, Fresh: f.flow.Fresh}
	to, err := s.opts.Federation.AuthURL(ctx, p, f.flow)
	if err != nil {
		s.log.Warn("provider", "issuer", p.Issuer, "err", err)
		return ExternalStart{}, ErrProviderUnavailable
	}
	f.started = s.now()
	s.externals.put(HashToken(state), f, f.started.Add(ExternalFlowTTL))
	return ExternalStart{URL: to, State: state}, nil
}

// FinishExternal ends the flow the provider sent the browser back with (response, its query), the browser's cookie
// holding cookieState. Page and Next are set whatever happens; a sign-in finding a second factor returns
// *SecondStep. Refusals are audited.
func (s *Service[U]) FinishExternal(ctx context.Context, cookieState string, response url.Values) (ExternalDone[U], error) {
	if err := needClient(ctx); err != nil {
		return ExternalDone[U]{Page: "/", Next: "/"}, err
	}
	state := response.Get("state")
	f, _, ok := s.externals.take(HashToken(state))
	if !ok || state == "" { // anyone can send one: not audited, the app's limiter counts it
		return ExternalDone[U]{Page: "/", Next: "/"}, ErrExternalExpired
	}
	done := ExternalDone[U]{Page: f.page, Next: "/"}
	if f.purpose != extInvite {
		done.Next = f.page
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(cookieState)) != 1 {
		return done, s.refused(ctx, "", "", ErrExternalExpired)
	}
	p, err := s.opts.Providers.GetProvider(ctx, f.providerID)
	if errors.Is(err, ErrNotFound) { // removed meanwhile
		return done, s.refused(ctx, "", "", ErrExternalExpired)
	}
	if err != nil {
		return done, err
	}
	if p.SignInOff { // turned off meanwhile
		return done, s.refused(ctx, p.Name, "", ErrProviderSignInOff)
	}
	id, err := s.claims(ctx, p, f, response)
	switch {
	case err != nil:
	case f.purpose == extLink:
		done.User, err = s.link(ctx, p, f, id)
	case f.purpose == extInvite:
		done.User, done.Session, err = s.acceptExternalInvite(ctx, p, f, id)
	case f.purpose == extConfirm:
		done.User, err = s.confirm(ctx, p, f, id)
	default:
		done.User, done.Session, err = s.signInWith(ctx, p, id)
	}
	if errors.Is(err, ErrProviderGone) { // removed since GetProvider: nothing was written
		err = ErrExternalExpired
	}
	return done, s.refused(ctx, p.Name, id.Email, err)
}

// claims redeems the response at p and checks the sign-in is as fresh as the flow asked.
func (s *Service[U]) claims(ctx context.Context, p Provider, f externalFlow, response url.Values) (Identity, error) {
	if s.opts.Secrets == nil {
		return Identity{}, ErrProviderUnavailable
	}
	secret, err := s.opts.Secrets.Open(p.ClientSecret)
	if err != nil {
		s.log.Error("a provider's secret doesn't open: is "+s.keyName("the key")+" the one it was sealed with?", "provider", p.Name, "err", err)
		return Identity{}, ErrProviderUnavailable
	}
	id, err := s.opts.Federation.Finish(ctx, p, string(secret), f.flow, response)
	if err != nil {
		s.log.Warn("provider sign-in", "provider", p.Name, "err", err)
		if errors.Is(err, ErrProviderRefused) {
			return id, ErrProviderRefused
		}
		return id, ErrProviderUnavailable
	}
	if f.flow.Fresh {
		if id.AuthTime.IsZero() || id.AuthTime.Before(f.started.Add(-externalFreshness)) {
			return id, ErrExternalNotFresh
		}
		// This flow's sign-in: it starts now, after the app's request, whatever the provider's clock and rounding.
		id.AuthTime = s.now()
	}
	return id, nil
}

// refused audits err when it is a refusal the person sees (a coded error), and returns it.
func (s *Service[U]) refused(ctx context.Context, provider, email string, err error) error {
	var ce *Error
	if errors.As(err, &ce) {
		detail := ce.Code
		if provider != "" {
			detail = provider + ": " + detail
		}
		s.Record(ctx, AuditEvent{Kind: AuditExternalRefused, Email: email, Detail: detail})
	}
	return err
}

// localPath keeps p if it is a path on the app, so a sign-in can't be made to land elsewhere. Browsers read a
// backslash as a slash and drop tabs and newlines, so /\x and /<tab>/x would go to host x: none of them passes.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") ||
		strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
		return "/"
	}
	return p
}
