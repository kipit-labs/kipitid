package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var ctx = context.Background()

// browser is the value in the cookie of the browser making the requests.
const browser = "browser-0123456789abcdef0123456789abcdef012"

// challenge is a PKCE S256 challenge: 43 base64url characters.
var challenge = strings.Repeat("c", 43)

func newRequest(t *testing.T, s *Service) domain.AuthRequest {
	t.Helper()
	r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", RedirectURI: trek.RedirectURIs[0],
		Scopes: []string{"openid", "email", "profile"}, CodeChallenge: challenge, Nonce: "n", State: "s"}, "S256", browser)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCheckSecret(t *testing.T) {
	s, _, _ := newService(t)
	for _, sec := range trek.Secrets { // both, during a rotation
		if err := s.CheckSecret(ctx, "trek", sec); err != nil {
			t.Errorf("secret %q: %v", sec, err)
		}
	}
	for name, c := range map[string]struct {
		id, secret string
		want       error
	}{
		"a wrong secret":   {"trek", secret[:31] + "X", ErrWrongSecret},
		"a prefix":         {"trek", secret[:16], ErrWrongSecret},
		"no secret":        {"trek", "", ErrWrongSecret},
		"another's client": {"fit", secret, ErrUnknownClient},
		"secrets glued":    {"trek", trek.Secrets[0] + trek.Secrets[1], ErrWrongSecret},
	} {
		isErr(t, name, s.CheckSecret(ctx, c.id, c.secret), c.want)
	}
}

func TestNewAuthRequest(t *testing.T) {
	s, repos, c := newService(t)
	r := newRequest(t, s)
	if r.ID == "" || !r.CreatedAt.Equal(c.t) || repos.requests[r.ID].ClientID != "trek" {
		t.Fatalf("request = %+v", r)
	}
	for name, m := range map[string]struct{ challenge, method string }{
		"no PKCE":          {"", ""},
		"plain PKCE":       {"challenge", "plain"},
		"a missing method": {"challenge", ""},
		"no challenge":     {"", "S256"},
	} {
		_, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: m.challenge}, m.method, browser)
		isErr(t, name, err, ErrPKCERequired)
	}
	_, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "fit", CodeChallenge: challenge}, "S256", browser)
	isErr(t, "unknown client", err, ErrUnknownClient)

	// Abandoned requests go as new ones come.
	c.t = c.t.Add(AuthRequestTTL + time.Second)
	newRequest(t, s)
	if _, ok := repos.requests[r.ID]; ok || len(repos.requests) != 1 {
		t.Errorf("abandoned request kept: %v", repos.requests)
	}
	for _, method := range []string{"DeleteAuthRequestsBefore", "CreateAuthRequest"} {
		repos.fail[method] = true
		_, err = s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: challenge}, "S256", browser)
		isErr(t, method+" failing", err, errStorage)
		repos.fail[method] = false
	}
}

// A request is stored only within bounds, so nobody fills the database with sign-in requests.
func TestNewAuthRequestBounds(t *testing.T) {
	s, repos, _ := newService(t)
	long := strings.Repeat("x", maxParam+1)
	for name, r := range map[string]domain.AuthRequest{
		"a long state":           {State: long, CodeChallenge: challenge},
		"a long nonce":           {Nonce: long, CodeChallenge: challenge},
		"a short challenge":      {CodeChallenge: challenge[:42]},
		"a long challenge":       {CodeChallenge: strings.Repeat("c", 129)},
		"a challenge not base64": {CodeChallenge: challenge[:42] + "+"},
	} {
		r.ClientID = "trek"
		_, err := s.NewAuthRequest(ctx, r, "S256", browser)
		isErr(t, name, err, domain.ErrInvalid)
	}
	r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: strings.Repeat("A-._~9", 21) + "zz",
		State: long[1:], Nonce: long[1:], Scopes: []string{"openid", "email", "openid", "email", "openid"}}, "S256", browser)
	if err != nil || !slices.Equal(repos.requests[r.ID].Scopes, []string{"email", "openid"}) {
		t.Errorf("request at the bounds: %+v, %v", repos.requests[r.ID], err)
	}

	for len(repos.requests) < MaxPendingRequests {
		repos.requests[fmt.Sprint(len(repos.requests))] = domain.AuthRequest{CreatedAt: r.CreatedAt}
	}
	_, err = s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: challenge}, "S256", browser)
	isErr(t, "too many pending requests", err, ErrBusy)
	repos.fail["CountAuthRequests"] = true
	_, err = s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: challenge}, "S256", browser)
	isErr(t, "counting failing", err, errStorage)
}

