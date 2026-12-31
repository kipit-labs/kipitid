package clienttest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
	"github.com/kipit-labs/kipitid/social/spaces"
	"github.com/kipit-labs/kipitid/social/spaces/spacestest"
)

// kipitid's limits, as its README gives them.
const (
	pageSize  = 500
	maxImport = 5000
)

var (
	errUnknownUser = &client.APIError{Status: http.StatusNotFound, Code: "unknown_user", Message: "no such user"}
	errBanned      = &client.APIError{Status: http.StatusForbidden, Code: "user_banned", Message: "this user is banned"}
)

func invalid(code, msg string) *client.APIError {
	return &client.APIError{Status: http.StatusBadRequest, Code: code, Message: msg}
}

// Kipitid is a fake kipitid for an app's connected journeys: the Provider, whose discovery names the apps' API
// (kipitid_changes_endpoint, so client.IsKipitid is true), and that API, /api/v1, on a world the test sets up. Every
// change is an event of its log, as kipitid's; the writes run social's rules (social.Service) and kipitid's (who may
// act, the import's merge). It pokes the app only when the test calls Poke, so what the app has pulled is the test's
// to say. People of the world sign in as any Provider user: SignIn(&User{Subject: ...}).
type Kipitid struct {
	*Provider
	// PokeURL is the app's poke URL (AppURL + client.PokePath), where Poke posts.
	PokeURL string
	// Now is when the changes happen, time.Now unless set: an app compares a sign-out's time to its sessions'.
	Now func() time.Time

	apiMu      sync.Mutex
	epoch      int
	events     []client.Event
	users      map[string]client.User
	deleted    []string
	repo       world
	svc        *social.Service
	acceptedAt map[[2]string]time.Time
	blocks     []client.Block
	spaceRepo  spaceRepo
	spaces     *spaces.Service
	spacesMade int
	// deletedSpaces are the ids of every space ever deleted.
	deletedSpaces []string
	theme         client.Theme
	// callable are the apps this one may call (Allow), over the sessions ended (SignOut).
	callable []client.CallableApp
	over     map[string]bool
	// imported are the users whose friendships the app imported (ImportRequest.Done).
	imported map[string]bool
}

// NewKipitid serves a fake kipitid with one app, clientID and clientSecret, until the test ends.
func NewKipitid(t testing.TB, clientID, clientSecret string) *Kipitid {
	t.Helper()
	k := &Kipitid{Provider: New(t, clientID, clientSecret), epoch: 1, users: map[string]client.User{},
		acceptedAt: map[[2]string]time.Time{}, imported: map[string]bool{}, over: map[string]bool{}}
	k.repo = world{Fake: socialtest.NewFake(), k: k}
	k.svc = social.NewService(k.repo, k.now)
	k.spaceRepo = spaceRepo{Fake: spacestest.NewFake(k.repo), k: k}
	k.spaces = spaces.NewService(k.spaceRepo, k.now, k.newSpaceID)
	k.mu.Lock()
	k.changes = k.URL + "/api/v1/changes"
	k.mu.Unlock()
	for pattern, h := range map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v1/changes":                           k.serveChanges,
		"GET /api/v1/snapshot":                          func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, k.snapshot()) },
		"POST /api/v1/friendships":                      k.addFriend,
		"POST /api/v1/friendships/accept":               k.acceptFriend,
		"DELETE /api/v1/friendships":                    k.removeFriend,
		"PUT /api/v1/blocks":                            k.block,
		"DELETE /api/v1/blocks":                         k.unblock,
		"POST /api/v1/import/friendships":               k.importFriendships,
		"POST /api/v1/spaces":                           k.createSpace,
		"PATCH /api/v1/spaces/{id}":                     k.editSpace,
		"DELETE /api/v1/spaces/{id}":                    k.deleteSpace,
		"PUT /api/v1/spaces/{id}/members":               k.setSpaceMember,
		"DELETE /api/v1/spaces/{id}/members":            k.removeSpaceMember,
		"GET /api/v1/users/{subject}/picture/{version}": k.picture,
		"GET /api/v1/theme":                             func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, k.theme) },
		"GET /api/v1/apps":                              k.apps,
		"POST /api/v1/passes":                           k.pass,
		"/api/v1/":                                      func(w http.ResponseWriter, _ *http.Request) { k.fail(w, social.ErrNotFound) },
	} {
		k.mux.HandleFunc(pattern, k.guard(h))
	}
	return k
}

func (k *Kipitid) now() time.Time {
	if k.Now != nil {
		return k.Now().UTC()
	}
	return time.Now().UTC()
}

