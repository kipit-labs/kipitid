package client_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// fakeKipitid serves discovery and the apps' API on a world the test changes: each change appends an event, as
// kipitid's log does. Pages are two events, so the client turns them.
type fakeKipitid struct {
	URL string

	mu          sync.Mutex
	epoch       string
	seq         int64
	users       map[string]client.User
	friendships map[[2]string]client.Friendship
	events      []client.Event
	// blocks is what a snapshot has; nil from a kipitid that doesn't know them.
	blocks []client.Block
	// deleted are kipitid's tombstones, every subject ever deleted.
	deleted []string
	// gone answers the next changes 410; status answers every API call with it; noChanges leaves the endpoint out
	// of discovery.
	gone      bool
	status    int
	noChanges bool
	// flappy starts a new epoch on every changes request; stuck answers more changes without moving the cursor;
	// changesAt replaces the changes endpoint of discovery.
	flappy    bool
	stuck     bool
	changesAt string
	// theme is the app's; nil from a kipitid that doesn't know them. themeStatus answers it with that status.
	theme       *client.Theme
	themeStatus int
	// snapped runs once a snapshot is taken, before the app has it.
	snapped func()
	// writes are the bodies the app wrote, by route.
	writes []string
	calls  int
}

func newFakeKipitid(t *testing.T) *fakeKipitid {
	k := &fakeKipitid{epoch: "e1", users: map[string]client.User{}, friendships: map[[2]string]client.Friendship{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		doc := map[string]any{"issuer": k.URL, "authorization_endpoint": k.URL + "/authorize", "token_endpoint": k.URL + "/token",
			"jwks_uri": k.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}}
		switch {
		case k.changesAt != "":
			doc["kipitid_changes_endpoint"] = k.changesAt
		case !k.noChanges:
			doc["kipitid_changes_endpoint"] = k.URL + "/api/v1/changes"
		}
		_ = json.NewEncoder(w).Encode(doc)
	})
	mux.HandleFunc("/api/v1/", k.api)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	k.URL = srv.URL
	return k
}

func (k *fakeKipitid) event(kind, subject, other string) {
	k.seq++
	k.events = append(k.events, client.Event{Seq: k.seq, At: t0.Add(time.Duration(k.seq) * time.Minute), Kind: kind, Subject: subject, Other: other})
}

func (k *fakeKipitid) setUser(u client.User) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.users[u.Subject] = u
	k.event(client.EventUserUpserted, u.Subject, "")
}

// ban bans subject or lifts it, as kipitid's trigger logs it: user.banned, or user.upserted once lifted.
func (k *fakeKipitid) ban(subject string, banned bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	u := k.users[subject]
	u.Banned = banned
	k.users[subject] = u
	kind := client.EventUserUpserted
	if banned {
		kind = client.EventUserBanned
	}
	k.event(kind, subject, "")
}

func (k *fakeKipitid) deleteUser(subject string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.users, subject)
	k.deleted = append(k.deleted, subject)
	k.event(client.EventUserDeleted, subject, "")
}

func (k *fakeKipitid) setFriendship(f client.Friendship) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.friendships, [2]string{f.Addressee, f.Requester})
	k.friendships[[2]string{f.Requester, f.Addressee}] = f
	k.event(client.EventFriendshipUpserted, f.Requester, f.Addressee)
}

func (k *fakeKipitid) deleteFriendship(a, b string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.friendships, [2]string{a, b})
	k.event(client.EventFriendshipDeleted, a, b)
}

func (k *fakeKipitid) raw(kind, subject string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.event(kind, subject, "")
}

// signOut ends sid, one of subject's kipitid sessions: a user.sessions_revoked naming it.
func (k *fakeKipitid) signOut(subject, sid string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.event(client.EventSessionsRevoked, subject, "")
	k.events[len(k.events)-1].SID = sid
}

// restore stands for kipitid restored from a backup: a new epoch, and the world changed without events.
func (k *fakeKipitid) restore(change func()) {
	k.mu.Lock()
	k.epoch += "'"
	k.mu.Unlock()
	change()
}

