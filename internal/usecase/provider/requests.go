package provider

import (
	"cmp"
	"context"
	"crypto/subtle"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// NewAuthRequest stores an app's request to sign someone in, from the browser holding the random value browser.
// The protocol library checked the client, the exact redirect URI and the response type; the rules here are
// kipitid's own: PKCE S256 always.
func (s *Service) NewAuthRequest(ctx context.Context, r domain.AuthRequest, challengeMethod, browser string) (domain.AuthRequest, error) {
	if r.CodeChallenge == "" || challengeMethod != "S256" {
		return domain.AuthRequest{}, ErrPKCERequired
	}
	if browser == "" {
		return domain.AuthRequest{}, errNoBrowser
	}
	if len(r.State) > maxParam || len(r.Nonce) > maxParam || !pkceChallenge.MatchString(r.CodeChallenge) {
		return domain.AuthRequest{}, ErrRequestTooBig
	}
	if _, err := s.Client(ctx, r.ClientID); err != nil {
		return domain.AuthRequest{}, err
	}
	now := s.now()
	// Abandoned requests go as new ones come: nothing else needs them gone sooner.
	if err := s.repos.DeleteAuthRequestsBefore(ctx, now.Add(-AuthRequestTTL)); err != nil {
		return domain.AuthRequest{}, err
	}
	if n, err := s.repos.CountAuthRequests(ctx); err != nil || n >= MaxPendingRequests {
		return domain.AuthRequest{}, cmp.Or(err, ErrBusy)
	}
	r.Scopes = slices.Compact(slices.Sorted(slices.Values(r.Scopes)))
	r.ID, r.CreatedAt, r.UserID, r.CodeHash, r.BrowserHash = ids.New(), now, "", "", hashCode(browser)
	return r, s.repos.CreateAuthRequest(ctx, r)
}

// pkceChallenge is RFC 7636's code_challenge: 43 to 128 unreserved characters (S256 makes 43).
var pkceChallenge = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// AuthRequest returns a request still waiting for its sign-in or its code, to the browser that made it: another
// one, whose user would sign in to someone else's request, is told it's gone.
func (s *Service) AuthRequest(ctx context.Context, id, browser string) (domain.AuthRequest, error) {
	r, err := s.repos.GetAuthRequest(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && (s.now().Sub(r.CreatedAt) >= AuthRequestTTL || browser == "" ||
		subtle.ConstantTimeCompare([]byte(r.BrowserHash), []byte(hashCode(browser))) != 1) {
		return domain.AuthRequest{}, ErrRequestGone
	}
	return r, err
}

// Complete signs u in to the app of request id, made by browser, with their session sess: once per request. The
// session was authenticated by auth.Authenticate, which turns banned users and ended sessions away.
func (s *Service) Complete(ctx context.Context, id, browser string, u domain.User, sess domain.Session) (domain.AuthRequest, error) {
	r, err := s.AuthRequest(ctx, id, browser)
	if err != nil {
		return domain.AuthRequest{}, err
	}
	if u.BannedAt != nil {
		return domain.AuthRequest{}, ErrUserGone
	}
	c, err := s.Client(ctx, r.ClientID)
	if err != nil {
		return domain.AuthRequest{}, err
	}
	if !c.Allows(u.Groups) {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditAppRefused, Email: u.Email, Detail: c.ID})
		return domain.AuthRequest{}, ErrRestricted
	}
	if !s.Fresh(r, sess) {
		return domain.AuthRequest{}, ErrSignInAgain
	}
	if c.MFA && !slices.Contains(Methods(sess), "mfa") {
		return domain.AuthRequest{}, ErrMFARequired
	}
	if err := s.consented(ctx, c, r, u); err != nil {
		return domain.AuthRequest{}, err
	}
	amr := Methods(sess)
	err = s.repos.CompleteAuthRequest(ctx, id, u.ID, sess.ID, sess.CreatedAt, amr)
	if domain.IsKind(err, domain.ErrNotFound) {
		return domain.AuthRequest{}, ErrRequestGone
	}
	r.UserID, r.SessionID, r.AuthTime, r.AMR = u.ID, sess.ID, sess.CreatedAt, amr
	return r, err
}

// Fresh reports whether sess signed in recently enough for r: for this very request, or within its max_age.
func (s *Service) Fresh(r domain.AuthRequest, sess domain.Session) bool {
	return r.SignedInRecently(sess.CreatedAt, s.now())
}

// Methods is how the session's user signed in, as RFC 8176 values for the amr claim: pwd, then otp (authenticator
// app or recovery code) or hwk / swk (a passkey on one device / synced), and mfa once a second factor passed. A
// passkey alone is [hwk mfa]. Sessions from before kipitid recorded it signed in with a password.
func Methods(sess domain.Session) []string {
	if len(sess.AMR) == 0 {
		return []string{"pwd"}
	}
	return sess.AMR
}

// The acr claim: how strongly the user signed in, from the amr kept on the request.
const (
	ACRMFA      = "kipitid:mfa"      // a second factor passed: a passkey, or a password and a code
	ACRPassword = "kipitid:password" // a password alone
	ACRExternal = "kipitid:external" // an external provider alone (amr "ext"), which kipitid can't vouch for
)

// ACR is the acr claim for amr.
func ACR(amr []string) string {
	switch {
	case slices.Contains(amr, "mfa"):
		return ACRMFA
	case slices.Contains(amr, "ext"):
		return ACRExternal
	}
	return ACRPassword
}

