package main

// The client module's friends, as an app connected to kipitid runs them, against the real wire(): its friendships
// carried over on the first sync, its friend buttons and profile settings through kipitid, read back at once.

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

func TestJourneyClientFriends(t *testing.T) {
	app := newTestApp(t, func(cfg *config.Config) {
		cfg.Clients = []domain.OIDCClient{{ID: "fit", Secrets: []string{appSecret},
			RedirectURIs: []string{"http://fit.test" + kipitid.CallbackPath}}}
		cfg.SecretKey = secretKey
	})
	c := kipitid.New(kipitid.Config{Issuer: issuer, ClientID: "fit", ClientSecret: appSecret, AppURL: "http://fit.test",
		HTTPClient: &http.Client{Transport: app.transport()}}, &fitApp{})
	ctx := context.Background()
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana").me().ID
	bo := app.join(t, admin, "bo@kipitid.test", "Bo").me().ID
	cy := app.join(t, admin, "cy@kipitid.test", "Cy").me().ID

	// Ana and Bo signed in to the app before it synced, and were friends there already.
	people := newFitPeople()
	for id, name := range map[string]string{ana: "Ana", bo: "Bo"} {
		people.users[id] = kipitid.User{Subject: id, Name: name}
		people.repo.AddPersonWithID("fit-"+id, name, social.VisibilityFriends)
	}
	befriend := func(a, b string, accepted bool) {
		t.Helper()
		if err := people.repo.CreateFriendship(ctx, social.Friendship{RequesterID: "fit-" + a, AddresseeID: "fit-" + b,
			CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if accepted {
			if err := people.repo.AcceptFriendship(ctx, "fit-"+a, "fit-"+b, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	befriend(ana, bo, true)
	puller := c.Puller(people, people.repo)
	if err := puller.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	// kipitid holds what the first sync pushed: an app syncing from nothing gets it.
	atKipitid := func(a, b string) string {
		t.Helper()
		other := newFitPeople()
		if err := c.Puller(other, other.repo).Sync(ctx); err != nil {
			t.Fatal(err)
		}
		f, err := other.repo.GetFriendship(ctx, "fit-"+a, "fit-"+b)
		switch {
		case err != nil:
			return ""
		case f.Accepted:
			return "friends"
		}
		return "pending"
	}
	if got := atKipitid(ana, bo); got != "friends" || len(people.users) != 4 {
		t.Fatalf("after the first sync, kipitid says %q; the app has %d users", got, len(people.users))
	}

	// The friend buttons go through kipitid, and the app's copy has the change when they return.
	friends := puller.Friends(social.NewService(people.repo, time.Now))
	relation := func(viewer, other string) social.Relation {
		t.Helper()
		rel, err := friends.Relation(ctx, "fit-"+viewer, "fit-"+other)
		if err != nil {
			t.Fatal(err)
		}
		return rel
	}
	if rel, err := friends.AddFriend(ctx, "fit-"+cy, "fit-"+ana); rel != social.RelationOutgoing || err != nil {
		t.Fatalf("Cy asks = %q, %v", rel, err)
	}
	if rel := relation(ana, cy); rel != social.RelationIncoming {
		t.Errorf("Ana sees %q", rel)
	}
	if rel, err := friends.AddFriend(ctx, "fit-"+ana, "fit-"+cy); rel != social.RelationFriends || err != nil {
		t.Fatalf("Ana accepts = %q, %v", rel, err)
	}
	if err := friends.RemoveFriend(ctx, "fit-"+bo, "fit-"+ana); err != nil {
		t.Fatal(err)
	}
	if relation(ana, bo) != social.RelationNone || relation(cy, ana) != social.RelationFriends || atKipitid(ana, bo) != "" {
		t.Errorf("Ana-Bo %q, Cy-Ana %q", relation(ana, bo), relation(cy, ana))
	}
	if _, err := friends.AddFriend(ctx, "fit-"+ana, "fit-"+ana); !errors.Is(err, social.ErrSelfFriend) {
		t.Errorf("self = %v", err)
	}

	// The app restored from an old backup syncs from nothing again: its old copy brings back nothing removed since.
	befriend(ana, bo, true)
	people.cursor = kipitid.Cursor{}
	if err := puller.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := atKipitid(ana, bo); got != "" || relation(ana, bo) != social.RelationNone {
		t.Errorf("after a lost cursor, kipitid says %q, the app %q", got, relation(ana, bo))
	}

	name := "Ana B"
	if u, err := puller.UpdateProfile(ctx, "fit-"+ana, kipitid.ProfileRequest{Name: &name}); err != nil || u.Name != name ||
		people.users[ana].Name != name {
		t.Errorf("profile = %+v, %v; the app has %+v", u, err, people.users[ana])
	}

	// Cy's user of the app had asked Bo before Cy linked it: Linked carries it over.
	befriend(cy, bo, false)
	if n, err := puller.Linked(ctx, "fit-"+cy); n != 1 || err != nil {
		t.Fatalf("Linked = %d, %v", n, err)
	}
	if got := atKipitid(cy, bo); got != "pending" {
		t.Errorf("after Linked, kipitid says %q", got)
	}
}
