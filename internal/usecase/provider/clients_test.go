package provider

import (
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	admin  = domain.User{Account: accounts.Account{ID: "a", Email: "admin@b.c", Groups: []string{domain.GroupAdmin}}}
	member = domain.User{Account: accounts.Account{ID: "m", Email: "bo@b.c"}}
	vault  = ClientSettings{Name: "Vault", RedirectURIs: []string{"https://vault.example.com/cb"}, Groups: []string{"user"}, MFA: true}
)

// An admin makes an oidc app in the panel: its secret is shown once and kept as a hash, it signs people in as one in
// KIPITID_CLIENTS does, and is listed after them; its groups can be granted. A member can do none of it.
func TestCreateClient(t *testing.T) {
	s, repos, clk := newService(t)
	_, _, err := s.CreateClient(ctx, member, "vault", vault)
	isErr(t, "a member", err, domain.ErrNotAdmin)
	for name, c := range map[string]struct {
		id   string
		set  ClientSettings
		want error
	}{
		"an id with a colon":   {"va:ult", vault, ErrClientID},
		"no redirect":          {"vault", ClientSettings{}, ErrNoRedirect},
		"an http redirect":     {"vault", ClientSettings{RedirectURIs: []string{"http://vault.example.com/cb"}}, ErrRedirect},
		"a bad group":          {"vault", ClientSettings{RedirectURIs: vault.RedirectURIs, Groups: []string{"a b"}}, ErrGroupName},
		"a script as its page": {"vault", ClientSettings{RedirectURIs: vault.RedirectURIs, URL: "javascript:alert(1)"}, ErrClientURL},
		"an id in env":         {"trek", vault, ErrClientTaken},
	} {
		_, _, err := s.CreateClient(ctx, admin, c.id, c.set)
		isErr(t, name, err, c.want)
	}
	if len(repos.audit) != 0 {
		t.Errorf("audit %+v", repos.audit)
	}

	c, secret, err := s.CreateClient(ctx, admin, "vault", vault)
	if err != nil || c.ID != "vault" || c.Name != "Vault" || c.Profile != "oidc" || !c.MFA || c.Env || c.Secrets != 1 || c.CreatedAt == nil ||
		!c.CreatedAt.Equal(clk.t) || len(secret) < 32 {
		t.Fatalf("created %+v, %q, %v", c, secret, err)
	}
	if kept := repos.clients["vault"]; slices.Contains(kept.SecretHashes, secret) || len(kept.Secrets) != 0 {
		t.Errorf("the secret is kept as is: %+v", kept)
	}
	if err := s.CheckSecret(ctx, "vault", secret); err != nil {
		t.Errorf("its secret: %v", err)
	}
	isErr(t, "a wrong secret", s.CheckSecret(ctx, "vault", "nope"), ErrWrongSecret)
	isErr(t, "not a kipit app", s.CheckApp(ctx, "vault", secret), domain.ErrFirstPartyOnly)
	_, _, err = s.CreateClient(ctx, admin, "vault", vault)
	isErr(t, "an id in the panel", err, ErrClientTaken)
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditClientCreated || ev.Actor != "admin@b.c" || ev.Detail != "vault" {
		t.Errorf("audit %+v", ev)
	}

	list, err := s.AdminClients(ctx, admin)
	if err != nil || len(list) != 2 || list[0].ID != "trek" || !list[0].Env || list[0].Profile != "kipit" || list[0].Secrets != 2 ||
		list[1].ID != "vault" || list[0].Groups == nil {
		t.Fatalf("list %+v, %v", list, err)
	}
	_, err = s.AdminClients(ctx, member)
	isErr(t, "a member lists", err, domain.ErrNotAdmin)
	if gs, err := s.Groups(ctx); err != nil || !slices.Contains(gs, "vault:user") {
		t.Errorf("groups %v, %v", gs, err)
	}
	r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "vault", RedirectURI: vault.RedirectURIs[0], Scopes: []string{"openid"},
		CodeChallenge: challenge}, "S256", browser)
	if err != nil || r.ClientID != "vault" {
		t.Fatalf("a sign-in: %+v, %v", r, err)
	}
}

// A public app, for a phone or a browser, has no secret to show or rotate, may use its own scheme, and stays public
// whatever an update says.
func TestCreatePublicClient(t *testing.T) {
	s, repos, _ := newService(t)
	photos := ClientSettings{Name: "Photos", RedirectURIs: []string{"com.example.photos:/cb", "http://127.0.0.1/cb"}, Public: true}
	_, _, err := s.CreateClient(ctx, admin, "photos", ClientSettings{RedirectURIs: photos.RedirectURIs})
	isErr(t, "its own scheme, not public", err, ErrRedirect)
	c, secret, err := s.CreateClient(ctx, admin, "photos", photos)
	if err != nil || !c.Public || c.Secrets != 0 || secret != "" || len(repos.clients["photos"].SecretHashes) != 0 {
		t.Fatalf("created %+v, %q, %v", c, secret, err)
	}
	isErr(t, "no secret", s.CheckSecret(ctx, "photos", ""), ErrWrongSecret)
	_, err = s.RotateClientSecret(ctx, admin, "photos")
	isErr(t, "rotate", err, ErrPublicClient)
	photos.Public = false
	if c, err := s.UpdateClient(ctx, admin, "photos", photos); err != nil || !c.Public {
		t.Errorf("updated %+v, %v", c, err)
	}
	r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "photos", RedirectURI: photos.RedirectURIs[0], Scopes: []string{"openid"},
		CodeChallenge: challenge}, "S256", browser)
	if err != nil || r.ClientID != "photos" {
		t.Fatalf("a sign-in: %+v, %v", r, err)
	}
}

