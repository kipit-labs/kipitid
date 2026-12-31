package provider

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

func inGroups(groups ...string) domain.User {
	return domain.User{Account: accounts.Account{ID: "u1", Email: "u@b.c", Groups: groups}}
}

func logoFile(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Someone's apps are those they may sign in to that have a page, by name, from KIPITID_CLIENTS and the panel alike.
func TestOpenApps(t *testing.T) {
	_, repos, _ := newService(t)
	s := NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{
		{ID: "trek", Name: "trek", PostLogoutRedirectURIs: []string{"https://trek.example.com/", "https://trek.example.com/bye"}},
		{ID: "vault", Name: "Vault", Restricted: true, Groups: []string{"user"}, URL: "https://vault.example.com/"},
		{ID: "nowhere", Name: "Nowhere"},
		{ID: "phone", Name: "Phone", Public: true, PostLogoutRedirectURIs: []string{"com.example.phone:/bye"}},
	}, nil)
	repos.clients["films"] = domain.OIDCClient{ID: "films", Name: "Jellyfin", Restricted: true, AllowedGroups: []string{"family"},
		URL: "https://films.example.com/web", PostLogoutRedirectURIs: []string{"https://films.example.com/bye"}}
	repos.clients["mixed"] = domain.OIDCClient{ID: "mixed", Public: true, PostLogoutRedirectURIs: []string{"com.example.mixed:/bye", "https://mixed.example.com/"}}
	repos.logos["films"] = fakeLogo{[]byte("png"), "h1"}
	for name, c := range map[string]struct {
		groups []string
		want   []string
	}{
		"a member of no group": {nil, []string{"mixed", "trek"}},
		"in an app's group":    {[]string{"vault:user"}, []string{"mixed", "trek", "vault"}},
		"in a shared group":    {[]string{"family"}, []string{"films", "mixed", "trek"}},
		"an admin":             {[]string{"admin"}, []string{"films", "mixed", "trek", "vault"}},
	} {
		got, err := s.OpenApps(ctx, inGroups(c.groups...))
		var ids []string
		for _, a := range got {
			ids = append(ids, a.ID)
		}
		if err != nil || !slices.Equal(ids, c.want) {
			t.Errorf("%s: %v, %v, want %v", name, ids, err, c.want)
		}
	}
	got, _ := s.OpenApps(ctx, inGroups("family"))
	if want := []OpenApp{{ID: "films", Name: "Jellyfin", URL: "https://films.example.com/web", Logo: "h1"},
		{ID: "mixed", Name: "mixed", URL: "https://mixed.example.com/"}, {ID: "trek", Name: "trek", URL: "https://trek.example.com/"}}; !slices.Equal(got, want) {
		t.Errorf("apps %+v, want %+v", got, want)
	}
	for _, method := range []string{"ListClients", "ListClientLogos"} {
		repos.fail = map[string]bool{method: true}
		_, err := s.OpenApps(ctx, inGroups())
		isErr(t, method, err, errStorage)
	}
}

// Only an admin gives an app its logo, one of KIPITID_CLIENTS too, cleaned; only people who may sign in to the app see
// it, and others can't tell it from an app that isn't one.
func TestClientLogo(t *testing.T) {
	s, repos, _ := newService(t)
	repos.clients["films"] = domain.OIDCClient{ID: "films", Restricted: true, AllowedGroups: []string{"family"}}
	file := logoFile(t)
	isErr(t, "a member sets", s.SetClientLogo(ctx, member, "trek", file), domain.ErrNotAdmin)
	isErr(t, "a member removes", s.RemoveClientLogo(ctx, member, "trek"), domain.ErrNotAdmin)
	isErr(t, "an SVG", s.SetClientLogo(ctx, admin, "trek", []byte("<svg/>")), auth.ErrInvalidLogo)
	isErr(t, "an unknown app", s.SetClientLogo(ctx, admin, "nope", file), domain.ErrNotFound)
	for _, id := range []string{"trek", "films"} {
		if err := s.SetClientLogo(ctx, admin, id, file); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.AdminClients(ctx, admin)
	if err != nil || list[0].ID != "trek" || list[0].Logo == "" {
		t.Errorf("the list %+v, %v", list, err)
	}
	if logo, hash, err := s.ClientLogo(ctx, inGroups("family"), "films"); err != nil || len(logo) == 0 || hash != repos.logos["films"].hash {
		t.Errorf("logo %q, %v", hash, err)
	}
	_, _, err = s.ClientLogo(ctx, inGroups(), "films")
	isErr(t, "not let in", err, auth.ErrNoLogo)
	_, _, err = s.ClientLogo(ctx, inGroups(), "nope")
	isErr(t, "no such app", err, auth.ErrNoLogo)
	if err := s.RemoveClientLogo(ctx, admin, "trek"); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.ClientLogo(ctx, inGroups(), "trek")
	isErr(t, "removed", err, auth.ErrNoLogo)
	var details []string
	for _, e := range repos.audit {
		details = append(details, e.Detail)
	}
	if want := []string{"trek: logo", "films: logo", "trek: logo removed"}; !slices.Equal(details, want) {
		t.Errorf("audit %q, want %q", details, want)
	}
}

func TestClientLogoFailing(t *testing.T) {
	for _, method := range []string{"GetClient", "SetClientLogo", "GetClientLogo", "ListClientLogos"} {
		s, repos, _ := newService(t)
		repos.clients["films"] = domain.OIDCClient{ID: "films"}
		repos.fail[method] = true
		var err error
		switch method {
		case "GetClientLogo":
			_, _, err = s.ClientLogo(ctx, inGroups(), "films")
		case "ListClientLogos":
			_, err = s.AdminClients(ctx, admin)
		default:
			err = s.SetClientLogo(ctx, admin, "films", logoFile(t))
		}
		isErr(t, method, err, errStorage)
		if method == "GetClient" {
			_, _, err = s.ClientLogo(ctx, inGroups(), "films")
			isErr(t, "the logo", err, errStorage)
		}
	}
}
