package auth

import (
	"context"
	"net/url"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// The flows at the outside providers are the accounts module's (signing in, linking, invites, confirming): kipitid
// adds where the browser goes once signed in, back to the app that sent it, and how recent a sign-in that app wants.

const (
	// ExternalCallbackPath is where providers send the browser back: admins register AppURL+ExternalCallbackPath as
	// the redirect URI.
	ExternalCallbackPath = "/api/auth/external/callback"
	// appSignIn resumes an app's sign-in request once signed in (delivery/oidc's login route).
	appSignIn = "/oidc/login?id="
)

type (
	ExternalStart = accounts.ExternalStart
	ExternalDone  = accounts.ExternalDone[domain.User]
	Identities    = accounts.Identities
	IdentityView  = accounts.IdentityView
)

// FinishExternal is the module's, a sign-in landing back in the app whose request it started from.
func (s *Service) FinishExternal(ctx context.Context, cookieState string, response url.Values) (ExternalDone, error) {
	done, err := s.Service.FinishExternal(ctx, cookieState, response)
	done.Next = resume(done.Next)
	return done, err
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

// resume is where a sign-in from page lands: back to the app that sent the browser (?authRequest=), else page.
func resume(page string) string {
	if u, err := url.Parse(page); err == nil && u.Query().Get("authRequest") != "" {
		return appSignIn + url.QueryEscape(u.Query().Get("authRequest"))
	}
	return page
}
