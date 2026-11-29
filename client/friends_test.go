package client_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// friendsEnv is an app connected to clienttest's kipitid: its copy is copyApp, its friend actions Friends.
type friendsEnv struct {
	k       *clienttest.Kipitid
	app     *copyApp
	repo    *socialtest.Fake
	p       *client.Puller
	friends *client.Friends
	log     *bytes.Buffer
	// refuse makes kipitid unreachable for imports.
	refuse bool
}

type refuseImports struct{ on *bool }

func (r refuseImports) RoundTrip(req *http.Request) (*http.Response, error) {
	if *r.on && strings.HasSuffix(req.URL.Path, "/import/friendships") {
		return nil, errors.New("kipitid down")
	}
	return http.DefaultTransport.RoundTrip(req)
}

func newFriendsEnv(t *testing.T, subjects ...string) *friendsEnv {
	k := clienttest.NewKipitid(t, clientID, secret)
	for _, s := range subjects {
		k.SetUser(user(s, strings.ToUpper(s[:1])+s[1:]))
	}
	repo := socialtest.NewFake()
	app := &copyApp{repo: repo, add: repo.AddPersonWithID, users: map[string]client.User{}}
	e := &friendsEnv{k: k, app: app, repo: repo, log: &bytes.Buffer{}}
	c := client.New(client.Config{Issuer: k.URL, ClientID: clientID, ClientSecret: secret, AppURL: "http://app.test",
		HTTPClient: &http.Client{Transport: refuseImports{&e.refuse}}}, &fakeApp{})
	store := failRepo{repo, app}
	e.p = c.Puller(app, store)
	e.p.Log = slog.New(slog.NewTextHandler(e.log, nil))
	e.friends = e.p.Friends(social.NewService(store, time.Now))
	return e
}