// An admin changes an app made in the panel, audited with what changed, gives it a second secret while the app
// switches, then takes the old one off, and deletes it with its grants; an app in KIPITID_CLIENTS is read-only.
func TestChangeClient(t *testing.T) {
	s, repos, _ := newService(t)
	_, first, err := s.CreateClient(ctx, admin, "vault", vault)
	if err != nil {
		t.Fatal(err)
	}
	set := vault
	set.Name, set.MFA, set.Restricted = "Coffre", false, true
	_, err = s.UpdateClient(ctx, member, "vault", set)
	isErr(t, "a member", err, domain.ErrNotAdmin)
	_, err = s.UpdateClient(ctx, admin, "trek", set)
	isErr(t, "an env app", err, ErrEnvClient)
	_, err = s.UpdateClient(ctx, admin, "nope", set)
	isErr(t, "unknown", err, domain.ErrNotFound)
	_, err = s.UpdateClient(ctx, admin, "vault", ClientSettings{})
	isErr(t, "invalid", err, ErrNoRedirect)
	c, err := s.UpdateClient(ctx, admin, "vault", set)
	if err != nil || c.Name != "Coffre" || c.MFA || !c.Restricted {
		t.Fatalf("updated %+v, %v", c, err)
	}
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditClientUpdated || ev.Detail != "vault: mfa off, name, restricted on" {
		t.Errorf("audit %+v", ev)
	}
	n := len(repos.audit)
	if _, err := s.UpdateClient(ctx, admin, "vault", set); err != nil || len(repos.audit) != n {
		t.Errorf("nothing changed, audited: %v, %+v", err, repos.audit[n:])
	}

	_, err = s.RotateClientSecret(ctx, admin, "trek")
	isErr(t, "rotate an env app", err, ErrEnvClient)
	second, err := s.RotateClientSecret(ctx, admin, "vault")
	if err != nil || second == first {
		t.Fatal(err)
	}
	for _, sec := range []string{first, second} {
		if err := s.CheckSecret(ctx, "vault", sec); err != nil {
			t.Errorf("during the rotation: %v", err)
		}
	}
	third, _ := s.RotateClientSecret(ctx, admin, "vault")
	isErr(t, "a third rotation drops the first", s.CheckSecret(ctx, "vault", first), ErrWrongSecret)
	if err := s.EndClientRotation(ctx, admin, "vault"); err != nil {
		t.Fatal(err)
	}
	isErr(t, "the old one, rotation ended", s.CheckSecret(ctx, "vault", second), ErrWrongSecret)
	if err := s.CheckSecret(ctx, "vault", third); err != nil {
		t.Errorf("the new one: %v", err)
	}
	if err := s.EndClientRotation(ctx, admin, "vault"); err != nil {
		t.Errorf("no rotation to end: %v", err)
	}

	repos.grants["u1 vault"] = domain.Grant{UserID: "u1", ClientID: "vault"}
	isErr(t, "delete an env app", s.DeleteClient(ctx, admin, "trek"), ErrEnvClient)
	isErr(t, "a member deletes", s.DeleteClient(ctx, member, "vault"), domain.ErrNotAdmin)
	if err := s.DeleteClient(ctx, admin, "vault"); err != nil {
		t.Fatal(err)
	}
	isErr(t, "gone", s.CheckSecret(ctx, "vault", third), ErrUnknownClient)
	if _, ok := repos.grants["u1 vault"]; ok {
		t.Error("its grants stay")
	}
	isErr(t, "delete twice", s.DeleteClient(ctx, admin, "vault"), domain.ErrNotFound)
	kinds := []domain.AuditKind{}
	for _, e := range repos.audit {
		kinds = append(kinds, e.Kind)
	}
	for _, k := range []domain.AuditKind{domain.AuditClientSecretRotated, domain.AuditClientDeleted} {
		if !slices.Contains(kinds, k) {
			t.Errorf("no %s in %v", k, kinds)
		}
	}
}

// Storage failures come back as they are, nothing audited.
func TestClientsFailing(t *testing.T) {
	for _, method := range []string{"ListClients", "GetClient", "CreateClient", "UpdateClient", "DeleteClient"} {
		s, repos, _ := newService(t)
		if _, _, err := s.CreateClient(ctx, admin, "vault", vault); err != nil {
			t.Fatal(err)
		}
		repos.audit = nil
		repos.fail[method] = true
		var errs []error
		_, err := s.AdminClients(ctx, admin)
		errs = append(errs, err)
		_, _, err = s.CreateClient(ctx, admin, "other", vault)
		errs = append(errs, err)
		_, err = s.UpdateClient(ctx, admin, "vault", vault)
		errs = append(errs, err)
		_, err = s.RotateClientSecret(ctx, admin, "vault")
		errs = append(errs, err, s.DeleteClient(ctx, admin, "vault"))
		_, err = s.Groups(ctx)
		errs = append(errs, err, s.CheckSecret(ctx, "vault", "x"))
		if !slices.ContainsFunc(errs, func(e error) bool { return errors.Is(e, errStorage) }) {
			t.Errorf("%s: %v", method, errs)
		}
		for _, e := range repos.audit {
			if e.Kind == domain.AuditClientUpdated && method == "UpdateClient" {
				t.Errorf("%s: audited %+v", method, e)
			}
		}
	}
}

// No app anywhere yet is an empty list, not none: the panel offers to add the first one.
func TestAdminClientsNone(t *testing.T) {
	repos := newFakeRepos()
	s := NewService(repos, fakeCrypt{"k"}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if list, err := s.AdminClients(ctx, admin); err != nil || list == nil || len(list) != 0 {
		t.Errorf("list %#v, %v", list, err)
	}
}
