package http

import (
	"net/http"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// The apps' writes on shared spaces, each as the user it names.

func toSpace(s spaces.Space) kipitid.Space {
	out := kipitid.Space{ID: s.ID, Name: s.Name, Kind: s.Kind, Starts: s.Starts, Ends: s.Ends, ArchivedAt: s.ArchivedAt,
		Members: make([]kipitid.SpaceMember, len(s.Members))}
	for i, m := range s.Members {
		out.Members[i] = kipitid.SpaceMember{Subject: m.PersonID, Role: m.Role}
	}
	return out
}

func (h *apps) createSpace(w http.ResponseWriter, r *http.Request) {
	var b kipitid.SpaceRequest
	if !decode(w, r, &b) {
		return
	}
	sp := spaces.Space{Name: b.Name, Kind: b.Kind, Starts: b.Starts, Ends: b.Ends, Members: make([]spaces.Member, len(b.Members))}
	for i, m := range b.Members {
		sp.Members[i] = spaces.Member{PersonID: m.Subject, Role: m.Role}
	}
	id, err := h.people.CreateSpace(r.Context(), b.From, sp)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, kipitid.SpaceReply{ID: id})
}

func (h *apps) editSpace(w http.ResponseWriter, r *http.Request) {
	var b kipitid.SpaceChange
	if decode(w, r, &b) {
		h.done(w, h.people.EditSpace(r.Context(), b.From, r.PathValue("id"),
			spaces.Change{Name: b.Name, Kind: b.Kind, Starts: b.Starts, Ends: b.Ends, Archived: b.Archived}))
	}
}

func (h *apps) setSpaceMember(w http.ResponseWriter, r *http.Request) {
	var b kipitid.SpaceMemberRequest
	if decode(w, r, &b) {
		h.done(w, h.people.SetSpaceMember(r.Context(), b.From, r.PathValue("id"), b.To, b.Role))
	}
}

func (h *apps) removeSpaceMember(w http.ResponseWriter, r *http.Request) {
	var b kipitid.FriendshipRequest
	if decode(w, r, &b) {
		h.done(w, h.people.RemoveSpaceMember(r.Context(), b.From, r.PathValue("id"), b.To))
	}
}

func (h *apps) deleteSpace(w http.ResponseWriter, r *http.Request) {
	var b kipitid.SpaceDeletion
	if decode(w, r, &b) {
		h.done(w, h.people.DeleteSpace(r.Context(), b.From, r.PathValue("id")))
	}
}
