package provider

import (
	"errors"
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// An admin may grant admin, the shared groups and each app's declared groups, nothing else.
func TestGroups(t *testing.T) {
	got := Groups([]domain.SharedGroup{{Name: "family"}}, []domain.OIDCClient{trek, {ID: "jellyfin", Groups: []string{"admin", "user"}}, {ID: "gitea", Groups: []string{"ops"}}})
	if want := []string{"admin", "family", "jellyfin:admin", "jellyfin:user", "gitea:ops"}; !slices.Equal(got, want) {
		t.Errorf("Groups = %v, want %v", got, want)
	}
	if got := Groups(nil, nil); !slices.Equal(got, domain.Groups) || &got[0] == &domain.Groups[0] {
		t.Errorf("Groups(nil) = %v, or not a copy", got)
	}
}

// A restricted app signs in admins and members of one of its groups; others are refused, in the audit log. An app
// not restricted signs in anyone.
func TestRestricted(t *testing.T) {
	jellyfin := domain.OIDCClient{ID: "jellyfin", Profile: "oidc", SkipConsent: true, Groups: []string{"admin", "user"}, Restricted: true, AllowedGroups: []string{"family"},
		Secrets: []string{secret}, RedirectURIs: []string{"https://jelly.example.com/cb"}}
	open := jellyfin
	open.ID, open.Restricted = "open", false
	for name, c := range map[string]struct {
		client  domain.OIDCClient
		groups  []string
		refused bool
	}{
		"in none of its groups":            {jellyfin, nil, true},
		"in another app's group":           {jellyfin, []string{"gitea:user"}, true},
		"in a group it no longer declares": {jellyfin, []string{"jellyfin:old"}, true},
		"in its group":                     {jellyfin, []string{"jellyfin:user"}, false},
		"its admin":                        {jellyfin, []string{"jellyfin:admin"}, false},
		"in a shared group it lets in":     {jellyfin, []string{"family"}, false},
		"in another shared group":          {jellyfin, []string{"work"}, true},
		"in an app's group of that name":   {jellyfin, []string{"gitea:family", "jellyfin:family"}, true},
		"an admin":                         {jellyfin, []string{"admin"}, false},
		"an app not restricted":            {open, nil, false},
	} {
		s, repos, clk := newService(t)
		s = NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{c.client}, s.log)
		s.now = clk.now
		ana := repos.users["u1"]
		ana.Groups = c.groups
		repos.users["u1"] = ana
		err := signIn(t, s, repos, clk, c.client.ID, false, "openid")
		if refused := errors.Is(err, ErrRestricted); refused != c.refused || !refused && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		logged := slices.ContainsFunc(repos.audit, func(e domain.AuditEvent) bool {
			return e.Kind == domain.AuditAppRefused && e.Email == "ana@b.c" && e.Detail == c.client.ID
		})
		if logged != c.refused {
			t.Errorf("%s: audit %+v", name, repos.audit)
		}
	}
}

// Admins make and delete the groups that belong to no app; one an app lets in stays, and no app lets in one that
// isn't there.
func TestSharedGroups(t *testing.T) {
	s, repos, _ := newService(t)
	member := domain.User{}
	_, err := s.SharedGroups(ctx, member)
	isErr(t, "a member lists", err, domain.ErrNotAdmin)
	isErr(t, "a member makes one", s.CreateSharedGroup(ctx, member, "family"), domain.ErrNotAdmin)
	isErr(t, "a member deletes one", s.DeleteSharedGroup(ctx, member, "family"), domain.ErrNotAdmin)

	for _, name := range []string{"", "admin", "The family", "chat:user", "-x"} {
		isErr(t, "a group called "+name, s.CreateSharedGroup(ctx, admin, name), ErrSharedGroupName)
	}
	for _, name := range []string{"work", "family"} {
		if err := s.CreateSharedGroup(ctx, admin, name); err != nil {
			t.Fatal(err)
		}
	}
	isErr(t, "a name taken", s.CreateSharedGroup(ctx, admin, "family"), ErrGroupTaken)

	set := ClientSettings{Name: "Wiki", RedirectURIs: []string{"https://wiki.example.com/cb"}, Restricted: true, AllowedGroups: []string{"familly"}}
	_, _, err = s.CreateClient(ctx, admin, "wiki", set)
	isErr(t, "an app letting in a typo", err, ErrUnknownShared)
	set.AllowedGroups = []string{"family"}
	if c, _, err := s.CreateClient(ctx, admin, "wiki", set); err != nil || !slices.Equal(c.AllowedGroups, set.AllowedGroups) {
		t.Fatalf("an app letting family in = %+v, %v", c, err)
	}
	set.AllowedGroups = []string{"family", "family"}
	_, err = s.UpdateClient(ctx, admin, "wiki", set)
	isErr(t, "a group twice", err, ErrGroupName)
	set.AllowedGroups = []string{"nope"}
	_, err = s.UpdateClient(ctx, admin, "wiki", set)
	isErr(t, "changed to one that isn't there", err, ErrUnknownShared)

	list, err := s.SharedGroups(ctx, admin)
	if err != nil || len(list) != 2 || list[0].Name != "family" || !slices.Equal(list[0].Apps, []string{"Wiki"}) || list[1].Apps == nil || len(list[1].Apps) != 0 {
		t.Errorf("groups = %+v, %v", list, err)
	}
	err = s.DeleteSharedGroup(ctx, admin, "family")
	isErr(t, "one an app lets in", err, ErrGroupUsed)
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Params["apps"] != "Wiki" || ErrGroupUsed.Params != nil {
		t.Errorf("it names %v, the declared error %v", coded.Params, ErrGroupUsed.Params)
	}
	if err := s.DeleteSharedGroup(ctx, admin, "work"); err != nil {
		t.Error(err)
	}
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditGroupDeleted || ev.Detail != "work" || ev.Actor != admin.Email {
		t.Errorf("audit %+v", ev)
	}
	isErr(t, "one gone", s.DeleteSharedGroup(ctx, admin, "work"), domain.ErrNotFound)

	for method, call := range map[string]func() error{
		"ListSharedGroups":  func() error { _, err := s.SharedGroups(ctx, admin); return err },
		"CreateSharedGroup": func() error { return s.CreateSharedGroup(ctx, admin, "x") },
		"ListClients":       func() error { return s.DeleteSharedGroup(ctx, admin, "x") },
		"ListSharedGroups, checking an app's": func() error {
			repos.fail = map[string]bool{"ListSharedGroups": true}
			_, _, err := s.CreateClient(ctx, admin, "docs", ClientSettings{Name: "Docs", RedirectURIs: []string{"https://docs.example.com/cb"}, Restricted: true, AllowedGroups: []string{"family"}})
			return err
		},
	} {
		repos.fail = map[string]bool{method: true}
		isErr(t, method+" failing", call(), errStorage)
	}
	for _, method := range []string{"ListSharedGroups", "ListClients"} {
		repos.fail = map[string]bool{method: true}
		_, err := s.Groups(ctx)
		isErr(t, "the groups to give, "+method+" failing", err, errStorage)
	}
}