// SetUser makes or updates a person of the world, as kipitid's account and admin pages would: user.upserted, or
// user.banned when u bans them.
func (k *Kipitid) SetUser(u client.User) {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	kind := client.EventUserUpserted
	if u.Banned && !k.users[u.Subject].Banned {
		kind = client.EventUserBanned
	}
	k.users[u.Subject] = u
	k.repo.AddPersonWithID(u.Subject, u.Name, u.Visibility)
	k.event(kind, u.Subject, "")
}

// DeleteUser deletes subject's account: their friendships and blocks go first (friendship.deleted, block.deleted) and their
// spaces are handed on (space.upserted, or space.deleted for one with nobody left), then user.deleted, and a snapshot
// names subject in deleted from then on.
func (k *Kipitid) DeleteUser(subject string) {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	cs, _ := k.repo.ListConnections(context.Background(), subject)
	for _, c := range cs {
		_ = k.repo.DeleteFriendship(context.Background(), subject, c.Person.ID)
	}
	for _, b := range slices.Clone(k.blocks) {
		if b.Blocker == subject || b.Blocked == subject {
			_ = k.repo.DeleteBlock(context.Background(), b.Blocker, b.Blocked)
		}
	}
	k.leaveSpaces(subject)
	delete(k.users, subject)
	delete(k.imported, subject)
	k.deleted = append(k.deleted, subject)
	k.event(client.EventUserDeleted, subject, "")
}

// Befriend makes requester ask addressee, and addressee accept when accepted, as another app would: by the rules.
func (k *Kipitid) Befriend(requester, addressee string, accepted bool) error {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	ctx := context.Background()
	err := k.acting(requester)
	if err == nil && accepted {
		err = k.acting(addressee)
	}
	if err == nil {
		_, err = k.svc.AddFriend(ctx, requester, addressee)
	}
	if err == nil && accepted {
		_, err = k.svc.AddFriend(ctx, addressee, requester)
	}
	return err
}

// NewEpoch is kipitid restored from a backup (kipitid epoch new): the app takes a snapshot on its next pull.
func (k *Kipitid) NewEpoch() {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	k.epoch++
}

// User is subject's account as kipitid holds it now; false once deleted, or never made.
func (k *Kipitid) User(subject string) (client.User, bool) {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	u, ok := k.users[subject]
	return u, ok
}

// Friendships are kipitid's now, by pair.
func (k *Kipitid) Friendships() []client.Friendship {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	return k.friendships()
}

// Poke posts to PokeURL, as kipitid does after each change; the app answers 202 and pulls.
func (k *Kipitid) Poke() error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, k.PokeURL, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		return fmt.Errorf("poke: %s", res.Status)
	}
	return nil
}

func (k *Kipitid) event(kind, subject, other string) {
	k.events = append(k.events, client.Event{Seq: int64(len(k.events) + 1), At: k.now(), Kind: kind, Subject: subject, Other: other})
}

// withRow is e with its row as it is now, as kipitid sends it: none once gone.
func (k *Kipitid) withRow(e client.Event) client.Event {
	if u, ok := k.users[e.Subject]; ok && e.Other == "" {
		e.User = &u
	}
	if s, err := k.spaceRepo.GetSpace(context.Background(), e.SpaceID); err == nil {
		out := toSpace(s)
		e.Space = &out
	}
	if e.Other == "" {
		return e
	}
	if e.Kind == client.EventBlockUpserted || e.Kind == client.EventBlockDeleted {
		if i := k.blockAt(e.Subject, e.Other); i >= 0 {
			e.Block = &k.blocks[i]
		}
		return e
	}
	if f, ok := k.friendship(e.Subject, e.Other); ok {
		e.Friendship = &f
	}
	return e
}

func (k *Kipitid) friendship(a, b string) (client.Friendship, bool) {
	f, err := k.repo.GetFriendship(context.Background(), a, b)
	if err != nil {
		return client.Friendship{}, false
	}
	out := client.Friendship{Requester: f.RequesterID, Addressee: f.AddresseeID, Accepted: f.Accepted, CreatedAt: f.CreatedAt}
	if at, ok := k.acceptedAt[pair(a, b)]; ok {
		out.AcceptedAt = &at
	}
	return out, true
}

