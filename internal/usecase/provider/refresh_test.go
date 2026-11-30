package provider

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var photos = domain.OIDCClient{ID: "photos", Profile: "oidc", RedirectURIs: []string{"https://photos.example.com/cb"}}

// refreshSetUp has Ana signed in to photos with offline_access granted: the code's request, as op hands it over.
func refreshSetUp(t *testing.T) (*Service, *fakeRepos, *clock, domain.AuthRequest) {
	t.Helper()
	s, repos, clk := newService(t)
	repos.clients["photos"] = photos
	scopes := []string{"openid", "profile", ScopeOfflineAccess}
	repos.grants["u1 photos"] = domain.Grant{UserID: "u1", ClientID: "photos", Scopes: scopes, At: clk.t}
	return s, repos, clk, domain.AuthRequest{ClientID: "photos", UserID: "u1", SessionID: "s1", Scopes: scopes, AMR: []string{"pwd"},
		AuthTime: clk.t}
}

// A code with offline_access starts a family: each use swaps the token for the next, which carries the sign-in's
// scopes, amr and time; the family lasts 7 days unused and 30 days from the sign-in.
func TestRefresh(t *testing.T) {
	s, repos, clk, r := refreshSetUp(t)
	first, err := s.NewRefreshToken(ctx, r)
	if err != nil || len(first) < 40 {
		t.Fatalf("first = %q, %v", first, err)
	}
	if _, kept := repos.refresh[first]; kept {
		t.Error("the token is kept as is")
	}
	token := first
	for i := range 3 {
		clk.advance(6 * 24 * time.Hour)
		got, err := s.Refresh(ctx, token)
		if err != nil || got.UserID != "u1" || got.ClientID != "photos" || got.SessionID != "s1" || !slices.Equal(got.Scopes, r.Scopes) ||
			!slices.Equal(got.AMR, []string{"pwd"}) || !got.AuthTime.Equal(r.AuthTime) {
			t.Fatalf("use %d: %+v, %v", i, got, err)
		}
		if token, err = s.RotateRefresh(ctx, got); err != nil {
			t.Fatal(err)
		}
	}
	clk.advance(6 * 24 * time.Hour) // day 24: the next token would last until day 31
	got, err := s.Refresh(ctx, token)
	if err == nil {
		token, err = s.RotateRefresh(ctx, got)
	}
	if err != nil {
		t.Fatal(err)
	}
	got, _ = s.Refresh(ctx, token)
	if want := r.AuthTime.Add(RefreshMaxAge); !got.ExpiresAt.Equal(want) {
		t.Errorf("expires %v, want the sign-in's 30 days %v", got.ExpiresAt, want)
	}
	clk.advance(6*24*time.Hour + time.Second) // day 30
	_, err = s.Refresh(ctx, token)
	isErr(t, "30 days after the sign-in", err, ErrRefreshInvalid)

	s, _, clk, r = refreshSetUp(t)
	idle, _ := s.NewRefreshToken(ctx, r)
	clk.advance(RefreshIdle)
	_, err = s.Refresh(ctx, idle)
	isErr(t, "7 days unused", err, ErrRefreshInvalid)
	_, err = s.Refresh(ctx, "not a token")
	isErr(t, "unknown", err, ErrRefreshInvalid)
}