// Signed in, a request gets one code; the code works once, within CodeTTL, while the user may still sign in and the
// session that signed in is live.
func TestCodeFlow(t *testing.T) {
	s, repos, c := newService(t)
	r := newRequest(t, s)
	sess := domain.Session{ID: "s1", CreatedAt: c.t.Add(-time.Hour)}
	isErr(t, "code before sign-in", s.SaveCode(ctx, r.ID, "code"), ErrRequestGone)

	done, err := s.Complete(ctx, r.ID, browser, repos.users["u1"], sess)
	if err != nil || done.UserID != "u1" || !done.AuthTime.Equal(sess.CreatedAt) || !slices.Equal(done.AMR, []string{"pwd"}) ||
		done.SessionID != "s1" {
		t.Fatalf("completed = %+v, %v", done, err)
	}
	_, err = s.Complete(ctx, r.ID, browser, repos.users["u1"], sess)
	isErr(t, "complete twice", err, ErrRequestGone)
	if err := s.SaveCode(ctx, r.ID, "code"); err != nil {
		t.Fatal(err)
	}
	isErr(t, "second code", s.SaveCode(ctx, r.ID, "code2"), ErrRequestGone)
	if repos.requests[r.ID].CodeHash == "code" {
		t.Error("the code is stored as is")
	}

	got, err := s.ExchangeCode(ctx, "code")
	if err != nil || got.ID != r.ID || got.UserID != "u1" || got.Nonce != "n" || got.SessionID != "s1" { // the ID token's sid
		t.Fatalf("exchanged = %+v, %v", got, err)
	}
	_, err = s.ExchangeCode(ctx, "code")
	isErr(t, "replayed code", err, ErrCodeInvalid)
	_, err = s.ExchangeCode(ctx, "guess")
	isErr(t, "unknown code", err, ErrCodeInvalid)
}

func TestExchangeCodeRefused(t *testing.T) {
	banned := time.Now()
	for name, c := range map[string]struct {
		change func(*fakeRepos, *clock)
		want   error
	}{
		"a late exchange":       {func(_ *fakeRepos, c *clock) { c.t = c.t.Add(CodeTTL) }, ErrCodeInvalid},
		"banned since sign-in":  {func(f *fakeRepos, _ *clock) { u := f.users["u1"]; u.BannedAt = &banned; f.users["u1"] = u }, ErrUserGone},
		"deleted since sign-in": {func(f *fakeRepos, _ *clock) { delete(f.users, "u1") }, ErrUserGone},
		// Signed out, revoked from the sessions list, all revoked or expired: the store has it no more.
		"session ended":    {func(f *fakeRepos, _ *clock) { delete(f.sessions, "s1") }, ErrSessionEnded},
		"sessions failing": {func(f *fakeRepos, _ *clock) { f.fail["GetSessionByID"] = true }, errStorage},
		"storage failing":  {func(f *fakeRepos, _ *clock) { f.fail["ConsumeAuthCode"] = true }, errStorage},
		"users failing":    {func(f *fakeRepos, _ *clock) { f.fail["GetUser"] = true }, errStorage},
	} {
		t.Run(name, func(t *testing.T) {
			s, repos, clk := newService(t)
			r := newRequest(t, s)
			if _, err := s.Complete(ctx, r.ID, browser, repos.users["u1"], domain.Session{ID: "s1", CreatedAt: clk.t}); err != nil {
				t.Fatal(err)
			}
			if err := s.SaveCode(ctx, r.ID, "code"); err != nil {
				t.Fatal(err)
			}
			c.change(repos, clk)
			_, err := s.ExchangeCode(ctx, "code")
			isErr(t, name, err, c.want)
		})
	}
}

