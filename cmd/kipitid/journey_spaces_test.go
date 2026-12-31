package main

// The shared spaces, as an app connected to kipitid runs them with the client module, against the real wire().

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// fitSpaces is the app's copy of kipitid's spaces, by id; own are those it was told are its own now.
type fitSpaces struct {
	got map[string]spaces.Space
	own []string
}

func (f *fitSpaces) PutSpace(_ context.Context, s spaces.Space) error { f.got[s.ID] = s; return nil }

func (f *fitSpaces) EmptySpace(_ context.Context, id string) error {
	if s, ok := f.got[id]; ok {
		s.Members = nil
		f.got[id] = s
	}
	return nil
}

func (f *fitSpaces) UnlinkSpace(_ context.Context, id string) error {
	f.own = append(f.own, id)
	return nil
}

// Ana and her friend Bo share a space, made in one app: another has it too, with who may sign in there, and both follow
// what becomes of it, down to Ana's account going.
func TestJourneySpaces(t *testing.T) {
	app := newTestApp(t, func(cfg *config.Config) {
		cfg.Clients = []domain.OIDCClient{
			{ID: "fit", Secrets: []string{appSecret}, RedirectURIs: []string{"http://fit.test" + kipitid.CallbackPath}},
			{ID: "home", Secrets: []string{appSecret}, RedirectURIs: []string{"http://home.test" + kipitid.CallbackPath},
				Restricted: true, Groups: []string{"user"}},
		}
		cfg.SecretKey = secretKey
	})
	ctx := t.Context()
	connect := func(id string) (*kipitid.Puller, *fitPeople, *fitSpaces) {
		people, got := newFitPeople(), &fitSpaces{got: map[string]spaces.Space{}}
		p := kipitid.New(kipitid.Config{Issuer: issuer, ClientID: id, ClientSecret: appSecret, AppURL: "http://" + id + ".test",
			HTTPClient: &http.Client{Transport: app.transport()}}, &fitApp{}).Puller(people, people.repo)
		p.CopySpaces(got)
		return p, people, got
	}
	fit, fitPeople, fitGot := connect("fit")
	home, _, homeGot := connect("home")
	admin := app.setUp(t)
	anaClient := app.join(t, admin, "ana@kipitid.test", "Ana")
	ana, bo := anaClient.me().ID, app.join(t, admin, "bo@kipitid.test", "Bo").me().ID
	want(t, "Bo may use home", admin.do("PUT", "/api/admin/users/"+bo+"/groups/home:user", nil, nil), http.StatusNoContent)
	sync := func() {
		t.Helper()
		for _, p := range []*kipitid.Puller{fit, home} {
			if err := p.Sync(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	sync()

	acts := fit.Spaces()
	trip := spaces.Space{Name: "Vercors", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-14",
		Members: []spaces.Member{{PersonID: "fit-" + bo, Role: spaces.Viewer}}}
	if _, err := acts.Create(ctx, "fit-"+ana, trip); !errors.Is(err, spaces.ErrNotFriend) {
		t.Fatalf("with a stranger = %v", err)
	}
	friends := fit.Friends(social.NewService(fitPeople.repo, nil))
	for _, pair := range [][2]string{{ana, bo}, {bo, ana}} {
		if _, err := friends.AddFriend(ctx, "fit-"+pair[0], "fit-"+pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	id, err := acts.Create(ctx, "fit-"+ana, trip)
	if err != nil {
		t.Fatal(err)
	}
	trip.ID, trip.Members = id, []spaces.Member{{PersonID: "fit-" + ana, Role: spaces.Owner}, {PersonID: "fit-" + bo, Role: spaces.Viewer}}
	if !reflect.DeepEqual(fitGot.got[id], trip) {
		t.Errorf("once made, fit has %+v, want %+v", fitGot.got[id], trip)
	}
	sync()
	atHome := trip
	atHome.Members = []spaces.Member{{PersonID: "fit-" + bo, Role: spaces.Viewer}} // Ana may not sign in there
	if !reflect.DeepEqual(homeGot.got[id], atHome) {
		t.Errorf("home has %+v, want %+v", homeGot.got[id], atHome)
	}

	name := "Mine"
	if err := acts.Edit(ctx, "fit-"+bo, id, spaces.Change{Name: &name}); !errors.Is(err, spaces.ErrRole) {
		t.Errorf("a viewer renames = %v", err)
	}
	raw := app.client(t)
	raw.clientID, raw.secret = "fit", appSecret
	want(t, "the same, raw", raw.do("PATCH", "/api/v1/spaces/"+id, kipitid.SpaceChange{From: bo, Name: &name}, nil), http.StatusForbidden, "forbidden_role")
	want(t, "someone unknown", raw.do("DELETE", "/api/v1/spaces/"+id, kipitid.SpaceDeletion{From: "nobody"}, nil), http.StatusNotFound, "unknown_user")
	want(t, "no such kind", raw.do("POST", "/api/v1/spaces", kipitid.SpaceRequest{From: ana, Name: "x", Kind: "personal"}, nil), http.StatusBadRequest, "invalid_space_kind")
	want(t, "taking out", raw.do("DELETE", "/api/v1/spaces/"+id+"/members", kipitid.FriendshipRequest{From: bo, To: ana}, nil), http.StatusForbidden, "forbidden_role")
	want(t, "a role", raw.do("PUT", "/api/v1/spaces/"+id+"/members", kipitid.SpaceMemberRequest{From: ana, To: bo, Role: "king"}, nil), http.StatusBadRequest, "invalid_member_role")

	// Nobody home knows is in it any more, then Bo is back.
	if err := acts.RemoveMember(ctx, "fit-"+bo, id, "fit-"+bo); err != nil {
		t.Fatal(err)
	}
	sync()
	if s := homeGot.got[id]; s.Name != "Vercors" || len(s.Members) != 0 {
		t.Errorf("Bo gone, home has %+v", s)
	}
	if err := acts.SetMember(ctx, "fit-"+ana, id, "fit-"+bo, spaces.Editor); err != nil {
		t.Fatal(err)
	}
	// Ana's account goes: the space is Bo's. An app that comes late has the same from its snapshot.
	want(t, "delete Ana", anaClient.do("DELETE", "/api/me", map[string]string{"password": password}, nil), http.StatusNoContent)
	sync()
	late, _, lateGot := connect("fit")
	if err := late.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	trip.Members = []spaces.Member{{PersonID: "fit-" + bo, Role: spaces.Owner}}
	for app, got := range map[string]*fitSpaces{"fit": fitGot, "home": homeGot, "late": lateGot} {
		if !reflect.DeepEqual(got.got, map[string]spaces.Space{id: trip}) || got.own != nil {
			t.Errorf("%s has %+v, %v, want %+v", app, got.got, got.own, trip)
		}
	}

	if err := acts.Delete(ctx, "fit-"+bo, id); err != nil {
		t.Fatal(err)
	}
	sync()
	for app, got := range map[string]*fitSpaces{"fit": fitGot, "home": homeGot} {
		if !reflect.DeepEqual(got.own, []string{id}) {
			t.Errorf("deleted, %s was told %v", app, got.own)
		}
	}
}
