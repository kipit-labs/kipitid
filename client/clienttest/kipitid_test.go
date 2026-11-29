package clienttest_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"
)

var t0 = time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)

func newKipitid(t *testing.T) (*clienttest.Kipitid, *client.Client) {
	k := clienttest.NewKipitid(t, "fit", "fit-secret")
	k.Now = func() time.Time { return t0 }
	c := client.New(client.Config{Issuer: k.URL, ClientID: "fit", ClientSecret: "fit-secret", AppURL: "http://app.test"}, nil)
	return k, c
}

func person(subject, name string) client.User {
	return client.User{Subject: subject, Name: name, Unit: "kg", Visibility: social.VisibilityFriends}
}

// get reads one of the fake's API answers into out, and returns its status.
func get(t *testing.T, k *clienttest.Kipitid, path, secret string, out any) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, k.URL+"/api/v1"+path, nil)
	req.SetBasicAuth("fit", secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil && res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return res.StatusCode
}

func code(err error) string {
	var e *client.APIError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// The fake's writes run social's rules and kipitid's: who may act, the profile's fields, the import's merge.
func TestKipitidWrites(t *testing.T) {
	k, c := newKipitid(t)
	ctx := context.Background()
	if ok, err := c.IsKipitid(ctx); !ok || err != nil {
		t.Fatalf("IsKipitid = %v, %v", ok, err)
	}
	for _, s := range []string{"ana", "bo", "cy", "dee"} {
		k.SetUser(person(s, strings.ToUpper(s[:1])+s[1:]))
	}
	if rel, err := c.AddFriend(ctx, "ana", "bo"); rel != social.RelationOutgoing || err != nil {
		t.Errorf("ask = %q, %v", rel, err)
	}
	for name, err := range map[string]error{
		"accept one's own request": c.AcceptFriend(ctx, "ana", "bo"),
		"accept":                   c.AcceptFriend(ctx, "bo", "ana"),
		"remove nothing":           c.RemoveFriend(ctx, "cy", "ana"),
	} {
		if want := name != "accept"; (err != nil) != want || want && !errors.Is(err, social.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := c.AddFriend(ctx, "ana", "ana"); !errors.Is(err, social.ErrSelfFriend) {
		t.Errorf("self: %v", err)
	}
	if _, err := c.AddFriend(ctx, "ana", "nobody"); !errors.Is(err, social.ErrNotFound) || code(err) != "not_found" {
		t.Errorf("befriend nobody: %v", err)
	}
	if _, err := c.AddFriend(ctx, "nobody", "ana"); !errors.Is(err, social.ErrNotFound) || code(err) != "unknown_user" {
		t.Errorf("act as nobody: %v", err)
	}
	if err := c.RemoveFriend(ctx, "nobody", "ana"); code(err) != "unknown_user" {
		t.Errorf("remove as nobody: %v", err)
	}
	if err := c.AcceptFriend(ctx, "nobody", "ana"); code(err) != "unknown_user" {
		t.Errorf("accept as nobody: %v", err)
	}
	if rel, err := c.AddFriend(ctx, "cy", "ana"); rel != social.RelationOutgoing || err != nil {
		t.Errorf("cy asks = %q, %v", rel, err)
	}
	if err := c.RemoveFriend(ctx, "ana", "cy"); err != nil {
		t.Errorf("decline: %v", err)
	}

	name, lb := "  Ana B ", "lb"
	if u, err := c.UpdateProfile(ctx, "ana", client.ProfileRequest{Name: &name, Unit: &lb}); err != nil || u.Name != "Ana B" || u.Unit != "lb" {
		t.Errorf("profile = %+v, %v", u, err)
	}
	if u, _ := k.User("ana"); u.Name != "Ana B" {
		t.Errorf("kipitid holds %+v", u)
	}
	long, de, everyone, empty := strings.Repeat("é", 81), "de", social.Visibility("everyone"), ""
	for want, p := range map[string]client.ProfileRequest{
		// The first bad field is the one refused, in auth.Profile.Apply's order.
		"name_too_long":      {Name: &long, Language: &de, Unit: &de, Visibility: &everyone},
		"invalid_language":   {Language: &de, Unit: &de, Visibility: &everyone},
		"invalid_unit":       {Unit: &de, Visibility: &everyone},
		"invalid_visibility": {Visibility: &everyone},
	} {
		if _, err := c.UpdateProfile(ctx, "ana", p); code(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
	if u, err := c.UpdateProfile(ctx, "ana", client.ProfileRequest{Language: &empty}); err != nil || u.Name != "Ana B" {
		t.Errorf("no language = %+v, %v", u, err)
	}
	if _, err := c.UpdateProfile(ctx, "nobody", client.ProfileRequest{}); code(err) != "unknown_user" {
		t.Errorf("nobody's profile: %v", err)
	}

	cy := person("cy", "Cy")
	cy.Banned = true
	k.SetUser(cy)
	if _, err := c.AddFriend(ctx, "cy", "ana"); code(err) != "user_banned" {
		t.Errorf("banned: %v", err)
	}
	for _, step := range []struct {
		fs     []client.Friendship
		merged int
	}{
		{[]client.Friendship{{Requester: "dee", Addressee: "bo"}, {Requester: "bo", Addressee: "cy", Accepted: true},
			{Requester: "ana", Addressee: "ana"}, {Requester: "ana", Addressee: "nobody"}}, 1},
		{[]client.Friendship{{Requester: "dee", Addressee: "bo"}}, 0},                  // pending as it was
		{[]client.Friendship{{Requester: "bo", Addressee: "dee"}}, 1},                  // pending both ways: accepted
		{[]client.Friendship{{Requester: "dee", Addressee: "bo", Accepted: true}}, 0},  // accepted already
		{[]client.Friendship{{Requester: "ana", Addressee: "dee", Accepted: true}}, 1}, // new, accepted
		{[]client.Friendship{{Requester: "cy", Addressee: "dee"}}, 0},                  // banned: skipped
	} {
		if n, err := c.ImportFriendships(ctx, client.ImportRequest{Friendships: step.fs}); n != step.merged || err != nil {
			t.Errorf("import %+v = %d, %v; want %d", step.fs, n, err, step.merged)
		}
	}
	if _, err := c.ImportFriendships(ctx, client.ImportRequest{Friendships: make([]client.Friendship, 5001)}); code(err) != "import_too_large" {
		t.Errorf("too large: %v", err)
	}
	if err := k.Befriend("cy", "bo", false); code(err) != "user_banned" {
		t.Errorf("Befriend as banned: %v", err)
	}
	if err := k.Befriend("ana", "cy", true); err == nil {
		t.Error("Befriend a banned user: no error")
	}

	// Done with ana and dee: once unfriended, importing them again brings nothing back; bo isn't done.
	ad := []client.Friendship{{Requester: "ana", Addressee: "dee", Accepted: true}}
	if n, err := c.ImportFriendships(ctx, client.ImportRequest{Friendships: ad, Done: []string{"ana", "dee", "nobody"}}); n != 0 || err != nil {
		t.Errorf("import, done = %d, %v", n, err)
	}
	if err := c.RemoveFriend(ctx, "ana", "dee"); err != nil {
		t.Fatal(err)
	}
	if n, err := c.ImportFriendships(ctx, client.ImportRequest{Friendships: append(ad, client.Friendship{Requester: "bo", Addressee: "ana"})}); n != 0 || err != nil {
		t.Errorf("import again = %d, %v", n, err)
	}
	// Dee just linked an account of the app's own: hers merge though she was done.
	if n, err := c.ImportFriendships(ctx, client.ImportRequest{Friendships: ad, Done: []string{"dee"}, Linked: "dee"}); n != 1 || err != nil {
		t.Errorf("import of the linked = %d, %v", n, err)
	}
	var got []string
	for _, f := range k.Friendships() {
		got = append(got, f.Requester+">"+f.Addressee+map[bool]string{true: "+"}[f.Accepted])
	}
	if want := "ana>bo+ ana>dee+ dee>bo+"; strings.Join(got, " ") != want {
		t.Errorf("friendships %v, want %s", got, want)
	}
}

// The fake's world is what the test makes it, every change an event; a snapshot holds it all, tombstones, bans and
// sign-outs included; a new epoch is kipitid restored.
func TestKipitidChanges(t *testing.T) {
	k, c := newKipitid(t)
	ctx := context.Background()
	k.SetUser(person("ana", "Ana"))
	k.SetUser(person("bo", "Bo"))
	k.SetUser(person("cy", "Cy"))
	if err := k.Befriend("ana", "bo", true); err != nil {
		t.Fatal(err)
	}
	if err := k.Befriend("cy", "ana", false); err != nil {
		t.Fatal(err)
	}
	k.DeleteUser("cy")
	k.SignOutEverywhere("ana")
	k.SignOut("ana", "s1")
	bo := person("bo", "Bo")
	bo.Banned = true
	k.SetUser(bo)
	k.SetUser(bo) // banned still: an update
	if _, err := c.AddFriend(ctx, "ana", "cy"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("befriend the deleted: %v", err)
	}

	var ch client.Changes
	if status := get(t, k, "/changes?after=0", "fit-secret", &ch); status != http.StatusOK || ch.More || ch.Cursor != 12 {
		t.Fatalf("changes = %d %+v", status, ch)
	}
	var kinds []string
	for _, e := range ch.Events {
		s := e.Kind + " " + e.Subject + " " + e.Other + " " + e.SID
		if e.User != nil {
			s += " user"
		}
		if e.Friendship != nil {
			s += " friendship"
		}
		kinds = append(kinds, strings.Join(strings.Fields(s), " "))
	}
	if strings.Join(kinds, "\n") != strings.Join([]string{
		"user.upserted ana user", "user.upserted bo user", "user.upserted cy", "friendship.upserted ana bo friendship",
		"friendship.upserted ana bo friendship", "friendship.upserted cy ana", "friendship.deleted cy ana", "user.deleted cy",
		"user.sessions_revoked ana user", "user.sessions_revoked ana s1 user", "user.banned bo user", "user.upserted bo user",
	}, "\n") {
		t.Errorf("events:\n%s", strings.Join(kinds, "\n"))
	}

	var snap client.Snapshot
	if status := get(t, k, "/snapshot", "fit-secret", &snap); status != http.StatusOK {
		t.Fatalf("snapshot = %d", status)
	}
	if snap.Epoch != ch.Epoch || snap.Cursor != 12 || len(snap.Users) != 2 || snap.Users[0].Subject != "ana" ||
		snap.Users[0].SessionsRevokedAt == nil || !snap.Users[0].SessionsRevokedAt.Equal(t0) || !snap.Users[1].Banned ||
		strings.Join(snap.Deleted, ",") != "cy" || len(snap.Friendships) != 1 || snap.Friendships[0].AcceptedAt == nil {
		t.Errorf("snapshot = %+v", snap)
	}
	if f := snap.Friendships[0]; f.Requester != "ana" || !f.Accepted || !f.CreatedAt.Equal(t0) {
		t.Errorf("friendship = %+v", f)
	}

	for i := range 501 {
		k.SetUser(person("p"+strconv.Itoa(i), "P"))
	}
	if get(t, k, "/changes?after=12", "fit-secret", &ch); !ch.More || ch.Cursor != 512 || len(ch.Events) != 500 {
		t.Errorf("a full page: more %v, cursor %d, %d events", ch.More, ch.Cursor, len(ch.Events))
	}
	epoch := ch.Epoch
	k.NewEpoch()
	if get(t, k, "/changes?after=513", "fit-secret", &ch); ch.More || ch.Epoch == epoch || len(ch.Events) != 0 {
		t.Errorf("after a new epoch: %+v", ch)
	}
	for path, want := range map[string]int{"/changes?after=514": http.StatusGone, "/changes?after=x": http.StatusBadRequest,
		"/nothing": http.StatusNotFound} {
		if status := get(t, k, path, "fit-secret", nil); status != want {
			t.Errorf("%s = %d, want %d", path, status, want)
		}
	}
	if status := get(t, k, "/snapshot", "guess", nil); status != http.StatusUnauthorized {
		t.Errorf("wrong secret = %d", status)
	}
	for _, path := range []string{"/friendships", "/import/friendships"} {
		req, _ := http.NewRequest(http.MethodPost, k.URL+"/api/v1"+path, strings.NewReader(`{"from":"ana","too":"bo"}`))
		req.SetBasicAuth("fit", "fit-secret")
		if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s with an unknown field = %v, %v", path, res, err)
		} else {
			_ = res.Body.Close()
		}
	}
	if _, ok := k.User("cy"); ok {
		t.Error("the deleted are found")
	}
}

// Poke tells the app, as kipitid does after a change; the app answers 202.
func TestKipitidPoke(t *testing.T) {
	k, _ := newKipitid(t)
	status := http.StatusAccepted
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != client.PokePath {
			status = http.StatusNotFound
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(app.Close)
	k.PokeURL = app.URL + client.PokePath
	if err := k.Poke(); err != nil {
		t.Errorf("poke: %v", err)
	}
	status = http.StatusInternalServerError
	if err := k.Poke(); err == nil {
		t.Error("a refused poke: no error")
	}
	app.Close()
	for _, url := range []string{app.URL + client.PokePath, "http://\x7f"} {
		if k.PokeURL = url; k.Poke() == nil {
			t.Errorf("no app at %q: no error", url)
		}
	}
}
