package main

// The apps' sync over the real wire(): an app takes a snapshot, is poked after each change, pulls the changes, and
// writes friendships and profiles as its users.

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
)

// trek is the app "trek" calling kipitid's API with its client credentials.
func (a *testApp) trek(t *testing.T) *client {
	c := a.client(t)
	c.clientID, c.secret = "trek", appSecret
	return c
}

// pokes serves a poke URL and hands over each poke it takes.
func pokes(t *testing.T) (string, <-chan struct{}) {
	ch := make(chan struct{}, 100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.ContentLength == 0 {
			ch <- struct{}{}
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/api/kipitid/poke", ch
}

// poked waits for a poke, the way an app does before it pulls.
func poked(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: no poke", what)
	}
}

// changes pulls every change after cursor, as kinds and subjects.
func changes(t *testing.T, trek *client, cursor int64) ([]kipitid.Event, int64, string) {
	t.Helper()
	var out []kipitid.Event
	for {
		var ch kipitid.Changes
		want(t, "changes", trek.do("GET", "/api/v1/changes?after="+strconv.FormatInt(cursor, 10), nil, &ch), http.StatusOK)
		out, cursor = append(out, ch.Events...), ch.Cursor
		if !ch.More {
			return out, cursor, ch.Epoch
		}
	}
}

func kinds(es []kipitid.Event) string {
	var ks []string
	for _, e := range es {
		ks = append(ks, e.Kind)
	}
	return strings.Join(ks, " ")
}

func TestJourneySync(t *testing.T) {
	pokeURL, poke := pokes(t)
	app := newTestApp(t, func(c *config.Config) {
		withClients(c)
		c.Clients[0].Poke = pokeURL
	})
	poked(t, poke, "at start")
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	anaID, boID := ana.me().ID, bo.me().ID
	trek := app.trek(t)

	// First sync: a snapshot of everyone, without an email.
	var snap kipitid.Snapshot
	r := trek.do("GET", "/api/v1/snapshot", nil, &snap)
	want(t, "snapshot", r, http.StatusOK)
	if len(snap.Users) != 3 || len(snap.Friendships) != 0 || strings.Contains(r.String(), "@") {
		t.Fatalf("snapshot = %s", r)
	}
	for len(poke) > 0 { // the pokes of the sign-ups
		<-poke
	}

	// Ana asks Bo from the app; the app is poked and pulls the friendship.
	var rel struct{ Relation string }
	want(t, "request", trek.do("POST", "/api/v1/friendships", kipitid.FriendshipRequest{From: anaID, To: boID}, &rel), http.StatusOK)
	if rel.Relation != "outgoing" {
		t.Errorf("relation = %q", rel.Relation)
	}
	poked(t, poke, "after the request")
	es, cursor, epoch := changes(t, trek, snap.Cursor)
	if kinds(es) != "friendship.upserted" || es[0].Friendship.Requester != anaID || es[0].Friendship.Accepted || epoch != snap.Epoch {
		t.Fatalf("after the request: %+v", es)
	}

	// Bo accepts; Ana renames herself on kipitid's own account page; Bo is banned; Ana signs out of kipitid.
	want(t, "accept", trek.do("POST", "/api/v1/friendships/accept", kipitid.FriendshipRequest{From: boID, To: anaID}, nil), http.StatusNoContent)
	want(t, "rename", ana.do("PATCH", "/api/me", map[string]string{"name": "Ana B"}, nil), http.StatusOK)
	want(t, "ban", admin.do("PUT", "/api/admin/users/"+boID+"/ban", map[string]string{"reason": "spam"}, nil), http.StatusNoContent)
	want(t, "sign out", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	poked(t, poke, "after the changes")
	es, cursor, _ = changes(t, trek, cursor)
	if got := kinds(es); got != "friendship.upserted user.upserted user.banned user.sessions_revoked user.sessions_revoked" {
		t.Fatalf("changes = %s", got)
	}
	if !es[0].Friendship.Accepted || es[1].User.Name != "Ana B" || es[2].Subject != boID || es[4].Subject != anaID {
		t.Errorf("changes = %+v", es)
	}

	// The app changes Ana's profile and unfriends for her: the change comes back as an event, like any other.
	want(t, "banned acts", trek.do("DELETE", "/api/v1/friendships", kipitid.FriendshipRequest{From: boID, To: anaID}, nil),
		http.StatusForbidden, "user_banned")
	want(t, "unfriend", trek.do("DELETE", "/api/v1/friendships", kipitid.FriendshipRequest{From: anaID, To: boID}, nil), http.StatusNoContent)
	want(t, "profile", trek.do("PATCH", "/api/v1/users/"+anaID, map[string]string{"unit": "lb"}, nil), http.StatusOK)
	var imported kipitid.ImportReply
	want(t, "import", trek.do("POST", "/api/v1/import/friendships", kipitid.ImportRequest{Friendships: []kipitid.Friendship{
		{Requester: boID, Addressee: anaID}}}, &imported), http.StatusOK)
	es, cursor, _ = changes(t, trek, cursor)
	if got := kinds(es); got != "friendship.deleted user.upserted friendship.upserted" || es[1].User.Unit != "lb" || imported.Merged != 1 {
		t.Fatalf("changes = %s, %+v", got, imported)
	}
	if me := ana.do("GET", "/api/me", nil, nil); me.status != http.StatusUnauthorized {
		t.Errorf("Ana signed out: %s", me)
	}

	// An app holding a cursor kipitid doesn't have (kipitid was restored from a backup, or the app makes one up) takes a
	// snapshot; the others go on in the same epoch, which only the operator starts anew (kipitid epoch new).
	want(t, "a cursor from the future", trek.do("GET", "/api/v1/changes?after="+strconv.FormatInt(cursor+1e9, 10), nil, nil), http.StatusGone, "cursor_gone")
	if _, _, again := changes(t, trek, cursor); again != epoch {
		t.Errorf("an app started a new epoch: %s, was %s", again, epoch)
	}
	app.clock.advance(31 * 24 * time.Hour)
	want(t, "a pruned cursor", trek.do("GET", "/api/v1/changes?after="+strconv.FormatInt(snap.Cursor, 10), nil, nil), http.StatusGone, "cursor_gone")
	if es, _, _ := changes(t, trek, cursor); len(es) != 0 {
		t.Errorf("the newest cursor works on: %+v", es)
	}
	want(t, "snapshot", trek.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)
	if snap.Epoch != epoch || len(snap.Users) != 3 || len(snap.Friendships) != 1 {
		t.Errorf("snapshot = %+v", snap)
	}
}
