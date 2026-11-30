package http

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/people"
	"github.com/kipit-labs/kipitid/social"
)

// The apps' API, /api/v1: server to server, with the app's client credentials (HTTP Basic), no session or cookie.
// An app acts as the user it names: a kipit app's secret can act as any user on friendships and the profile, nothing
// else. Only kipit apps, which only the operator makes, are let in: any other app is first_party_only.

type apps struct {
	api    *API
	people *people.Service
	// check accepts a kipit app's secret (provider.Service.CheckApp: hashes compared in constant time), and answers
	// domain.ErrFirstPartyOnly to another app's.
	check func(id, secret string) error
	// limiter counts wrong secrets only, apart from the users' sign-ins: an app's own traffic, however busy, never
	// locks it or the people behind its address out.
	limiter *failLimiter
	mux     *http.ServeMux
}

// Apps serves /api/v1 for the clients check accepts. Wrong secrets count against the address, 10 in 15 minutes.
func (a *API) Apps(svc *people.Service, check func(id, secret string) error) http.Handler {
	h := &apps{api: a, people: svc, check: check, limiter: newFailLimiter(10, 15*time.Minute), mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /api/v1/changes", h.changes)
	h.mux.HandleFunc("GET /api/v1/snapshot", h.snapshot)
	h.mux.HandleFunc("POST /api/v1/friendships", h.addFriend)
	h.mux.HandleFunc("POST /api/v1/friendships/accept", h.acceptFriend)
	h.mux.HandleFunc("DELETE /api/v1/friendships", h.removeFriend)
	h.mux.HandleFunc("PATCH /api/v1/users/{subject}", h.updateUser)
	h.mux.HandleFunc("POST /api/v1/import/friendships", h.importFriendships)
	h.mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint", nil)
	})
	return h
}

func (h *apps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip := clientNet(r)
	// Only failures count, not checks running: a burst of guesses may all be checked, but a secret is 32
	// characters or more (config.MinSecretLength), and the check costs a hash.
	if h.limiter.failed(ip) {
		tooMany(w)
		return
	}
	id, secret, ok := r.BasicAuth()
	err := domain.ErrUnauthorized
	if ok {
		err = h.check(id, secret)
	}
	if errors.Is(err, domain.ErrFirstPartyOnly) { // its own secret: no guess
		h.api.fail(w, err)
		return
	}
	if err != nil {
		if ok { // a guess; no credentials at all guess nothing
			h.limiter.fail(r.Context(), ip)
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
		writeError(w, http.StatusBadRequest, se.Code, se.Msg, se.Params)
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
	ch, err := h.people.Changes(r.Context(), after)
	if err != nil {
		h.fail(w, err)
		return
	}
	out := kipitid.Changes{Epoch: ch.Epoch, Cursor: ch.Cursor, More: ch.More, Events: make([]kipitid.Event, len(ch.Events))}
	for i, e := range ch.Events {
		out.Events[i] = kipitid.Event{Seq: e.Seq, At: e.At, Kind: string(e.Kind), Subject: e.UserID, Other: e.OtherID,
			SID: e.SessionID}
		if e.User != nil {
			u := toUser(*e.User)
			out.Events[i].User = &u
		}
		if e.Friendship != nil {
			f := toFriendship(*e.Friendship)
			out.Events[i].Friendship = &f
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *apps) snapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := h.people.Snapshot(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	out := kipitid.Snapshot{Epoch: snap.Epoch, Cursor: snap.Cursor, Users: make([]kipitid.User, len(snap.Users)),
		Friendships: make([]kipitid.Friendship, len(snap.Friendships)), Deleted: snap.Deleted}
	for i, u := range snap.Users {
		out.Users[i] = toUser(u)
	}
	for i, f := range snap.Friendships {
		out.Friendships[i] = toFriendship(f)
	}
	writeJSON(w, http.StatusOK, out)
}

// toUser is what every app may know of a person: no email, no ban reason.
func toUser(u domain.User) kipitid.User {
	return kipitid.User{Subject: u.ID, Name: u.Name, Username: u.Username, Language: u.Language, Unit: string(u.Unit), Visibility: u.Visibility,
		Banned: u.BannedAt != nil, SessionsRevokedAt: u.SessionsRevokedAt}
}

func toFriendship(f domain.Friendship) kipitid.Friendship {
	return kipitid.Friendship{Requester: f.RequesterID, Addressee: f.AddresseeID, Accepted: f.Accepted, CreatedAt: f.CreatedAt,
		AcceptedAt: f.AcceptedAt}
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

func (h *apps) done(w http.ResponseWriter, err error) {
	if err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *apps) updateUser(w http.ResponseWriter, r *http.Request) {
	var b kipitid.ProfileRequest
	if !decode(w, r, &b) {
		return
	}
	p := auth.Profile{Name: b.Name, Language: b.Language, Visibility: b.Visibility}
	if b.Unit != nil {
		u := domain.Unit(*b.Unit)
		p.Unit = &u
	}
	u, err := h.people.UpdateProfile(r.Context(), r.PathValue("subject"), p)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUser(u))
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
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	n, err := h.people.Import(r.Context(), client, fs, b.Done, b.Linked)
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
