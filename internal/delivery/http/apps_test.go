package http

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/security"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/people"
)

const appSecret = "trek-secret-0123456789abcdef0123456789"

// newApps serves the apps' API on a fresh database, for one app "trek", and the store to make people in. wait, if
// given, runs in each good secret's check.
func newApps(t *testing.T, wait ...func()) (http.Handler, *sqlite.Store) {
	t.Helper()
	st, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "kipitid.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := New(auth.NewService(st, security.NewBcryptHasher(4), nil, auth.Options{Pictures: bucket{"NAME": []byte("jpeg")}}, log), config.Config{}, log)
	svc := people.NewService(st, people.Options{Clients: func(context.Context) ([]domain.OIDCClient, error) {
		return []domain.OIDCClient{{ID: "trek"}, {ID: "fit"}}, nil
	}, Now: time.Now, Log: log})
	check := func(_ context.Context, id, secret string) error {
		if id == "grafana" && secret == appSecret {
			return domain.ErrFirstPartyOnly
		}
		if id != "trek" || secret != appSecret {
			return domain.ErrUnauthorized
		}
		for _, w := range wait {
			w()
		}
		return nil
	}
	return a.Apps(svc, check, func() bool { return true }, func(context.Context, string) (bool, error) { return false, nil }, "https://id.test", nil), st
}

func call(h http.Handler, method, path, body string, auth ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if len(auth) == 0 {
		auth = []string{"trek", appSecret}
	}
	if auth[0] != "" {
		r.SetBasicAuth(auth[0], auth[1])
	}
	// Its own context, as a server gives each request.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r.WithContext(ctx))
	return w
}