// SaveCode keeps a hash of the code handed to the app for a completed request; one code per request.
func (s *Service) SaveCode(ctx context.Context, id, code string) error {
	err := s.repos.SaveAuthCode(ctx, id, hashCode(code), s.now())
	if domain.IsKind(err, domain.ErrNotFound) {
		return ErrRequestGone
	}
	return err
}

// ExchangeCode returns the request of a code and forgets it, so the code works once, right or wrong: within
// CodeTTL, only while the user may still sign in and the kipitid session that signed in is live. An app ends its
// sessions when that session ends (its sid): a code redeemed after would start one nothing ends.
func (s *Service) ExchangeCode(ctx context.Context, code string) (domain.AuthRequest, error) {
	r, err := s.repos.ConsumeAuthCode(ctx, hashCode(code))
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && s.now().Sub(r.CodeAt) >= CodeTTL {
		return domain.AuthRequest{}, ErrCodeInvalid
	}
	if err != nil {
		return domain.AuthRequest{}, err
	}
	if _, err := s.user(ctx, r.UserID); err != nil {
		return domain.AuthRequest{}, err
	}
	if _, err := s.repos.GetSessionByID(ctx, r.SessionID); domain.IsKind(err, domain.ErrNotFound) {
		return domain.AuthRequest{}, ErrSessionEnded
	} else if err != nil {
		return domain.AuthRequest{}, err
	}
	return r, nil
}

func (s *Service) DeleteAuthRequest(ctx context.Context, id string) error {
	return s.repos.DeleteAuthRequest(ctx, id)
}

// NewAccessToken names an access token of clientID for scopes, from a sign-in by amr, and says when it ends. Access
// tokens are JWTs signed here, so their id carries the app, the amr and the scopes, and the userinfo endpoint reads
// them back (AccessTokenGrant) without a table.
func (s *Service) NewAccessToken(clientID string, scopes, amr []string) (id string, expires time.Time) {
	return strings.Join(append([]string{ids.New(), clientID, cmp.Or(strings.Join(amr, ","), "-")}, scopes...), " "),
		s.now().Add(TokenTTL)
}

// AccessTokenGrant reads the app, the amr and the scopes out of an access token's id (NewAccessToken).
func AccessTokenGrant(id string) (clientID string, amr, scopes []string) {
	f := strings.Fields(id)
	if len(f) < 3 {
		return "", nil, nil
	}
	if f[2] != "-" {
		amr = strings.Split(f[2], ",")
	}
	return f[1], amr, f[3:]
}

// The scopes beyond OpenID Connect's: groups, and what only kipit apps use. Any OIDC app can sign in with the
// standard ones alone.
const (
	ScopeGroups = "groups"
	ScopeKipit  = "kipit"
)

// Claims is what an app learns of a person, by scope.
type Claims struct {
	// Subject is the user id: stable, never reused.
	Subject string
	// Email and EmailVerified come with the email scope: verified once an emailed invite was accepted or a
	// provider's verified email made the account. Apps must not link accounts by an unverified email.
	Email         string
	EmailVerified bool
	// Name, Username (preferred_username) and Locale, each "" until picked, come with the profile scope.
	Name, Username, Locale string
	// Picture is the address of their picture, with the profile scope too, for an oidc app only: a kipit app has the
	// picture through the sync. Whoever has the address sees the picture, until it is changed or removed.
	Picture string
	// Groups come with the groups scope: "admin" and the app's own ("<client>:admin"), never another app's. Admin
	// groups need a sign-in that passed a second factor: without one, an admin is a member in the apps; but with
	// AdminMFAOptional, one who has no second factor is an admin there too.
	Groups []string
	// Unit (kipitid_unit) comes with the kipit scope.
	Unit string
}

// Claims are the claims of user id for app clientID's scopes, from a sign-in by amr; refused once the user is banned
// or deleted.
func (s *Service) Claims(ctx context.Context, clientID, id string, scopes, amr []string) (Claims, error) {
	u, err := s.user(ctx, id)
	if err != nil {
		return Claims{}, err
	}
	c := Claims{Subject: u.ID}
	if slices.Contains(scopes, "email") {
		c.Email, c.EmailVerified = u.Email, u.EmailVerifiedAt != nil
	}
	if slices.Contains(scopes, "profile") {
		c.Name, c.Username, c.Locale = u.Name, u.Username, u.Language
		if s.pictureURL != "" && u.PictureToken != "" {
			app, err := s.Client(ctx, clientID)
			if err != nil {
				return Claims{}, err
			}
			if !ProfileOf(app).API {
				c.Picture = s.pictureURL + u.PictureToken
			}
		}
	}
	if slices.Contains(scopes, ScopeGroups) {
		mfa := slices.Contains(amr, "mfa") || s.adminMFAOptional && !u.MFA
		c.Groups = slices.DeleteFunc(slices.Clone(u.Groups), func(g string) bool {
			own := g == domain.GroupAdmin || strings.HasPrefix(g, clientID+":")
			return !own || !mfa && (g == domain.GroupAdmin || g == clientID+":admin")
		})
	}
	if slices.Contains(scopes, ScopeKipit) {
		c.Unit = string(u.Unit)
	}
	return c, nil
}

// user returns the account of id while it may sign in.
func (s *Service) user(ctx context.Context, id string) (domain.User, error) {
	u, err := s.repos.GetUser(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && u.BannedAt != nil {
		return domain.User{}, ErrUserGone
	}
	return u, err
}