// A session signed in too long ago for the app (prompt=login, max_age) completes nothing: the user signs in again.
func TestCompleteFreshness(t *testing.T) {
	hour, zero := time.Hour, time.Duration(0)
	for name, c := range map[string]struct {
		maxAge  *time.Duration
		signIn  time.Duration // when the session signed in, from the request
		refused bool
	}{
		"no max_age":                     {nil, -24 * time.Hour, false},
		"within max_age":                 {&hour, -30 * time.Minute, false},
		"past max_age":                   {&hour, -2 * time.Hour, true},
		"prompt=login, signed in before": {&zero, -time.Second, true},
		"prompt=login, signed in for it": {&zero, time.Second, false},
		"past max_age, signed in for it": {&hour, 0, false},
	} {
		s, repos, clk := newService(t)
		r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: challenge, MaxAge: c.maxAge}, "S256", browser)
		if err != nil {
			t.Fatal(err)
		}
		sess := domain.Session{CreatedAt: clk.t.Add(c.signIn)}
		clk.t = clk.t.Add(2 * time.Second)
		_, err = s.Complete(ctx, r.ID, browser, repos.users["u1"], sess)
		if c.refused {
			isErr(t, name, err, ErrSignInAgain)
		} else if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Only the browser that made a request completes it: another one's user would be signed in to someone else's
// request.
func TestRequestBoundToBrowser(t *testing.T) {
	s, repos, _ := newService(t)
	r := newRequest(t, s)
	for name, other := range map[string]string{"another browser": "browser-other", "no cookie": ""} {
		_, err := s.AuthRequest(ctx, r.ID, other)
		isErr(t, name, err, ErrRequestGone)
		_, err = s.Complete(ctx, r.ID, other, repos.users["u1"], domain.Session{})
		isErr(t, name, err, ErrRequestGone)
	}
	if repos.requests[r.ID].BrowserHash == browser {
		t.Error("the browser's value is stored as is")
	}
	_, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "trek", CodeChallenge: challenge}, "S256", "")
	isErr(t, "a request without its browser", err, errNoBrowser)
	if _, err := s.Complete(ctx, r.ID, browser, repos.users["u1"], domain.Session{}); err != nil {
		t.Errorf("its own browser: %v", err)
	}
}

func TestCompleteRefused(t *testing.T) {
	s, repos, c := newService(t)
	r := newRequest(t, s)
	banned := c.t
	u := repos.users["u1"]
	u.BannedAt = &banned
	_, err := s.Complete(ctx, r.ID, browser, u, domain.Session{})
	isErr(t, "banned", err, ErrUserGone)
	_, err = s.Complete(ctx, "nope", browser, repos.users["u1"], domain.Session{})
	isErr(t, "unknown request", err, ErrRequestGone)

	c.t = c.t.Add(AuthRequestTTL)
	_, err = s.Complete(ctx, r.ID, browser, repos.users["u1"], domain.Session{})
	isErr(t, "expired request", err, ErrRequestGone)
	_, err = s.AuthRequest(ctx, r.ID, browser)
	isErr(t, "expired request", err, ErrRequestGone)

	repos.fail["GetAuthRequest"] = true
	_, err = s.Complete(ctx, r.ID, browser, repos.users["u1"], domain.Session{})
	isErr(t, "storage failing", err, errStorage)
	repos.fail["GetAuthRequest"] = false
	repos.fail["SaveAuthCode"] = true
	isErr(t, "storage failing", s.SaveCode(ctx, r.ID, "c"), errStorage)
	if err := s.DeleteAuthRequest(ctx, r.ID); err != nil || len(repos.requests) != 0 {
		t.Errorf("delete: %v, %v", err, repos.requests)
	}
}

