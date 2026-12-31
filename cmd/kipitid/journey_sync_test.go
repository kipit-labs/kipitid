package main

// The apps' sync over the real wire(): an app takes a snapshot, is poked after each change, pulls the changes, and
// writes friendships as its users.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zitadel/oidc/v3/pkg/client/rp"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

const grafanaSecret = "grafana-secret-0123456789abcdef01234567"

// withGrafana adds "grafana", an oidc client: any app, sign-in only.
func withGrafana(c *config.Config) {
	c.Clients = append(c.Clients, domain.OIDCClient{ID: "grafana", Profile: "oidc", Name: "Grafana", Secrets: []string{grafanaSecret},
		RedirectURIs: []string{callback}})
	c.SecretKey = secretKey
}

// grafana is the app "grafana" calling kipitid's API with its client credentials.
func (a *testApp) grafana(t *testing.T) *client {
	c := a.client(t)
	c.clientID, c.secret = "grafana", grafanaSecret
	return c
}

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
	anaSession := ana.sessionID()
	want(t, "sign out", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	poked(t, poke, "after the changes")
	es, cursor, _ = changes(t, trek, cursor)
	if got := kinds(es); got != "friendship.upserted user.upserted user.banned user.sessions_revoked user.sessions_revoked" {
		t.Fatalf("changes = %s", got)
	}
	if !es[0].Friendship.Accepted || es[1].User.Name != "Ana B" || es[2].Subject != boID || es[4].Subject != anaID {
		t.Errorf("changes = %+v", es)
	}
	// A ban ends all of Bo's sessions; Ana's sign-out, the one she signed out of.
	if es[3].Subject != boID || es[3].SID != "" || es[4].SID != anaSession {
		t.Errorf("sessions ended: ban %+v, sign-out %+v (session %s)", es[3], es[4], anaSession)
	}
	// A password reset with no kipitid session left to end (as when a thief's ran out) still ends the apps' sessions.
	var link struct{ Link string }
	want(t, "reset link", admin.do("POST", "/api/admin/users/"+anaID+"/password-link", map[string]bool{}, &link), http.StatusOK)
	want(t, "reset", app.client(t).do("POST", "/api/auth/password/reset", map[string]string{"token": tokenIn(t, link.Link),
		"password": "a new password"}, nil), http.StatusOK)
	es, cursor, _ = changes(t, trek, cursor)
	if kinds(es) != "user.sessions_revoked" || es[0].Subject != anaID || es[0].SID != "" {
		t.Fatalf("after the reset: %+v", es)
	}

	// The app unfriends for her: the change comes back as an event, like any other. Her profile isn't the app's to
	// change: kipitid's account page is its only place.
	want(t, "banned acts", trek.do("DELETE", "/api/v1/friendships", kipitid.FriendshipRequest{From: boID, To: anaID}, nil),
		http.StatusForbidden, "user_banned")
	want(t, "unfriend", trek.do("DELETE", "/api/v1/friendships", kipitid.FriendshipRequest{From: anaID, To: boID}, nil), http.StatusNoContent)
	want(t, "profile", trek.do("PATCH", "/api/v1/users/"+anaID, map[string]string{"unit": "lb"}, nil), http.StatusNotFound, "not_found")
	var imported kipitid.ImportReply
	want(t, "import", trek.do("POST", "/api/v1/import/friendships", kipitid.ImportRequest{Friendships: []kipitid.Friendship{
		{Requester: admin.me().ID, Addressee: anaID}, {Requester: boID, Addressee: anaID}}}, &imported), http.StatusOK) // Bo is banned: skipped
	es, cursor, _ = changes(t, trek, cursor)
	if got := kinds(es); got != "friendship.deleted friendship.upserted" || imported.Merged != 1 {
		t.Fatalf("changes = %s, %+v", got, imported)
	}
	if me := ana.do("GET", "/api/me", nil, nil); me.status != http.StatusUnauthorized {
		t.Errorf("Ana signed out: %s", me)
	}

	// The app never said it knows blocks: the admin sees it, until a version that does pulls.
	noBlocks := func() bool {
		var list []struct {
			ID       string
			NoBlocks bool
		}
		want(t, "apps", admin.do("GET", "/api/admin/clients", nil, &list), http.StatusOK)
		return list[0].ID == "trek" && list[0].NoBlocks
	}
	if !noBlocks() {
		t.Error("the admin isn't told trek doesn't know blocks")
	}
	want(t, "an updated app", trek.do("GET", "/api/v1/changes?after=0&with=blocks", nil, nil), http.StatusGone)
	if noBlocks() {
		t.Error("trek knows blocks now")
	}
	changes(t, trek, cursor)

	// An app holding a cursor kipitid doesn't have (kipitid was restored from a backup, or the app makes one up) takes a
	// snapshot; the others go on in the same epoch, which only the operator starts anew (kipitid epoch new).
	want(t, "a cursor from the future", trek.do("GET", "/api/v1/changes?after="+strconv.FormatInt(cursor+1e9, 10), nil, nil), http.StatusGone, "cursor_gone")
	if _, _, again := changes(t, trek, cursor); again != epoch {
		t.Errorf("an app started a new epoch: %s, was %s", again, epoch)
	}
	want(t, "snapshot", trek.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)
	if snap.Epoch != epoch || len(snap.Users) != 3 || len(snap.Friendships) != 1 {
		t.Errorf("snapshot = %+v", snap)
	}
}

