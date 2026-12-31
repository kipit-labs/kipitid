package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/people"
	"github.com/kipit-labs/kipitid/social"
)

// The apps' API, /api/v1: server to server, with the app's client credentials (HTTP Basic), no session or cookie.
// An app acts as the user it names: a kipit app's secret can act as any user on friendships, blocks and spaces; in another
// app, only as someone signed in to it, where an admin let it (passes.go); the
// profile is edited on kipitid's account page only. Only kipit apps, which only the operator makes, are let in: any other app is first_party_only.

type apps struct {
	api    *API
	people *people.Service
	// check accepts a kipit app's secret (provider.Service.CheckApp: hashes compared in constant time), and answers
	// domain.ErrFirstPartyOnly to another app's.
	check func(ctx context.Context, id, secret string) error
	// world is whether a kipit app is among the clients (provider.Service.World): without one, /api/v1 doesn't exist.
	world func() bool
	// themed is whether an app wears this server's theme (provider.Service.Themed).
	themed func(ctx context.Context, id string) (bool, error)
	passes *passes
	// limiter counts wrong secrets only, apart from the users' sign-ins: an app's own traffic, however busy, never
	// locks it or the people behind its address out.
	limiter accountshttp.Limiter
	mux     *http.ServeMux
}

// Apps serves /api/v1 for the clients check accepts. Wrong secrets count against the address, 10 in 15 minutes.
func (a *API) Apps(svc *people.Service, check func(ctx context.Context, id, secret string) error, world func() bool,
	themed func(ctx context.Context, id string) (bool, error), issuer string, calls Calls) http.Handler {
	a.people = svc
	h := &apps{api: a, people: svc, check: check, world: world, themed: themed, passes: newPasses(issuer, calls), limiter: accountshttp.NewLimiter(10, 15*time.Minute), mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /api/v1/changes", h.changes)
	h.mux.HandleFunc("GET /api/v1/snapshot", h.snapshot)
	h.mux.HandleFunc("GET /api/v1/users/{subject}/picture/{version}", h.picture)
	h.mux.HandleFunc("GET /api/v1/theme", h.theme)
	h.mux.HandleFunc("GET /api/v1/apps", h.callable)
	h.mux.HandleFunc("POST /api/v1/passes", h.pass)
	h.mux.HandleFunc("POST /api/v1/friendships", h.addFriend)
	h.mux.HandleFunc("POST /api/v1/friendships/accept", h.acceptFriend)
	h.mux.HandleFunc("DELETE /api/v1/friendships", h.removeFriend)
	h.mux.HandleFunc("PUT /api/v1/blocks", h.block)
	h.mux.HandleFunc("DELETE /api/v1/blocks", h.unblock)
	h.mux.HandleFunc("POST /api/v1/import/friendships", h.importFriendships)
	h.mux.HandleFunc("POST /api/v1/spaces", h.createSpace)
	h.mux.HandleFunc("PATCH /api/v1/spaces/{id}", h.editSpace)
	h.mux.HandleFunc("DELETE /api/v1/spaces/{id}", h.deleteSpace)
	h.mux.HandleFunc("PUT /api/v1/spaces/{id}/members", h.setSpaceMember)
	h.mux.HandleFunc("DELETE /api/v1/spaces/{id}/members", h.removeSpaceMember)
	h.mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint", nil)
	})
	return h
}