// What an app learns follows the scopes: the standard ones alone give nothing kipit-specific. Admin groups need a
// sign-in that passed a second factor.
func TestClaims(t *testing.T) {
	s, repos, clk := newService(t)
	groups := []string{"admin", "trek:admin"} // the app's own and kipitid's: not fit's, nor trekker's
	for name, c := range map[string]struct {
		scopes []string
		want   Claims
	}{
		"openid":  {[]string{"openid"}, Claims{Subject: "u1"}},
		"email":   {[]string{"openid", "email"}, Claims{Subject: "u1", Email: "ana@b.c"}},
		"profile": {[]string{"openid", "profile"}, Claims{Subject: "u1", Name: "Ana", Username: "ana", Locale: "fr"}},
		"groups":  {[]string{"openid", "groups"}, Claims{Subject: "u1", Groups: groups}},
		"kipit":   {[]string{"openid", "kipit"}, Claims{Subject: "u1", Unit: "lb"}},
		"all": {[]string{"openid", "email", "profile", "groups", "kipit"}, Claims{Subject: "u1", Email: "ana@b.c", Name: "Ana",
			Username: "ana", Locale: "fr", Groups: groups, Unit: "lb"}},
	} {
		got, err := s.Claims(ctx, "trek", "u1", c.scopes, []string{"pwd", "otp", "mfa"})
		if err != nil || got.Subject != c.want.Subject || got.Email != c.want.Email || got.EmailVerified != c.want.EmailVerified || got.Name != c.want.Name ||
			got.Username != c.want.Username || got.Locale != c.want.Locale || got.Unit != c.want.Unit || !slices.Equal(got.Groups, c.want.Groups) {
			t.Errorf("%s: claims = %+v, %v", name, got, err)
		}
	}
	verified := repos.users["u1"]
	verified.EmailVerifiedAt = &clk.t
	repos.users["u1"] = verified
	if got, _ := s.Claims(ctx, "trek", "u1", []string{"openid", "email"}, nil); !got.EmailVerified {
		t.Errorf("a verified email: %+v", got)
	}
	if got, _ := s.Claims(ctx, "trek", "u1", []string{"openid"}, nil); got.EmailVerified {
		t.Errorf("verified without the email scope: %+v", got)
	}
	for _, amr := range [][]string{{"pwd"}, nil} {
		if got, err := s.Claims(ctx, "trek", "u1", []string{"openid", "groups"}, amr); err != nil || got.Groups == nil || len(got.Groups) != 0 {
			t.Errorf("amr %v: groups = %#v, %v", amr, got.Groups, err)
		}
	}
	// KIPITID_ADMIN_MFA=false: an admin is one in the apps too, unless they have a second factor this sign-in skipped.
	s.AdminMFAOptional()
	withMFA := repos.users["u1"]
	withMFA.MFA = true
	repos.users["with"] = withMFA
	if got, _ := s.Claims(ctx, "trek", "u1", []string{"openid", "groups"}, []string{"pwd"}); !slices.Contains(got.Groups, "admin") {
		t.Errorf("optional: groups = %v", got.Groups)
	}
	if got, _ := s.Claims(ctx, "trek", "with", []string{"openid", "groups"}, []string{"pwd"}); len(got.Groups) != 0 {
		t.Errorf("optional, has one: groups = %v", got.Groups)
	}
	_, err := s.Claims(ctx, "trek", "nobody", []string{"openid"}, nil)
	isErr(t, "deleted", err, ErrUserGone)
	banned := time.Now()
	u := repos.users["u1"]
	u.BannedAt = &banned
	repos.users["u1"] = u
	_, err = s.Claims(ctx, "trek", "u1", []string{"openid"}, nil)
	isErr(t, "banned", err, ErrUserGone)
}

func TestAccessTokenGrant(t *testing.T) {
	s, _, c := newService(t)
	id, exp := s.NewAccessToken("trek", []string{"openid", "email"}, []string{"pwd", "otp", "mfa"})
	if client, amr, got := AccessTokenGrant(id); client != "trek" || !slices.Equal(amr, []string{"pwd", "otp", "mfa"}) ||
		!slices.Equal(got, []string{"openid", "email"}) || !exp.Equal(c.t.Add(TokenTTL)) {
		t.Errorf("client %q, amr %v, scopes = %v, expires %v", client, amr, got, exp)
	}
	// A scope can't pass for a method: an app asking for scope "mfa" gets no admin groups by it.
	id, _ = s.NewAccessToken("trek", []string{"mfa", "groups"}, nil)
	if _, amr, got := AccessTokenGrant(id); slices.Contains(amr, "mfa") || !slices.Equal(got, []string{"mfa", "groups"}) {
		t.Errorf("amr %v, scopes %v", amr, got)
	}
	if client, amr, got := AccessTokenGrant("bare-id"); client != "" || len(got) != 0 || amr != nil {
		t.Errorf("grant of a bare id = %q %v %v", client, amr, got)
	}
}