func newPerson(t *testing.T, st *sqlite.Store, name string) string {
	t.Helper()
	u, err := st.CreateUser(context.Background(), domain.User{Account: accounts.Account{Email: strings.ToLower(name) + "@b.c", Name: name, PasswordHash: "h"}})
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// Only an app with its secret is answered, and wrong secrets count against the address like wrong passwords (no
// credentials at all guess nothing).
func TestAppsNeedTheirSecret(t *testing.T) {
	h, _ := newApps(t)
	for range 20 {
		want(t, "no credentials", call(h, "GET", "/api/v1/snapshot", "", ""), http.StatusUnauthorized, "invalid_client")
	}
	for range 10 {
		want(t, "a wrong secret", call(h, "GET", "/api/v1/snapshot", "", "trek", "guess"), http.StatusUnauthorized, "invalid_client")
	}
	want(t, "the right one, too late", call(h, "GET", "/api/v1/snapshot", ""), http.StatusTooManyRequests, "too_many_attempts")
}

// An app that isn't a kipit app is refused with its right secret, which is no guess: it never counts against the
// address.
func TestAppsFirstPartyOnly(t *testing.T) {
	h, _ := newApps(t)
	for range 20 {
		want(t, "an oidc client", call(h, "GET", "/api/v1/snapshot", "", "grafana", appSecret), http.StatusForbidden, "first_party_only")
	}
	want(t, "the kipit app", call(h, "GET", "/api/v1/snapshot", ""), http.StatusOK, "")
}

// An app's own requests never count, however many run at once: only wrong secrets do, in a limiter of the apps' own.
func TestAppsConcurrentRequests(t *testing.T) {
	const n = 50
	arrived, release := make(chan struct{}), make(chan struct{})
	h, _ := newApps(t, func() { arrived <- struct{}{}; <-release })
	codes := make(chan int, n)
	for range n {
		go func() { codes <- call(h, "GET", "/api/v1/snapshot", "").Code }()
	}
	// Every request is in its check at once, or was turned away before it.
	waiting := 0
	for range n {
		select {
		case <-arrived:
			waiting++
		case c := <-codes:
			t.Errorf("a good request answered %d", c)
		}
	}
	close(release)
	for range waiting {
		if c := <-codes; c != http.StatusOK {
			t.Errorf("a good request answered %d", c)
		}
	}
}

// The changes and the snapshot are full rows, never an email; a cursor kipitid no longer has is 410.
func TestAppsChangesAndSnapshot(t *testing.T) {
	h, st := newApps(t)
	w := call(h, "GET", "/api/v1/snapshot", "")
	var snap kipitid.Snapshot
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &snap) != nil ||
		snap.Epoch == "" || len(snap.Users) != 0 || snap.Users == nil || snap.Friendships == nil || snap.Deleted == nil {
		t.Fatalf("empty snapshot: %d %s %v", w.Code, w.Body, w.Header())
	}
	ana := newPerson(t, st, "Ana")
	bo := newPerson(t, st, "Bo")
	want(t, "request", call(h, "POST", "/api/v1/friendships", `{"from":"`+ana+`","to":"`+bo+`"}`), http.StatusOK, "")

	w = call(h, "GET", "/api/v1/changes?after="+itoa(snap.Cursor), "")
	var ch kipitid.Changes
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &ch) != nil || ch.Epoch != snap.Epoch || len(ch.Events) != 3 || ch.More {
		t.Fatalf("changes: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "@") {
		t.Errorf("an email in the changes: %s", w.Body)
	}
	if e := ch.Events[0]; e.Kind != kipitid.EventUserUpserted || e.Subject != ana || e.User == nil || e.User.Name != "Ana" ||
		e.User.Unit != "kg" || e.User.Visibility != "friends" {
		t.Errorf("first event = %+v", e)
	}
	if e := ch.Events[2]; e.Kind != kipitid.EventFriendshipUpserted || e.Friendship == nil || e.Friendship.Requester != ana ||
		e.Friendship.Addressee != bo || e.Friendship.Accepted || e.Friendship.CreatedAt.IsZero() {
		t.Errorf("friendship event = %+v", e)
	}
	w = call(h, "GET", "/api/v1/snapshot", "")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "@") || json.Unmarshal(w.Body.Bytes(), &snap) != nil ||
		len(snap.Users) != 2 || len(snap.Friendships) != 1 || snap.Cursor != ch.Cursor {
		t.Errorf("snapshot: %d %s", w.Code, w.Body)
	}
	want(t, "a cursor from the future", call(h, "GET", "/api/v1/changes?after="+itoa(ch.Cursor+1), ""), http.StatusGone, "cursor_gone")

	// What an app must still do after a snapshot: sign out the banned, and what was signed in before a sign-out.
	at, ctx := time.Now(), context.Background()
	if st.SetBan(ctx, bo, &at, "spam") != nil ||
		st.CreateSession(ctx, domain.Session{ID: "s", TokenHash: "s", UserID: ana, ExpiresAt: at.Add(time.Hour)}) != nil ||
		st.DeleteSession(ctx, "s") != nil {
		t.Fatal("ban and sign out")
	}
	w = call(h, "GET", "/api/v1/changes?after="+itoa(ch.Cursor), "")
	if json.Unmarshal(w.Body.Bytes(), &ch) != nil || len(ch.Events) != 2 || ch.Events[1].Kind != kipitid.EventSessionsRevoked || ch.Events[1].SID != "s" ||
		ch.Events[1].At.IsZero() || ch.Events[1].User.SessionsRevokedAt == nil {
		t.Errorf("revoked: %d %s", w.Code, w.Body)
	}
	w = call(h, "GET", "/api/v1/snapshot", "")
	if json.Unmarshal(w.Body.Bytes(), &snap) != nil || len(snap.Users) != 2 {
		t.Fatalf("snapshot: %d %s", w.Code, w.Body)
	}
	for _, u := range snap.Users {
		if banned, revoked := u.Subject == bo, u.Subject == ana; u.Banned != banned || (u.SessionsRevokedAt != nil) != revoked {
			t.Errorf("snapshot user %+v", u)
		}
	}
	// Deleted people are named, the absent aren't deleted.
	if err := st.DeleteUser(ctx, bo); err != nil {
		t.Fatal(err)
	}
	w = call(h, "GET", "/api/v1/snapshot", "")
	if json.Unmarshal(w.Body.Bytes(), &snap) != nil || len(snap.Users) != 1 || len(snap.Deleted) != 1 || snap.Deleted[0] != bo {
		t.Errorf("deleted: %d %s", w.Code, w.Body)
	}
	for _, after := range []string{"", "x", "-1"} {
		want(t, "after="+after, call(h, "GET", "/api/v1/changes?after="+after, ""), http.StatusBadRequest, "invalid")
	}
}