func (h *apps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.world() { // the API answers, as for any path it doesn't serve
		h.api.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// Only failures count, not checks running: a burst of guesses may all be checked, but a secret is 32
	// characters or more (config.MinSecretLength), and the check costs a hash.
	if h.limiter.Failed(r) {
		tooMany(w)
		return
	}
	id, secret, ok := r.BasicAuth()
	err := domain.ErrUnauthorized
	if ok {
		err = h.check(r.Context(), id, secret)
	}
	if errors.Is(err, domain.ErrFirstPartyOnly) { // its own secret: no guess
		h.api.fail(w, err)
		return
	}
	if err != nil {
		if ok { // a guess; no credentials at all guess nothing
			h.limiter.Fail(r)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="kipitid"`)
		writeError(w, http.StatusUnauthorized, "invalid_client", "this app's client credentials are refused", nil)
		return
	}
	h.mux.ServeHTTP(w, r)
}

func (h *apps) fail(w http.ResponseWriter, err error) {
	var se *social.Error
	if errors.As(err, &se) {
		writeError(w, status(se.Kind), se.Code, se.Msg, se.Params)
		return
	}
	h.api.fail(w, err)
}

func (h *apps) changes(w http.ResponseWriter, r *http.Request) {
	after, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if err != nil || after < 0 {
		writeError(w, http.StatusBadRequest, "invalid", "after must be a cursor kipitid handed out", nil)
		return
	}
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	ch, err := h.people.Changes(r.Context(), client, after, knows(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	out := kipitid.Changes{Epoch: ch.Epoch, Cursor: ch.Cursor, More: ch.More, Events: make([]kipitid.Event, len(ch.Events))}
	for i, e := range ch.Events {
		out.Events[i] = kipitid.Event{Seq: e.Seq, At: e.At, Kind: string(e.Kind), Subject: e.UserID, Other: e.OtherID,
			SID: e.SessionID, SpaceID: e.SpaceID}
		if e.User != nil {
			u := toUser(*e.User)
			out.Events[i].User = &u
		}
		if e.Friendship != nil {
			f := toFriendship(*e.Friendship)
			out.Events[i].Friendship = &f
		}
		if e.Block != nil {
			b := toBlock(*e.Block)
			out.Events[i].Block = &b
		}
		if e.Space != nil {
			s := toSpace(*e.Space)
			out.Events[i].Space = &s
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// theme is the look the app takes from this server, never its name or logo: people tell the apps apart by theirs.
func (h *apps) theme(w http.ResponseWriter, r *http.Request) {
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	on, err := h.themed(r.Context(), client)
	var t kipitid.Theme
	if err == nil && on {
		b := h.api.auth.Branding(r.Context())
		t = kipitid.Theme{Accent: b.Accent, AccentDark: b.AccentDark, Tint: b.Tint, Radius: b.Radius, Font: b.Font, Density: b.Density}
	}
	reply(h.api, w, http.StatusOK, t, err)
}

// knows is what the app says it does: an older one doesn't, and goes without. spaces isn't one more with: an older
// kipitid compares that to blocks alone.
func knows(r *http.Request) people.Aware {
	q := r.URL.Query()
	return people.Aware{Blocks: q.Get("with") == kipitid.WithBlocks, Spaces: q.Get("spaces") == "1"}
}

func (h *apps) snapshot(w http.ResponseWriter, r *http.Request) {
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	snap, err := h.people.Snapshot(r.Context(), client, knows(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	out := kipitid.Snapshot{Epoch: snap.Epoch, Cursor: snap.Cursor, Users: make([]kipitid.User, len(snap.Users)),
		Friendships: make([]kipitid.Friendship, len(snap.Friendships)), Deleted: snap.Deleted,
		DeletedSpaces: snap.DeletedSpaces}
	for i, u := range snap.Users {
		out.Users[i] = toUser(u)
	}
	for i, f := range snap.Friendships {
		out.Friendships[i] = toFriendship(f)
	}
	if snap.Blocks != nil { // null to an app that doesn't know them
		out.Blocks = make([]kipitid.Block, len(snap.Blocks))
	}
	for i, b := range snap.Blocks {
		out.Blocks[i] = toBlock(b)
	}
	for _, s := range snap.Spaces {
		out.Spaces = append(out.Spaces, toSpace(s))
	}
	writeJSON(w, http.StatusOK, out)
}

// toUser is what every app may know of a person: no email, no ban reason.
func toUser(u domain.User) kipitid.User {
	return kipitid.User{Subject: u.ID, Name: u.Name, Username: u.Username, Language: u.Language, Unit: string(u.Unit), Visibility: u.Visibility, Picture: u.Picture,
		Banned: u.BannedAt != nil, SessionsRevokedAt: u.SessionsRevokedAt}
}

// picture is a person's picture, for an app that may know them. Its version never changes: the app may keep it.
func (h *apps) picture(w http.ResponseWriter, r *http.Request) {
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	if err := h.people.Knows(r.Context(), client, r.PathValue("subject")); err != nil {
		h.fail(w, err)
		return
	}
	data, err := h.api.auth.Picture(r.Context(), r.PathValue("subject"), r.PathValue("version"))
	h.api.sendPicture(w, data, err, "no-store")
}

func toFriendship(f domain.Friendship) kipitid.Friendship {
	return kipitid.Friendship{Requester: f.RequesterID, Addressee: f.AddresseeID, Accepted: f.Accepted, CreatedAt: f.CreatedAt,
		AcceptedAt: f.AcceptedAt}
}

func toBlock(b social.Block) kipitid.Block {
	return kipitid.Block{Blocker: b.BlockerID, Blocked: b.BlockedID, CreatedAt: b.CreatedAt}
}

func (h *apps) addFriend(w http.ResponseWriter, r *http.Request) {
	var b kipitid.FriendshipRequest
	if !decode(w, r, &b) {
		return
	}
	rel, err := h.people.AddFriend(r.Context(), b.From, b.To)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, social.RelationReply{Relation: rel})
}

func (h *apps) acceptFriend(w http.ResponseWriter, r *http.Request) {
	var b kipitid.FriendshipRequest
	if decode(w, r, &b) {
		h.done(w, h.people.AcceptFriend(r.Context(), b.From, b.To))
	}
}

func (h *apps) removeFriend(w http.ResponseWriter, r *http.Request) {
	var b kipitid.FriendshipRequest
	if decode(w, r, &b) {
		h.done(w, h.people.RemoveFriend(r.Context(), b.From, b.To))
	}
}

func (h *apps) block(w http.ResponseWriter, r *http.Request) {
	var b kipitid.FriendshipRequest
	if decode(w, r, &b) {
		h.done(w, h.people.Block(r.Context(), b.From, b.To))
	}
}

func (h *apps) unblock(w http.ResponseWriter, r *http.Request) {
	var b kipitid.FriendshipRequest
	if decode(w, r, &b) {
		h.done(w, h.people.Unblock(r.Context(), b.From, b.To))
	}
}

func (h *apps) done(w http.ResponseWriter, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *apps) importFriendships(w http.ResponseWriter, r *http.Request) {
	var b kipitid.ImportRequest
	if !decode(w, r, &b) {
		return
	}
	fs := make([]social.Friendship, len(b.Friendships))
	for i, f := range b.Friendships {
		fs[i] = social.Friendship{RequesterID: f.Requester, AddresseeID: f.Addressee, Accepted: f.Accepted}
	}
	bs := make([]social.Block, len(b.Blocks))
	for i, x := range b.Blocks {
		bs[i] = social.Block{BlockerID: x.Blocker, BlockedID: x.Blocked}
	}
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	n, err := h.people.Import(r.Context(), client, fs, bs, b.Done, b.Linked)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, kipitid.ImportReply{Merged: n})
}

// KickAfterWrites calls kick after each request that may have changed people: any but a GET or HEAD, and every
// OpenID Connect request (a sign-out may come as a GET).
func KickAfterWrites(h http.Handler, kick func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/oidc/") {
			kick()
		}
	})
}