func TestAuditEvents(t *testing.T) {
	s, repos, _ := newService(t)
	c := context.Background()
	c = domain.WithClient(c, domain.Client{IP: "192.0.2.1", UserAgent: "Go-http-client"})
	s.TokenRefused(c, "trek", "invalid_grant")
	s.SignedOut(c, repos.users["u1"], "trek")
	long := make([]byte, 2*maxDetail)
	for i := range long {
		long[i] = 'x'
	}
	s.TokenRefused(c, string(long), "invalid_client")
	repos.fail["Record"] = true
	s.TokenRefused(c, "trek", "lost") // only logged
	if len(repos.audit) != 3 {
		t.Fatalf("audit = %+v", repos.audit)
	}
	a, b := repos.audit[0], repos.audit[1]
	if a.Kind != domain.AuditTokenRefused || a.Detail != "trek: invalid_grant" || a.IP != "192.0.2.1" || a.Net != "192.0.2.1" ||
		b.Kind != domain.AuditAppSignedOut || b.Email != "ana@b.c" || b.Detail != "trek" || len(repos.audit[2].Detail) != maxDetail {
		t.Errorf("audit = %+v", repos.audit)
	}
	if truncate("héllo", 2) != "h" {
		t.Error("truncate cut a rune")
	}
}

// The amr claim is how the session signed in; acr says whether a second factor was part of it.
func TestMethodsAndACR(t *testing.T) {
	for _, c := range []struct {
		amr, want []string
		acr       string
	}{
		{nil, []string{"pwd"}, ACRPassword},
		{[]string{"pwd"}, []string{"pwd"}, ACRPassword},
		{[]string{"pwd", "otp", "mfa"}, []string{"pwd", "otp", "mfa"}, ACRMFA},
		{[]string{"swk", "mfa"}, []string{"swk", "mfa"}, ACRMFA},
		{[]string{"ext"}, []string{"ext"}, ACRExternal},
		{[]string{"ext", "otp", "mfa"}, []string{"ext", "otp", "mfa"}, ACRMFA},
	} {
		got := Methods(domain.Session{AMR: c.amr})
		if !slices.Equal(got, c.want) || ACR(got) != c.acr {
			t.Errorf("%v: amr %v, acr %s", c.amr, got, ACR(got))
		}
	}
}

// Any other app is told where the picture is, by its token, with the profile scope; a kipit app has its version from
// the sync and asks for it with its secret.
func TestPictureClaim(t *testing.T) {
	s, repos, _ := newService(t)
	repos.clients["wiki"] = domain.OIDCClient{ID: "wiki", Profile: "oidc"}
	u := repos.users["u1"]
	u.Picture, u.PictureToken = "NAME", "TOKEN"
	repos.users["u1"] = u
	for _, c := range []struct {
		on           bool
		client, want string
		scopes       []string
	}{
		{false, "wiki", "", []string{"openid", "profile"}},
		{true, "wiki", "https://id.example/api/pictures/TOKEN", []string{"openid", "profile"}},
		{true, "wiki", "", []string{"openid", "email"}},
		{true, "trek", "", []string{"openid", "profile"}},
	} {
		if s.pictureURL = ""; c.on {
			s.PicturesAt("https://id.example/api/pictures/")
		}
		if got, err := s.Claims(ctx, c.client, "u1", c.scopes, nil); err != nil || got.Picture != c.want {
			t.Errorf("%+v: picture %q, %v", c, got.Picture, err)
		}
	}
	u.Picture, u.PictureToken = "", ""
	repos.users["u1"] = u
	if got, err := s.Claims(ctx, "wiki", "u1", []string{"openid", "profile"}, nil); err != nil || got.Picture != "" {
		t.Errorf("without one: %q, %v", got.Picture, err)
	}
}