// The writes act as the user the app names, under social's rules.
func TestAppsWrites(t *testing.T) {
	h, st := newApps(t)
	ana, bo := newPerson(t, st, "Ana"), newPerson(t, st, "Bo")
	pair := func(from, to string) string { return `{"from":"` + from + `","to":"` + to + `"}` }
	w := call(h, "POST", "/api/v1/friendships", pair(ana, bo))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"relation":"outgoing"}` {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	want(t, "self", call(h, "POST", "/api/v1/friendships", pair(ana, ana)), http.StatusBadRequest, "self_friend")
	want(t, "as nobody", call(h, "POST", "/api/v1/friendships", pair("nobody", ana)), http.StatusNotFound, "unknown_user")
	want(t, "not JSON", call(h, "POST", "/api/v1/friendships", "from=x"), http.StatusBadRequest, "invalid_body")
	want(t, "accept one's own", call(h, "POST", "/api/v1/friendships/accept", pair(ana, bo)), http.StatusNotFound, "not_found")
	want(t, "accept", call(h, "POST", "/api/v1/friendships/accept", pair(bo, ana)), http.StatusNoContent, "")
	want(t, "unfriend", call(h, "DELETE", "/api/v1/friendships", pair(bo, ana)), http.StatusNoContent, "")
	want(t, "unfriend again", call(h, "DELETE", "/api/v1/friendships", pair(bo, ana)), http.StatusNotFound, "not_found")

	// The profile is edited on kipitid's account page only: no app writes it.
	want(t, "profile", call(h, "PATCH", "/api/v1/users/"+ana, `{"name":"Ana B"}`), http.StatusNotFound, "not_found")

	w = call(h, "POST", "/api/v1/import/friendships", `{"friendships":[{"requester":"`+bo+`","addressee":"`+ana+`","accepted":true},
		{"requester":"`+ana+`","addressee":"nobody"}]}`)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"merged":1}` {
		t.Errorf("import: %d %s", w.Code, w.Body)
	}
	if f, err := st.GetFriendship(context.Background(), ana, bo); err != nil || !f.Accepted || f.RequesterID != bo {
		t.Errorf("imported = %+v, %v", f, err)
	}
	// Done with Ana and Bo: once unfriended, importing them again brings nothing back.
	again := `{"friendships":[{"requester":"` + bo + `","addressee":"` + ana + `","accepted":true}],"done":["` + ana + `","` + bo + `"]}`
	want(t, "import, done", call(h, "POST", "/api/v1/import/friendships", again), http.StatusOK, "")
	want(t, "unfriend", call(h, "DELETE", "/api/v1/friendships", pair(ana, bo)), http.StatusNoContent, "")
	if w := call(h, "POST", "/api/v1/import/friendships", again); strings.TrimSpace(w.Body.String()) != `{"merged":0}` {
		t.Errorf("import again: %d %s", w.Code, w.Body)
	}
	many := `{"friendships":[` + strings.Repeat(`{"requester":"a","addressee":"b"},`, people.MaxImport) + `{"requester":"a","addressee":"b"}]}`
	want(t, "too many", call(h, "POST", "/api/v1/import/friendships", many), http.StatusBadRequest, "import_too_large")
	want(t, "unknown route", call(h, "GET", "/api/v1/people", ""), http.StatusNotFound, "not_found")
}

