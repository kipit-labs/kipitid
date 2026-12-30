package provider

import (
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// An admin has a kipit app of KIPITID_CLIENTS wear this server's theme: the list and the app's own question say so,
// and each change is audited once. Nobody else may, and no other app takes it.
func TestSetTheme(t *testing.T) {
	s, repos, _ := newService(t)
	if _, _, err := s.CreateClient(ctx, admin, "vault", vault); err != nil {
		t.Fatal(err)
	}
	repos.audit = nil
	isErr(t, "a member", s.SetTheme(ctx, member, "trek", true), domain.ErrNotAdmin)
	isErr(t, "an oidc app", s.SetTheme(ctx, admin, "vault", true), ErrNoTheme)
	isErr(t, "an unknown app", s.SetTheme(ctx, admin, "nope", true), domain.ErrNotFound)
	for _, on := range []bool{false, true, true, false} {
		if err := s.SetTheme(ctx, admin, "trek", on); err != nil {
			t.Fatal(err)
		}
		list, err := s.AdminClients(ctx, admin)
		themed, terr := s.Themed(ctx, "trek")
		if err != nil || terr != nil || list[0].ID != "trek" || list[0].Theme != on || list[1].Theme || themed != on {
			t.Errorf("on %v: list %+v, themed %v, %v, %v", on, list, themed, err, terr)
		}
	}
	if len(repos.audit) != 2 || repos.audit[0].Detail != "trek: theme on" || repos.audit[1].Detail != "trek: theme off" ||
		repos.audit[0].Kind != domain.AuditClientUpdated || repos.audit[0].Actor != admin.Email {
		t.Errorf("audit %+v", repos.audit)
	}
}

func TestSetThemeFailing(t *testing.T) {
	for _, method := range []string{"GetClient", "ListThemed", "SetThemed"} {
		s, repos, _ := newService(t)
		repos.fail[method] = true
		id := "trek"
		if method == "GetClient" {
			id = "panel" // not in KIPITID_CLIENTS: looked up
		}
		isErr(t, method, s.SetTheme(ctx, admin, id, true), errStorage)
		if len(repos.audit) != 0 {
			t.Errorf("%s: audited %+v", method, repos.audit)
		}
		if _, err := s.AdminClients(ctx, admin); method == "ListThemed" {
			isErr(t, "the list", err, errStorage)
		}
	}
}
