package main

import (
	"image"
	"image/png"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
)

// One group for several apps: an admin makes "family" and puts Ana in it; kipitiny links kipitchat for the family
// only. The app's copy holds the family (and the admins), not Bo. Ana taken out, the app is poked, finds a new epoch
// and takes a snapshot without her. Open to everyone again, it gets Bo too.
func TestJourneySharedGroup(t *testing.T) {
	app := newTestApp(t, withProvision)
	admin := app.setUp(t)
	ana, bo := app.join(t, admin, "ana@kipitid.test", "Ana"), app.join(t, admin, "bo@kipitid.test", "Bo")
	anaID, adminID := ana.me().ID, admin.me().ID
	pokeURL, poke := pokes(t)

	want(t, "a member makes a group", ana.do("POST", "/api/admin/shared-groups", map[string]string{"name": "family"}, nil), http.StatusForbidden, "admin_only")
	want(t, "make it", admin.do("POST", "/api/admin/shared-groups", map[string]string{"name": "family"}, nil), http.StatusNoContent)
	want(t, "make it again", admin.do("POST", "/api/admin/shared-groups", map[string]string{"name": "family"}, nil), http.StatusConflict, "group_taken")
	var groups []string
	want(t, "the groups to give", admin.do("GET", "/api/admin/groups", nil, &groups), http.StatusOK)
	if !slices.Contains(groups, "family") {
		t.Fatalf("groups = %v", groups)
	}
	want(t, "Ana in", admin.do("PUT", "/api/admin/users/"+anaID+"/groups/family", nil, nil), http.StatusNoContent)

	tool := app.client(t)
	tool.bearer = provisionSecret
	want(t, "the groups to pick from", tool.do("GET", "/api/provision/groups", nil, &groups), http.StatusOK)
	if !slices.Equal(groups, []string{"family"}) {
		t.Errorf("provision groups = %v", groups)
	}
	var made struct{ ClientID, ClientSecret string }
	want(t, "link kipitchat", tool.do("POST", "/api/provision/clients", map[string]any{"profile": "kipit", "clientId": "kipitchat",
		"appUrl": strings.TrimSuffix(pokeURL, "/api/kipitid/poke"), "restricted": true, "allowedGroups": []string{"family"}}, &made), http.StatusCreated)
	poked(t, poke, "a provisioned app")
	chat := app.client(t)
	chat.clientID, chat.secret = made.ClientID, made.ClientSecret

	snapshot := func(what string, ids ...string) kipitid.Snapshot {
		t.Helper()
		var snap kipitid.Snapshot
		want(t, what, chat.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)
		var got []string
		for _, u := range snap.Users {
			got = append(got, u.Subject)
		}
		slices.Sort(ids)
		if slices.Sort(got); !slices.Equal(got, ids) {
			t.Errorf("%s: the app has %v, want %v", what, got, ids)
		}
		return snap
	}
	first := snapshot("the family's snapshot", anaID, adminID)
	want(t, "Bo renames", bo.do("PATCH", "/api/me", map[string]string{"name": "Bob"}, nil), http.StatusOK)
	want(t, "Ana renames", ana.do("PATCH", "/api/me", map[string]string{"name": "Anna"}, nil), http.StatusOK)
	es, cursor, epoch := changes(t, chat, first.Cursor)
	if len(es) != 1 || es[0].Subject != anaID || epoch != first.Epoch {
		t.Errorf("changes = %+v, epoch %q, the snapshot's %q", es, epoch, first.Epoch)
	}
	want(t, "Bo's way back to it", bo.do("GET", "/api/me/back/kipitchat", nil, nil), http.StatusNotFound)
	want(t, "Ana's", ana.do("GET", "/api/me/back/kipitchat", nil, nil), http.StatusOK)
	var b strings.Builder
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	// Their Apps pages too: it is there for Ana alone, and its logo with it.
	want(t, "a logo", admin.do("PUT", "/api/admin/clients/kipitchat/logo", b.String(), nil), http.StatusNoContent)
	for name, c := range map[string]struct {
		who  *client
		apps int
		logo int
	}{"Ana": {ana, 1, http.StatusOK}, "Bo": {bo, 0, http.StatusNotFound}} {
		var open []struct{ ID, URL, Logo string }
		want(t, name+"'s apps", c.who.do("GET", "/api/me/open-apps", nil, &open), http.StatusOK)
		if len(open) != c.apps || c.apps == 1 && (open[0].ID != "kipitchat" || open[0].URL == "" || open[0].Logo == "") {
			t.Errorf("%s's apps: %+v", name, open)
		}
		want(t, name+"'s logo of it", c.who.do("GET", "/api/me/open-apps/kipitchat/logo", nil, nil), c.logo)
	}

	want(t, "delete a group an app lets in", admin.do("DELETE", "/api/admin/shared-groups/family", nil, nil), http.StatusConflict, "group_used")
	for len(poke) > 0 { // those of the renames
		<-poke
	}
	want(t, "Ana out", admin.do("DELETE", "/api/admin/users/"+anaID+"/groups/family", nil, nil), http.StatusNoContent)
	poked(t, poke, "someone lost access")
	var ch kipitid.Changes
	want(t, "changes", chat.do("GET", "/api/v1/changes?after="+strconv.FormatInt(cursor, 10), nil, &ch), http.StatusOK)
	if ch.Epoch == first.Epoch {
		t.Error("the same epoch once Ana lost access: the app keeps her signed in")
	}
	snapshot("without Ana", adminID)

	want(t, "open to everyone", tool.do("PUT", "/api/provision/clients/kipitchat/access", map[string]any{"restricted": false}, nil), http.StatusOK)
	snapshot("everyone", anaID, adminID, bo.me().ID)
	want(t, "delete the group", admin.do("DELETE", "/api/admin/shared-groups/family", nil, nil), http.StatusNoContent)
}