// Blocks go to the apps that say they know them; blocking and unblocking act as the user the app names.
func TestAppsBlocks(t *testing.T) {
	h, st := newApps(t)
	ana, bo := newPerson(t, st, "Ana"), newPerson(t, st, "Bo")
	pair := `{"from":"` + ana + `","to":"` + bo + `"}`
	w := call(h, "GET", "/api/v1/snapshot?with=blocks", "")
	var snap kipitid.Snapshot
	if json.Unmarshal(w.Body.Bytes(), &snap) != nil || snap.Blocks == nil || len(snap.Blocks) != 0 {
		t.Fatalf("no blocks yet, and says so: %d %s", w.Code, w.Body)
	}
	before := itoa(snap.Cursor)
	want(t, "block", call(h, "PUT", "/api/v1/blocks", pair), http.StatusNoContent, "")
	want(t, "oneself", call(h, "PUT", "/api/v1/blocks", `{"from":"`+ana+`","to":"`+ana+`"}`), http.StatusBadRequest, "self_block")
	want(t, "befriend the blocked", call(h, "POST", "/api/v1/friendships", pair), http.StatusBadRequest, "unblock_first")
	for _, method := range []string{"PUT", "DELETE"} {
		want(t, method+" what isn't JSON", call(h, method, "/api/v1/blocks", "x"), http.StatusBadRequest, "invalid_body")
	}

	w = call(h, "GET", "/api/v1/changes?with=blocks&after="+before, "")
	var ch kipitid.Changes
	if json.Unmarshal(w.Body.Bytes(), &ch) != nil || ch.Epoch != snap.Epoch || len(ch.Events) != 1 || ch.Events[0].Block == nil ||
		ch.Events[0].Kind != kipitid.EventBlockUpserted || ch.Events[0].Block.Blocker != ana || ch.Events[0].Block.Blocked != bo {
		t.Errorf("changes: %d %s", w.Code, w.Body)
	}
	w = call(h, "GET", "/api/v1/snapshot?with=blocks", "")
	if json.Unmarshal(w.Body.Bytes(), &snap) != nil || len(snap.Blocks) != 1 || snap.Blocks[0].CreatedAt.IsZero() {
		t.Errorf("snapshot: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/v1/snapshot", "/api/v1/changes?after=" + before} {
		if w := call(h, "GET", path, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "block") || strings.Contains(w.Body.String(), snap.Epoch) {
			t.Errorf("%s, not knowing blocks: %d %s", path, w.Code, w.Body)
		}
	}
	want(t, "unblock", call(h, "DELETE", "/api/v1/blocks", pair), http.StatusNoContent, "")
	want(t, "unblock again", call(h, "DELETE", "/api/v1/blocks", pair), http.StatusNotFound, "not_found")
	if w := call(h, "POST", "/api/v1/import/friendships", `{"friendships":[],"blocks":[{"blocker":"`+bo+`","blocked":"`+ana+`"}]}`); strings.TrimSpace(w.Body.String()) != `{"merged":1}` {
		t.Errorf("import: %d %s", w.Code, w.Body)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// After every request that may have changed something, the poker is kicked: a GET of the API or the app changes
// nothing, a sign-out through OpenID Connect (a GET too) may.
func TestKickAfterWrites(t *testing.T) {
	kicks := 0
	h := KickAfterWrites(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), func() { kicks++ })
	for _, c := range []struct {
		method, path string
		kick         bool
	}{
		{"GET", "/api/me", false}, {"HEAD", "/", false}, {"GET", "/assets/x.js", false},
		{"POST", "/api/auth/logout", true}, {"PATCH", "/api/me", true}, {"DELETE", "/api/v1/friendships", true},
		{"GET", "/oidc/end_session", true},
	} {
		kicks = 0
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
		if (kicks == 1) != c.kick {
			t.Errorf("%s %s: %d kicks", c.method, c.path, kicks)
		}
	}
}

// An import that isn't the JSON the app sends merges nothing.
func TestAppsImportNeedsJSON(t *testing.T) {
	h, _ := newApps(t)
	want(t, "not JSON", call(h, "POST", "/api/v1/import/friendships", "friendships=all"), http.StatusBadRequest, "invalid_body")
	want(t, "unknown field", call(h, "POST", "/api/v1/import/friendships", `{"users":[]}`), http.StatusBadRequest, "invalid_body")
}