func (k *fakeKipitid) api(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	if id, s, ok := r.BasicAuth(); !ok || id != clientID || s != secret {
		writeErr(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	if k.status != 0 {
		writeErr(w, k.status, "internal")
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/v1/snapshot":
		snap := client.Snapshot{Epoch: k.epoch, Cursor: k.seq, Users: []client.User{}, Friendships: []client.Friendship{}, Blocks: k.blocks,
			Deleted: append([]string{}, k.deleted...)}
		for _, u := range k.users {
			snap.Users = append(snap.Users, u)
		}
		for _, f := range k.friendships {
			snap.Friendships = append(snap.Friendships, f)
		}
		if k.snapped != nil {
			k.snapped()
		}
		_ = json.NewEncoder(w).Encode(snap)
	case "GET /api/v1/theme":
		switch {
		case k.themeStatus != 0:
			writeErr(w, k.themeStatus, "internal")
		case k.theme == nil:
			writeErr(w, http.StatusNotFound, "not_found")
		default:
			_ = json.NewEncoder(w).Encode(k.theme)
		}
	case "GET /api/v1/changes":
		if k.gone {
			k.gone = false
			writeErr(w, http.StatusGone, "cursor_gone")
			return
		}
		if k.flappy {
			k.epoch += "'"
		}
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		ch := client.Changes{Epoch: k.epoch, Cursor: after, Events: []client.Event{}, More: k.stuck}
		if k.stuck {
			_ = json.NewEncoder(w).Encode(ch)
			return
		}
		for _, e := range k.events {
			if e.Seq <= after {
				continue
			}
			if len(ch.Events) == 2 {
				ch.More = true
				break
			}
			k.withRow(&e)
			ch.Events, ch.Cursor = append(ch.Events, e), e.Seq
		}
		_ = json.NewEncoder(w).Encode(ch)
	default:
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		k.writes = append(k.writes, r.Method+" "+r.URL.Path+" "+string(body))
		k.answer(w, r, body)
	}
}

// withRow adds the current row to e, as kipitid does.
func (k *fakeKipitid) withRow(e *client.Event) {
	if u, ok := k.users[e.Subject]; ok && e.Other == "" {
		e.User = &u
	}
	if f, ok := k.friendships[[2]string{e.Subject, e.Other}]; ok {
		e.Friendship = &f
	}
}

// answer is what kipitid answers the writes of the tests: a friend request from self, banned or taken is refused
// as kipitid refuses one.
func (k *fakeKipitid) answer(w http.ResponseWriter, r *http.Request, body []byte) {
	var req client.FriendshipRequest
	_ = json.Unmarshal(body, &req)
	switch {
	case r.URL.Path == "/api/v1/friendships" && req.From == "self":
		writeErr(w, http.StatusBadRequest, social.CodeSelfFriend)
	case r.URL.Path == "/api/v1/friendships" && req.From == "banned":
		writeErr(w, http.StatusForbidden, "user_banned")
	case r.URL.Path == "/api/v1/friendships" && req.From == "taken":
		writeErr(w, http.StatusConflict, "conflict")
	case r.URL.Path == "/api/v1/friendships" && r.Method == http.MethodPost:
		_ = json.NewEncoder(w).Encode(social.RelationReply{Relation: social.RelationOutgoing})
	case r.URL.Path == "/api/v1/friendships":
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/api/v1/import/friendships":
		_ = json.NewEncoder(w).Encode(client.ImportReply{Merged: 2})
	default:
		writeErr(w, http.StatusNotFound, "not_found")
	}
}

func writeErr(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(client.APIError{Message: code + "!", Code: code})
}

// copyApp is an app's copy of kipitid's people: its own user ids, its sessions, its friendships in socialtest's
// fake store.
type copyApp struct {
	mu       sync.Mutex
	repo     social.Repo
	add      func(id, name string, v social.Visibility)
	users    map[string]client.User // by subject
	revoked  []string
	cursor   client.Cursor
	cursors  int
	failWith error
	// set, when made, takes a value per cursor set.
	set chan struct{}
	// failOn names the method of the app or its repo that fails, with errBoom.
	failOn string
}

var errBoom = errors.New("boom")

func (a *copyApp) fails(method string) error {
	if a.failOn == method {
		return errBoom
	}
	return nil
}

// failRepo is socialtest's fake store failing on the app's failOn.
type failRepo struct {
	*socialtest.Fake
	app *copyApp
}

func (r failRepo) GetFriendship(ctx context.Context, a, b string) (social.Friendship, error) {
	if err := r.app.fails("GetFriendship"); err != nil {
		return social.Friendship{}, err
	}
	return r.Fake.GetFriendship(ctx, a, b)
}

func (r failRepo) CreateFriendship(ctx context.Context, f social.Friendship) error {
	if err := r.app.fails("CreateFriendship"); err != nil {
		return err
	}
	return r.Fake.CreateFriendship(ctx, f)
}

func (r failRepo) AcceptFriendship(ctx context.Context, a, b string, at time.Time) error {
	if err := r.app.fails("AcceptFriendship"); err != nil {
		return err
	}
	return r.Fake.AcceptFriendship(ctx, a, b, at)
}

func (r failRepo) DeleteFriendship(ctx context.Context, a, b string) error {
	if err := r.app.fails("DeleteFriendship"); err != nil {
		return err
	}
	return r.Fake.DeleteFriendship(ctx, a, b)
}

func (r failRepo) CreateBlock(ctx context.Context, b social.Block) error {
	if err := r.app.fails("CreateBlock"); err != nil {
		return err
	}
	return r.Fake.CreateBlock(ctx, b)
}

func (r failRepo) DeleteBlock(ctx context.Context, blocker, blocked string) error {
	if err := r.app.fails("DeleteBlock"); err != nil {
		return err
	}
	return r.Fake.DeleteBlock(ctx, blocker, blocked)
}

func (r failRepo) BlocksBetween(ctx context.Context, a, b string) (bool, bool, error) {
	if err := r.app.fails("BlocksBetween"); err != nil {
		return false, false, err
	}
	return r.Fake.BlocksBetween(ctx, a, b)
}

func (r failRepo) ListBlocks(ctx context.Context, id string) ([]social.Person, error) {
	if err := r.app.fails("ListBlocks"); err != nil {
		return nil, err
	}
	return r.Fake.ListBlocks(ctx, id)
}

func (r failRepo) ListConnections(ctx context.Context, id string) ([]social.Connection, error) {
	if err := r.app.fails("ListConnections"); err != nil {
		return nil, err
	}
	return r.Fake.ListConnections(ctx, id)
}

func (a *copyApp) UpsertUser(_ context.Context, u client.User) error {
	if a.failWith != nil {
		return a.failWith
	}
	if err := a.fails("UpsertUser"); err != nil {
		return err
	}
	a.users[u.Subject] = u
	a.add("app-"+u.Subject, u.Name, u.Visibility)
	return nil
}

func (a *copyApp) DeleteUser(ctx context.Context, subject string) error {
	if err := a.fails("DeleteUser"); err != nil {
		return err
	}
	cs, _ := a.repo.ListConnections(ctx, "app-"+subject)
	for _, c := range cs {
		_ = a.repo.DeleteFriendship(ctx, "app-"+subject, c.Person.ID)
	}
	delete(a.users, subject)
	return nil
}

// RevokeSessions keeps subject@before, before as 15:04, or subject/sid@before for one kipitid session's.
func (a *copyApp) RevokeSessions(_ context.Context, subject, sid string, before time.Time) error {
	if err := a.fails("RevokeSessions"); err != nil {
		return err
	}
	if sid != "" {
		subject += "/" + sid
	}
	a.revoked = append(a.revoked, subject+"@"+before.Format("15:04"))
	return nil
}

func (a *copyApp) UserID(_ context.Context, subject string) (string, error) {
	if err := a.fails("UserID"); err != nil {
		return "", err
	}
	if _, ok := a.users[subject]; !ok {
		return "", social.ErrNotFound
	}
	return "app-" + subject, nil
}

func (a *copyApp) Subject(_ context.Context, id string) (string, error) {
	if err := cmp.Or(a.fails("Subject"), a.fails("Subject "+id)); err != nil {
		return "", err
	}
	s, ok := strings.CutPrefix(id, "app-")
	if _, known := a.users[s]; !ok || !known {
		return "", social.ErrNotFound
	}
	return s, nil
}

func (a *copyApp) Subjects(context.Context) ([]string, error) {
	if err := a.fails("Subjects"); err != nil {
		return nil, err
	}
	var out []string
	for s := range a.users {
		out = append(out, s)
	}
	slices.Sort(out)
	return out, nil
}

func (a *copyApp) Cursor(context.Context) (client.Cursor, error) { return a.cursor, a.fails("Cursor") }

func (a *copyApp) SetCursor(_ context.Context, c client.Cursor) error {
	if err := a.fails("SetCursor"); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cursor = c
	a.cursors++
	if a.set != nil {
		a.set <- struct{}{}
	}
	return nil
}

func (a *copyApp) setCursors() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cursors
}

var t0 = time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