// kipitid is the friendships kipitid holds, as "a>b" (a asked b), "a>b+" once accepted.
func (e *friendsEnv) kipitid() string {
	var out []string
	for _, f := range e.k.Friendships() {
		s := f.Requester + ">" + f.Addressee
		if f.Accepted {
			s += "+"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// The friend actions go to kipitid by subject, and the app's copy has the result when they return: the UI
// refetches at once, before any poke.
func TestFriendsWriteThenRead(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo")
	ctx := context.Background()
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	relation := func(viewer, other string) social.Relation {
		t.Helper()
		rel, err := e.friends.Relation(ctx, "app-"+viewer, "app-"+other)
		if err != nil {
			t.Fatal(err)
		}
		return rel
	}
	if rel, err := e.friends.AddFriend(ctx, "app-ana", "app-bo"); rel != social.RelationOutgoing || err != nil {
		t.Fatalf("ask = %q, %v", rel, err)
	}
	if rel := relation("bo", "ana"); rel != social.RelationIncoming || e.kipitid() != "ana>bo" {
		t.Errorf("asked: the copy says %q, kipitid %q", rel, e.kipitid())
	}
	if rel, err := e.friends.AddFriend(ctx, "app-bo", "app-ana"); rel != social.RelationFriends || err != nil {
		t.Fatalf("accept = %q, %v", rel, err)
	}
	if cs, err := e.friends.Connections(ctx, "app-ana"); err != nil || len(cs.Friends) != 1 || cs.Friends[0].ID != "app-bo" {
		t.Errorf("friends = %+v, %v", cs, err)
	}
	if err := e.friends.RemoveFriend(ctx, "app-ana", "app-bo"); err != nil {
		t.Fatal(err)
	}
	if rel := relation("ana", "bo"); rel != social.RelationNone || e.kipitid() != "" {
		t.Errorf("unfriended: the copy says %q, kipitid %q", rel, e.kipitid())
	}

	if err := e.friends.RemoveFriend(ctx, "app-ana", "app-bo"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("remove again: %v", err)
	}
	if _, err := e.friends.AddFriend(ctx, "app-ana", "app-ana"); !errors.Is(err, social.ErrSelfFriend) {
		t.Errorf("self: %v", err)
	}
	for name, err := range map[string]error{
		"add signed out":    second(e.friends.AddFriend(ctx, "", "app-bo")),
		"remove signed out": e.friends.RemoveFriend(ctx, "", "app-bo"),
	} {
		if !errors.Is(err, social.ErrUnauthorized) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, err := range map[string]error{
		"add a stranger":       second(e.friends.AddFriend(ctx, "app-ana", "app-nobody")),
		"remove as a stranger": e.friends.RemoveFriend(ctx, "app-nobody", "app-bo"),
	} {
		if !errors.Is(err, social.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	e.app.failOn = "Subject"
	if _, err := e.friends.AddFriend(ctx, "app-ana", "app-bo"); !errors.Is(err, errBoom) {
		t.Errorf("the app's storage failing: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

// kipitid took the write, so it stands though the pull after it fails: the app logs it, and the next poke brings it.
func TestFriendsPullFails(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo")
	ctx := context.Background()
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	e.app.failOn = "SetCursor"
	if rel, err := e.friends.AddFriend(ctx, "app-ana", "app-bo"); rel != social.RelationOutgoing || err != nil {
		t.Errorf("ask = %q, %v", rel, err)
	}
	if !strings.Contains(e.log.String(), "boom") || e.kipitid() != "ana>bo" {
		t.Errorf("log %q, kipitid %q", e.log.String(), e.kipitid())
	}
}

// A profile setting goes to kipitid as the user's subject, and the copy has it when it returns.
func TestUpdateProfile(t *testing.T) {
	e := newFriendsEnv(t, "ana")
	ctx := context.Background()
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	name, public := "Ana B", social.VisibilityPublic
	u, err := e.p.UpdateProfile(ctx, "app-ana", client.ProfileRequest{Name: &name, Visibility: &public})
	if err != nil || u.Name != name || e.app.users["ana"].Name != name || e.app.users["ana"].Visibility != public {
		t.Errorf("profile = %+v, %v; the copy has %+v", u, err, e.app.users["ana"])
	}
	if _, err := e.p.UpdateProfile(ctx, "app-nobody", client.ProfileRequest{}); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	unit := "stone"
	var apiErr *client.APIError
	if _, err := e.p.UpdateProfile(ctx, "app-ana", client.ProfileRequest{Unit: &unit}); !errors.As(err, &apiErr) || apiErr.Code != "invalid_unit" {
		t.Errorf("a bad unit: %v", err)
	}
}

// linked makes the app's user of each subject before any sync, as its sign-in does for those who signed in with
// kipitid, and a user of its own without one.
func (e *friendsEnv) linked(subjects ...string) {
	for _, s := range subjects {
		e.app.users[s] = user(s, s)
		e.repo.AddPersonWithID("app-"+s, s, social.VisibilityFriends)
	}
	e.repo.AddPersonWithID("local", "Local", social.VisibilityFriends)
}

func (e *friendsEnv) befriend(t *testing.T, a, b string, accepted bool) {
	t.Helper()
	ctx := context.Background()
	if err := e.repo.CreateFriendship(ctx, social.Friendship{RequesterID: a, AddresseeID: b, CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if accepted {
		if err := e.repo.AcceptFriendship(ctx, a, b, t0); err != nil {
			t.Fatal(err)
		}
	}
}

// The first sync pushes the app's friendships between linked users to kipitid before its snapshot, which would
// otherwise drop them; later syncs don't. Someone linking later pushes theirs with Linked.
func TestImportFriendships(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo", "cy", "dee")
	ctx := context.Background()
	e.linked("ana", "bo", "cy")
	e.befriend(t, "app-bo", "app-ana", false)
	e.befriend(t, "app-ana", "app-cy", true)
	e.befriend(t, "app-ana", "local", true)
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.kipitid(); got != "bo>ana ana>cy+" {
		t.Errorf("kipitid after the first sync: %q", got)
	}
	if e.friendshipOf("app-bo", "app-ana") != "app-bo>app-ana" || e.friendshipOf("app-ana", "local") != "app-ana>local+" {
		t.Error("the app lost its friendships")
	}

	// Dee's user had a friend of its own when she linked it to her kipitid account: Linked pushes it.
	e.app.users["dee"] = user("dee", "Dee")
	e.befriend(t, "app-dee", "app-cy", false)
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.kipitid(); got != "bo>ana ana>cy+" {
		t.Errorf("a later sync imported: %q", got)
	}
	if n, err := e.p.Linked(ctx, "app-dee"); n != 1 || err != nil {
		t.Errorf("Linked = %d, %v", n, err)
	}
	if got := e.kipitid(); got != "bo>ana ana>cy+ dee>cy" {
		t.Errorf("after Linked: %q", got)
	}
	if n, err := e.p.Linked(ctx, "local"); n != 0 || !errors.Is(err, social.ErrNotFound) {
		t.Errorf("Linked without a subject = %d, %v", n, err)
	}
}

func (e *friendsEnv) friendshipOf(a, b string) string {
	f, err := e.repo.GetFriendship(context.Background(), a, b)
	if err != nil {
		return ""
	}
	s := f.RequesterID + ">" + f.AddresseeID
	if f.Accepted {
		s += "+"
	}
	return s
}

// An accepted friendship keeps who asked: the import lists each linked user's connections, and the pair comes first
// from whichever of the two the app lists first (copyApp sorts them), the addressee here.
func TestImportKeepsRequester(t *testing.T) {
	e := newFriendsEnv(t, "ana", "cy", "dee")
	ctx := context.Background()
	e.linked("ana", "cy")
	e.befriend(t, "app-cy", "app-ana", true)
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.kipitid(); got != "cy>ana+" {
		t.Errorf("kipitid after the first sync: %q", got)
	}
	e.app.users["dee"] = user("dee", "Dee")
	e.repo.AddPersonWithID("app-dee", "dee", social.VisibilityFriends)
	e.befriend(t, "app-cy", "app-dee", true)
	if _, err := e.p.Linked(ctx, "app-dee"); err != nil {
		t.Fatal(err)
	}
	if got := e.kipitid(); got != "cy>ana+ cy>dee+" {
		t.Errorf("after Linked: %q", got)
	}
}

// The import stops with the app's storage failing, and the first sync tries again.
func TestImportFriendshipsFailures(t *testing.T) {
	for _, method := range []string{"Subjects", "UserID", "Subject", "Subject app-bo", "ListConnections", "GetFriendship"} {
		t.Run(method, func(t *testing.T) {
			e := newFriendsEnv(t, "ana", "bo")
			e.linked("ana", "bo")
			e.befriend(t, "app-ana", "app-bo", true)
			e.app.failOn = method
			if err := e.p.Sync(context.Background()); !errors.Is(err, errBoom) {
				t.Errorf("sync: %v", err)
			}
			if _, err := e.p.Linked(context.Background(), "app-ana"); method != "Subjects" && method != "UserID" && !errors.Is(err, errBoom) {
				t.Errorf("Linked: %v", err)
			}
			e.app.failOn = ""
			if err := e.p.Sync(context.Background()); err != nil || e.kipitid() != "ana>bo+" {
				t.Errorf("again: %v, kipitid %q", err, e.kipitid())
			}
		})
	}
}

// An app with more friendships than kipitid takes in one import (5000) sends them in parts, and its first sync goes
// on to the snapshot, bans and sign-outs with it.
func TestImportFriendshipsInParts(t *testing.T) {
	var subjects []string
	for i := range 101 { // 5050 pairs
		subjects = append(subjects, "p"+strconv.Itoa(i))
	}
	e := newFriendsEnv(t, subjects...)
	e.linked(subjects...)
	for i, a := range subjects {
		for _, b := range subjects[i+1:] {
			e.befriend(t, "app-"+a, "app-"+b, true)
		}
	}
	e.k.SignOutEverywhere("p0")
	if err := e.p.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(e.k.Friendships()); n != 5050 || len(e.app.revoked) != 1 {
		t.Errorf("kipitid holds %d friendships; the app signed out %v", n, e.app.revoked)
	}
}

// A first sync whose import went in but whose snapshot failed tries again; an unfriending in between stays: kipitid
// already has those users' friendships, and the copy's stale pair isn't brought back.
func TestImportRetriedKeepsUnfriending(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo")
	ctx := context.Background()
	e.linked("ana", "bo")
	e.befriend(t, "app-ana", "app-bo", true)
	e.app.failOn = "UpsertUser"
	if err := e.p.Sync(ctx); !errors.Is(err, errBoom) || e.kipitid() != "ana>bo+" {
		t.Fatalf("first sync = %v, kipitid %q", err, e.kipitid())
	}
	e.app.failOn = ""
	if err := e.friends.RemoveFriend(ctx, "app-ana", "app-bo"); err != nil {
		t.Fatal(err)
	}
	if e.kipitid() != "" || e.friendshipOf("app-ana", "app-bo") != "" {
		t.Errorf("unfriending undone: kipitid %q, the app %q", e.kipitid(), e.friendshipOf("app-ana", "app-bo"))
	}
}

// An app that lost its cursor (its database restored from an old backup) syncs from nothing again, its old copy
// importing nothing: a friendship removed since stays removed. A user linked after that still brings theirs.
func TestImportAfterLostCursor(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo")
	ctx := context.Background()
	e.linked("ana", "bo")
	e.befriend(t, "app-ana", "app-bo", true)
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.friends.RemoveFriend(ctx, "app-ana", "app-bo"); err != nil {
		t.Fatal(err)
	}
	e.befriend(t, "app-ana", "app-bo", true) // the backup's copy
	e.app.cursor = client.Cursor{}
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if e.kipitid() != "" || e.friendshipOf("app-ana", "app-bo") != "" {
		t.Errorf("brought back: kipitid %q, the app %q", e.kipitid(), e.friendshipOf("app-ana", "app-bo"))
	}
	// The resync took everyone of the copy as imported; Bo then links his old account, which asked Ana: Linked
	// still carries it over.
	e.befriend(t, "app-bo", "app-ana", false)
	if n, err := e.p.Linked(ctx, "app-bo"); n != 1 || err != nil || e.kipitid() != "bo>ana" {
		t.Errorf("Linked = %d, %v; kipitid %q", n, err, e.kipitid())
	}
}

// A Linked that failed fails the app's link step, which tries again: nothing went in twice, and it all goes in then.
func TestLinkedRetried(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo")
	ctx := context.Background()
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	e.befriend(t, "app-bo", "app-ana", true)
	e.refuse = true
	if n, err := e.p.Linked(ctx, "app-bo"); n != 0 || !errors.Is(err, client.ErrUnavailable) {
		t.Errorf("Linked with kipitid down = %d, %v", n, err)
	}
	e.refuse = false
	if n, err := e.p.Linked(ctx, "app-bo"); n != 1 || err != nil || e.kipitid() != "bo>ana+" {
		t.Errorf("again = %d, %v; kipitid %q", n, err, e.kipitid())
	}
}