// A family starts only from a session still there: one signed out while its code was exchanged gives none. Once
// started, it outlives the session running out (offline_access); a sign-out ends it in the store (sqlite's revoke).
func TestRefreshSessionEnded(t *testing.T) {
	s, repos, _, r := refreshSetUp(t)
	token, err := s.NewRefreshToken(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	delete(repos.sessions, "s1")
	if _, err := s.Refresh(ctx, token); err != nil {
		t.Errorf("its session ran out: %v", err)
	}
	_, err = s.NewRefreshToken(ctx, r)
	isErr(t, "its session ended", err, ErrRefreshInvalid)
}

// A used token coming back was copied: its whole family ends, the next use of the current token too, and the audit
// log says so. Two uses at once are the same.
func TestRefreshReused(t *testing.T) {
	s, repos, _, r := refreshSetUp(t)
	first, _ := s.NewRefreshToken(ctx, r)
	used, _ := s.Refresh(ctx, first)
	second, err := s.RotateRefresh(ctx, used)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Refresh(ctx, first)
	isErr(t, "a used one", err, ErrRefreshInvalid)
	_, err = s.Refresh(ctx, second)
	isErr(t, "its family after", err, ErrRefreshInvalid)
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditRefreshReused || ev.Email != "ana@b.c" || ev.Detail != "photos" {
		t.Errorf("audit %+v", ev)
	}

	again, _ := s.NewRefreshToken(ctx, r)
	t1, _ := s.Refresh(ctx, again)
	t2, _ := s.Refresh(ctx, again)
	if _, err := s.RotateRefresh(ctx, t1); err != nil {
		t.Fatal(err)
	}
	_, err = s.RotateRefresh(ctx, t2)
	isErr(t, "the second of two at once", err, ErrRefreshInvalid)
	if len(repos.refresh) != 0 {
		t.Errorf("tokens left %+v", repos.refresh)
	}
}

// A refresh token gives nothing once its person can't sign in to the app any more: banned, gone, its grant revoked
// or narrowed, the app gone or made restricted without them.
func TestRefreshRefused(t *testing.T) {
	for name, change := range map[string]func(*fakeRepos){
		"banned":   func(f *fakeRepos) { u := f.users["u1"]; now := time.Now(); u.BannedAt = &now; f.users["u1"] = u },
		"deleted":  func(f *fakeRepos) { delete(f.users, "u1") },
		"no grant": func(f *fakeRepos) { delete(f.grants, "u1 photos") },
		"a grant without offline_access": func(f *fakeRepos) {
			g := f.grants["u1 photos"]
			g.Scopes = []string{"openid"}
			f.grants["u1 photos"] = g
		},
		"the app gone": func(f *fakeRepos) { delete(f.clients, "photos") },
		"restricted": func(f *fakeRepos) {
			c, u := f.clients["photos"], f.users["u1"]
			c.Restricted, c.Groups, u.Groups = true, []string{"family"}, nil
			f.clients["photos"], f.users["u1"] = c, u
		},
	} {
		s, repos, _, r := refreshSetUp(t)
		token, _ := s.NewRefreshToken(ctx, r)
		change(repos)
		_, err := s.Refresh(ctx, token)
		isErr(t, name, err, ErrRefreshInvalid)
	}
	s, repos, _, r := refreshSetUp(t)
	u := repos.users["u1"]
	u.Groups = []string{"photos:family"}
	repos.users["u1"] = u
	repos.clients["photos"] = domain.OIDCClient{ID: "photos", Profile: "oidc", Restricted: true, Groups: []string{"family"}}
	token, _ := s.NewRefreshToken(ctx, r)
	if _, err := s.Refresh(ctx, token); err != nil {
		t.Errorf("a member of the restricted app's group: %v", err)
	}
}

// An app revokes a refresh token of its own (RFC 7009): the family ends. Another app's, or no token, changes nothing.
func TestRevokeRefresh(t *testing.T) {
	s, repos, _, r := refreshSetUp(t)
	token, _ := s.NewRefreshToken(ctx, r)
	if user, err := s.RefreshTokenOf(ctx, "photos", token); err != nil || user != "u1" {
		t.Fatalf("its user %q, %v", user, err)
	}
	_, err := s.RefreshTokenOf(ctx, "notes", token)
	isErr(t, "another app's", err, ErrRefreshInvalid)
	for _, c := range []struct{ client, token string }{{"notes", token}, {"photos", "nope"}} {
		if err := s.RevokeRefresh(ctx, c.client, c.token); err != nil || len(repos.refresh) != 1 {
			t.Errorf("%+v: %v, %d left", c, err, len(repos.refresh))
		}
	}
	if err := s.RevokeRefresh(ctx, "photos", token); err != nil || len(repos.refresh) != 0 {
		t.Errorf("revoked: %v, %d left", err, len(repos.refresh))
	}
}

func TestRefreshFailing(t *testing.T) {
	for _, method := range []string{"CreateRefreshToken", "GetRefreshToken", "RotateRefreshToken", "GetGrant", "GetUser", "GetClient",
		"DeleteRefreshFamily"} {
		s, repos, _, r := refreshSetUp(t)
		token, err := s.NewRefreshToken(ctx, r)
		if method == "CreateRefreshToken" {
			repos.fail[method] = true
			_, err = s.NewRefreshToken(ctx, r)
			isErr(t, method, err, errStorage)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		got, _ := s.Refresh(ctx, token)
		if method == "DeleteRefreshFamily" {
			_, _ = s.RotateRefresh(ctx, got)
			repos.fail[method] = true
			_, err = s.Refresh(ctx, token)
			isErr(t, method, err, errStorage)
			continue
		}
		repos.fail[method] = true
		if method == "RotateRefreshToken" {
			_, err = s.RotateRefresh(ctx, got)
		} else {
			_, err = s.Refresh(ctx, token)
		}
		isErr(t, method, err, errStorage)
	}
	s, repos, _, r := refreshSetUp(t)
	token, _ := s.NewRefreshToken(ctx, r)
	repos.fail["GetRefreshToken"] = true
	_, err := s.RefreshTokenOf(ctx, "photos", token)
	isErr(t, "RefreshTokenOf", err, errStorage)
	isErr(t, "RevokeRefresh", s.RevokeRefresh(ctx, "photos", token), errStorage)
}

func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
