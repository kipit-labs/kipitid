package sqlite

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Clients made in the panel are kept whole, listed by id, replaced but for their id and creation time, and deleted
// with their grants, pending sign-in requests and refresh tokens, not another app's.
func TestClients(t *testing.T) {
	s := newStore(t)
	at := time.Now().UTC().Truncate(time.Microsecond)
	vault := domain.OIDCClient{ID: "vault", Profile: "oidc", Name: "Vault", RedirectURIs: []string{"https://vault.example.com/cb"}, SecretHashes: []string{"h1"},
		SkipConsent: true, MFA: true, Groups: []string{"user"}, Restricted: true, AllowedGroups: []string{"family"}, CreatedAt: at}
	for _, c := range []domain.OIDCClient{vault, {ID: "gitea", Profile: "oidc", RedirectURIs: []string{"https://git.example.com/cb"}, Public: true, CreatedAt: at},
		{ID: "chat", Profile: "kipit", Poke: "https://chat.example.com/api/kipitid/poke", URL: "https://chat.example.com/home", RedirectURIs: []string{"https://chat.example.com/cb"}, Provisioned: true,
			CreatedAt: at}} {
		if err := s.CreateClient(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	is(t, "an id taken", s.CreateClient(ctx, vault), domain.ErrConflict)
	got, err := s.GetClient(ctx, "vault")
	vault.PostLogoutRedirectURIs = []string{}
	if err != nil || got.Name != "Vault" || !slices.Equal(got.RedirectURIs, vault.RedirectURIs) || !slices.Equal(got.SecretHashes, []string{"h1"}) ||
		!got.SkipConsent || !got.MFA || !got.Restricted || !slices.Equal(got.Groups, []string{"user"}) || !slices.Equal(got.AllowedGroups, []string{"family"}) || !got.CreatedAt.Equal(at) ||
		got.Profile != "oidc" || got.PostLogoutRedirectURIs == nil {
		t.Fatalf("vault = %+v, %v", got, err)
	}
	if got, err := s.GetClient(ctx, "gitea"); err != nil || !got.Public || got.SecretHashes == nil || got.Public == vault.Public {
		t.Errorf("a public client = %+v, %v", got, err)
	}
	if got, err := s.GetClient(ctx, "chat"); err != nil || got.Profile != "kipit" || !got.Provisioned || got.Poke != "https://chat.example.com/api/kipitid/poke" ||
		got.URL != "https://chat.example.com/home" {
		t.Errorf("a kipit client = %+v, %v", got, err)
	}
	if err := s.CreateClient(ctx, domain.OIDCClient{ID: "none", RedirectURIs: vault.RedirectURIs, CreatedAt: at}); err == nil {
		t.Error("a client without a profile is kept") // the schema refuses it: the use cases always set one
	}
	_, err = s.GetClient(ctx, "nope")
	is(t, "unknown", err, domain.ErrNotFound)

	vault.Name, vault.SecretHashes, vault.MFA, vault.CreatedAt = "Coffre", []string{"h2", "h1"}, false, at.Add(time.Hour)
	if err := s.UpdateClient(ctx, vault); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetClient(ctx, "vault"); got.Name != "Coffre" || !slices.Equal(got.SecretHashes, []string{"h2", "h1"}) || got.MFA || !got.CreatedAt.Equal(at) {
		t.Errorf("updated = %+v", got)
	}
	is(t, "update a gone one", s.UpdateClient(ctx, domain.OIDCClient{ID: "nope"}), domain.ErrNotFound)
	list, err := s.ListClients(ctx)
	if err != nil || len(list) != 3 || list[0].ID != "chat" || list[1].ID != "gitea" || list[2].ID != "vault" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	ana := user(t, s, "ana@b.c")
	if err := s.CreateSession(ctx, domain.Session{ID: "s1", TokenHash: "s1-hash", UserID: ana.ID, ExpiresAt: at.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"vault", "gitea"} {
		if err := s.SaveGrant(ctx, domain.Grant{UserID: ana.ID, ClientID: c, Scopes: []string{"openid"}, At: at}); err != nil {
			t.Fatal(err)
		}
		r := authRequest(c+"-req", at)
		r.ClientID = c
		if err := s.CreateAuthRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
		rt := domain.RefreshToken{ID: c + "-rt", TokenHash: c + "-rt", Family: c + "-rt", UserID: ana.ID, ClientID: c, SessionID: "s1", AuthTime: at,
			CreatedAt: at, ExpiresAt: at.Add(time.Hour)}
		if err := s.CreateRefreshToken(ctx, rt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteClient(ctx, "vault"); err != nil {
		t.Fatal(err)
	}
	is(t, "delete twice", s.DeleteClient(ctx, "vault"), domain.ErrNotFound)
	_, err = s.GetGrant(ctx, ana.ID, "vault")
	is(t, "its grant", err, domain.ErrNotFound)
	_, err = s.GetAuthRequest(ctx, "vault-req")
	is(t, "its request", err, domain.ErrNotFound)
	_, err = s.GetRefreshToken(ctx, "vault-rt")
	is(t, "its refresh token", err, domain.ErrNotFound)
	if _, err := s.GetRefreshToken(ctx, "gitea-rt"); err != nil {
		t.Errorf("another app's refresh token: %v", err)
	}
	if _, err := s.GetGrant(ctx, ana.ID, "gitea"); err != nil {
		t.Errorf("another app's grant: %v", err)
	}
	if _, err := s.GetAuthRequest(ctx, "gitea-req"); err != nil {
		t.Errorf("another app's request: %v", err)
	}
}

// The apps wearing this server's theme are kept by id, whether made in the panel or not; an app deleted from the
// panel leaves no switch on for the next one of its id.
func TestThemed(t *testing.T) {
	s := newStore(t)
	themed := func(want ...string) {
		t.Helper()
		if got, err := s.ListThemed(ctx); err != nil || !slices.Equal(got, want) {
			t.Errorf("themed = %v, %v, want %v", got, err, want)
		}
	}
	themed()
	if err := s.CreateClient(ctx, domain.OIDCClient{ID: "chat", Profile: "kipit", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"trek", "chat", "trek"} {
		if err := s.SetThemed(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	themed("chat", "trek")
	if err := s.DeleteClient(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	themed("trek")
	for range 2 {
		if err := s.SetThemed(ctx, "trek", false); err != nil {
			t.Fatal(err)
		}
	}
	themed()
}

// The apps' logos are kept by id, whether the app was made in the panel or not; an app deleted from the panel leaves
// none for the next one of its id.
func TestClientLogos(t *testing.T) {
	s := newStore(t)
	logos := func(want map[string]string) {
		t.Helper()
		if got, err := s.ListClientLogos(ctx); err != nil || !maps.Equal(got, want) {
			t.Errorf("logos = %v, %v, want %v", got, err, want)
		}
	}
	logos(nil)
	if err := s.CreateClient(ctx, domain.OIDCClient{ID: "chat", Profile: "kipit", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, l := range [][2]string{{"trek", "h1"}, {"chat", "h2"}, {"trek", "h3"}} {
		if err := s.SetClientLogo(ctx, l[0], []byte("png "+l[1]), l[1]); err != nil {
			t.Fatal(err)
		}
	}
	logos(map[string]string{"chat": "h2", "trek": "h3"})
	if png, hash, err := s.GetClientLogo(ctx, "trek"); err != nil || string(png) != "png h3" || hash != "h3" {
		t.Errorf("logo = %q %q, %v", png, hash, err)
	}
	if err := s.DeleteClient(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	logos(map[string]string{"trek": "h3"})
	for range 2 {
		if err := s.SetClientLogo(ctx, "trek", nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := s.GetClientLogo(ctx, "trek")
	is(t, "removed", err, domain.ErrNotFound)
}

// What apps may do at others is kept by id, whether made in the panel or not; an app deleted from the panel leaves
// nothing for the next one of its id, either way.
func TestAppCalls(t *testing.T) {
	s := newStore(t)
	calls := func(want ...domain.AppCall) {
		t.Helper()
		if got, err := s.ListAppCalls(ctx); err != nil || !slices.Equal(got, want) {
			t.Errorf("calls = %v, %v, want %v", got, err, want)
		}
	}
	calls()
	if err := s.CreateClient(ctx, domain.OIDCClient{ID: "chat", Profile: "kipit", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []domain.AppCall{{Caller: "trek", Callee: "spend"}, {Caller: "trek", Callee: "chat"}, {Caller: "chat", Callee: "spend"},
		{Caller: "trek", Callee: "spend", Write: true}, {Caller: "chat", Callee: "spend", Write: true, Full: true}} {
		if err := s.SetAppCall(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	calls(domain.AppCall{Caller: "chat", Callee: "spend", Write: true, Full: true}, domain.AppCall{Caller: "trek", Callee: "chat"}, domain.AppCall{Caller: "trek", Callee: "spend", Write: true})
	if err := s.DeleteClient(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	calls(domain.AppCall{Caller: "trek", Callee: "spend", Write: true})
	for range 2 {
		if err := s.DeleteAppCall(ctx, "trek", "spend"); err != nil {
			t.Fatal(err)
		}
	}
	calls()

	// One taken out of KIPITID_CLIENTS isn't deleted here: the next app of its id starts with nothing all the same.
	for _, c := range []domain.AppCall{{Caller: "plan", Callee: "spend"}, {Caller: "spend", Callee: "plan"}, {Caller: "trek", Callee: "spend"}} {
		if err := s.SetAppCall(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateClient(ctx, domain.OIDCClient{ID: "plan", Profile: "kipit", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	calls(domain.AppCall{Caller: "trek", Callee: "spend"})
}