func (k *Kipitid) friendships() []client.Friendship {
	out := []client.Friendship{}
	for _, s := range slices.Sorted(maps.Keys(k.users)) {
		for _, o := range slices.Sorted(maps.Keys(k.users)) {
			if f, ok := k.friendship(s, o); ok && s < o {
				out = append(out, f)
			}
		}
	}
	slices.SortFunc(out, func(a, b client.Friendship) int {
		pa, pb := pair(a.Requester, a.Addressee), pair(b.Requester, b.Addressee)
		return cmp.Or(cmp.Compare(pa[0], pb[0]), cmp.Compare(pa[1], pb[1]))
	})
	return out
}

func (k *Kipitid) snapshot() client.Snapshot {
	snap := client.Snapshot{Epoch: k.epochName(), Cursor: int64(len(k.events)), Users: []client.User{},
		Friendships: k.friendships(), Blocks: append([]client.Block{}, k.blocks...), Deleted: append([]string{}, k.deleted...),
		Spaces: k.allSpaces(), DeletedSpaces: append([]string{}, k.deletedSpaces...)}
	for _, s := range slices.Sorted(maps.Keys(k.users)) {
		snap.Users = append(snap.Users, k.users[s])
	}
	return snap
}

func (k *Kipitid) epochName() string { return "epoch-" + strconv.Itoa(k.epoch) }

func (k *Kipitid) serveChanges(w http.ResponseWriter, r *http.Request) {
	after, err := strconv.Atoi(r.URL.Query().Get("after"))
	switch {
	case err != nil || after < 0:
		k.fail(w, invalid("invalid", "after must be a cursor kipitid handed out"))
		return
	case after > len(k.events):
		k.fail(w, &client.APIError{Status: http.StatusGone, Code: "cursor_gone", Message: "take a snapshot"})
		return
	}
	end := min(after+pageSize, len(k.events))
	ch := client.Changes{Epoch: k.epochName(), Cursor: int64(end), More: end < len(k.events), Events: []client.Event{}}
	for _, e := range k.events[after:end] {
		ch.Events = append(ch.Events, k.withRow(e))
	}
	writeJSON(w, http.StatusOK, ch)
}

// guard lets only the app's client credentials in, and runs one request at a time.
func (k *Kipitid) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if id, secret, ok := r.BasicAuth(); !ok || id != k.ClientID || secret != k.ClientSecret {
			k.fail(w, &client.APIError{Status: http.StatusUnauthorized, Code: "invalid_client", Message: "refused"})
			return
		}
		k.apiMu.Lock()
		defer k.apiMu.Unlock()
		h(w, r)
	}
}

// acting is nil when subject may act: known and not banned.
func (k *Kipitid) acting(subject string) error {
	u, ok := k.users[subject]
	switch {
	case !ok:
		return errUnknownUser
	case u.Banned:
		return errBanned
	}
	return nil
}

// decode reads the body into v and checks who acts, answering the refusal itself.
func (k *Kipitid) decode(w http.ResponseWriter, r *http.Request, v any, subject func() string) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err != nil {
		err = invalid(social.CodeInvalidBody, "invalid JSON body: "+err.Error())
	} else if subject != nil {
		err = k.acting(subject())
	}
	if err != nil {
		k.fail(w, err)
	}
	return err == nil
}

func (k *Kipitid) addFriend(w http.ResponseWriter, r *http.Request) {
	var b client.FriendshipRequest
	if k.decode(w, r, &b, func() string { return b.From }) {
		rel, err := k.svc.AddFriend(r.Context(), b.From, b.To)
		k.reply(w, social.RelationReply{Relation: rel}, err)
	}
}

func (k *Kipitid) acceptFriend(w http.ResponseWriter, r *http.Request) {
	var b client.FriendshipRequest
	if !k.decode(w, r, &b, func() string { return b.From }) {
		return
	}
	rel, err := k.svc.Relation(r.Context(), b.From, b.To)
	if err == nil && rel != social.RelationIncoming {
		err = social.ErrNotFound
	}
	if err == nil {
		_, err = k.svc.AddFriend(r.Context(), b.From, b.To)
	}
	k.reply(w, nil, err)
}

func (k *Kipitid) removeFriend(w http.ResponseWriter, r *http.Request) {
	var b client.FriendshipRequest
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.svc.RemoveFriend(r.Context(), b.From, b.To))
	}
}