// An app that isn't a kipit app signs people in and nothing more. In a kipit world, /api/v1 refuses its secret, so it
// can neither read the world nor act as anyone, and the kipit scope gives it nothing. On a plain kipitid, with no
// kipit app, there is no /api/v1, discovery names no changes endpoint and the account page has no unit or visibility.
func TestJourneyOIDCClientRefused(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withClients(c); withGrafana(c) })
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	anaID, adminID := ana.me().ID, admin.me().ID
	grafana := app.grafana(t)
	for what, r := range map[string]response{
		"snapshot":         grafana.do("GET", "/api/v1/snapshot", nil, nil),
		"changes":          grafana.do("GET", "/api/v1/changes?after=0", nil, nil),
		"befriend as Ana":  grafana.do("POST", "/api/v1/friendships", kipitid.FriendshipRequest{From: anaID, To: adminID}, nil),
		"a space of Ana's": grafana.do("POST", "/api/v1/spaces", kipitid.SpaceRequest{From: anaID, Name: "x", Kind: "flat"}, nil),
		"Ana's profile":    grafana.do("PATCH", "/api/v1/users/"+anaID, map[string]string{"unit": "lb"}, nil),
		"import": grafana.do("POST", "/api/v1/import/friendships", kipitid.ImportRequest{Friendships: []kipitid.Friendship{
			{Requester: anaID, Addressee: adminID}}}, nil),
	} {
		want(t, what, r, http.StatusForbidden, "first_party_only")
	}
	var snap kipitid.Snapshot
	want(t, "the kipit app", app.trek(t).do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)
	for _, u := range snap.Users {
		if u.Subject == anaID && u.Unit != "kg" {
			t.Errorf("Ana changed: %+v", u)
		}
	}
	if len(snap.Friendships) != 0 {
		t.Errorf("friendships = %+v", snap.Friendships)
	}

	// It signs Ana in with the standard claims; asking for kipit too gets it no kipitid_unit.
	party := app.appAs(t, "grafana", grafanaSecret)
	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	f := newFlow("grafana")
	tokens, err := rp.CodeExchange[*oidc.IDTokenClaims](f.ctx(), code(t, consent(t, b, authorize(t, b, party, f)), f), party, rp.WithCodeVerifier(f.verifier))
	if err != nil {
		t.Fatal(err)
	}
	if idt := tokens.IDTokenClaims; idt.Subject != anaID || idt.Email != "ana@kipitid.test" || idt.Name != "Ana" || idt.Claims["kipitid_unit"] != nil {
		t.Errorf("ID token = %+v", idt)
	}
	if info, err := rp.Userinfo[*oidc.UserInfo](f.ctx(), tokens.AccessToken, "Bearer", anaID, party); err != nil || info.Claims["kipitid_unit"] != nil {
		t.Errorf("userinfo = %+v, %v", info, err)
	}

	// The account page follows: unit and visibility only in a world.
	var state struct{ World bool }
	ana.do("GET", "/api/auth/state", nil, &state)
	if !state.World {
		t.Error("a world's state says world: false")
	}

	plain := newTestApp(t, withGrafana)
	plainAdmin := plain.setUp(t)
	plainAdmin.do("GET", "/api/auth/state", nil, &state)
	if state.World {
		t.Error("a plain kipitid's state says world: true")
	}
	var doc map[string]any
	want(t, "discovery", plain.browser(t).do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	if _, ok := doc["kipitid_changes_endpoint"]; ok || fmt.Sprint(doc["scopes_supported"]) != "[openid profile email groups offline_access]" {
		t.Errorf("a plain kipitid's discovery = %v", doc)
	}
	want(t, "a plain kipitid's /api/v1", plain.grafana(t).do("GET", "/api/v1/snapshot", nil, nil), http.StatusUnauthorized, "signed_out")
}