// importFriendships merges as kipitid does: accepted wins over pending, a pair pending both ways is accepted, pairs
// with someone unknown or banned are skipped, and so are pairs both of whose users the app imported already, unless
// one of them is the user just linked. Blocks add up, and win over the friendships. It records the
// users of done.
func (k *Kipitid) importFriendships(w http.ResponseWriter, r *http.Request) {
	var b client.ImportRequest
	if !k.decode(w, r, &b, nil) {
		return
	}
	if len(b.Friendships)+len(b.Blocks) > maxImport {
		k.fail(w, invalid("import_too_large", "5000 friendships and blocks at most"))
		return
	}
	ctx, now, merged := r.Context(), k.now(), 0
	for _, x := range b.Blocks {
		_, blocker := k.users[x.Blocker]
		_, blocked := k.users[x.Blocked]
		if !blocker || !blocked || x.Blocker == x.Blocked || k.blockAt(x.Blocker, x.Blocked) >= 0 {
			continue
		}
		_ = k.repo.CreateBlock(ctx, social.Block{BlockerID: x.Blocker, BlockedID: x.Blocked, CreatedAt: now})
		merged++
	}
	for _, f := range b.Friendships {
		if f.Requester == f.Addressee || k.acting(f.Requester) != nil || k.acting(f.Addressee) != nil ||
			k.imported[f.Requester] && k.imported[f.Addressee] && b.Linked != f.Requester && b.Linked != f.Addressee ||
			k.blockAt(f.Requester, f.Addressee) >= 0 || k.blockAt(f.Addressee, f.Requester) >= 0 {
			continue
		}
		// socialtest's store fails only on what was just checked: its errors can't happen here.
		have, err := k.repo.GetFriendship(ctx, f.Requester, f.Addressee)
		switch {
		case err != nil:
			_ = k.repo.CreateFriendship(ctx, social.Friendship{RequesterID: f.Requester, AddresseeID: f.Addressee, CreatedAt: now})
			if f.Accepted {
				_ = k.repo.AcceptFriendship(ctx, f.Requester, f.Addressee, now)
			}
		case have.Accepted, have.RequesterID == f.Requester && !f.Accepted:
			continue
		default:
			_ = k.repo.AcceptFriendship(ctx, have.RequesterID, have.AddresseeID, now)
		}
		merged++
	}
	for _, s := range b.Done {
		if k.acting(s) == nil {
			k.imported[s] = true
		}
	}
	writeJSON(w, http.StatusOK, client.ImportReply{Merged: merged})
}

// reply answers v, 204 when nil, or err as kipitid does.
func (k *Kipitid) reply(w http.ResponseWriter, v any, err error) {
	switch {
	case err != nil:
		k.fail(w, err)
	case v == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, v)
	}
}

func (k *Kipitid) fail(w http.ResponseWriter, err error) {
	var e *client.APIError
	var se *social.Error
	switch {
	case errors.As(err, &e):
	case errors.As(err, &se):
		e = invalid(se.Code, se.Msg)
		if errors.Is(se, social.ErrForbidden) {
			e.Status = http.StatusForbidden
		}
	case errors.Is(err, social.ErrNotFound):
		e = &client.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	default:
		e = &client.APIError{Status: http.StatusConflict, Code: "conflict", Message: err.Error()}
	}
	writeJSON(w, e.Status, e)
}

// world is kipitid's people, friendships and blocks, by subject: socialtest's store, with an event for each one
// written, and only the users not deleted.
type world struct {
	*socialtest.Fake
	k *Kipitid
}

func (w world) GetPerson(ctx context.Context, id string) (social.Person, social.Visibility, error) {
	if _, ok := w.k.users[id]; !ok {
		return social.Person{}, "", social.ErrNotFound
	}
	return w.Fake.GetPerson(ctx, id)
}

func (w world) CreateFriendship(ctx context.Context, f social.Friendship) error {
	err := w.Fake.CreateFriendship(ctx, f)
	if err == nil {
		w.k.event(client.EventFriendshipUpserted, f.RequesterID, f.AddresseeID)
	}
	return err
}

func (w world) AcceptFriendship(ctx context.Context, requester, addressee string, at time.Time) error {
	err := w.Fake.AcceptFriendship(ctx, requester, addressee, at)
	if err == nil {
		w.k.acceptedAt[pair(requester, addressee)] = at
		w.k.event(client.EventFriendshipUpserted, requester, addressee)
	}
	return err
}

func (w world) DeleteFriendship(ctx context.Context, a, b string) error {
	f, err := w.GetFriendship(ctx, a, b)
	if err == nil {
		err = w.Fake.DeleteFriendship(ctx, a, b)
	}
	if err == nil {
		delete(w.k.acceptedAt, pair(a, b))
		w.k.event(client.EventFriendshipDeleted, f.RequesterID, f.AddresseeID)
	}
	return err
}

func pair(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}
