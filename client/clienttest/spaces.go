package clienttest

import (
	"context"
	"net/http"
	"strconv"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social/spaces"
	"github.com/kipit-labs/kipitid/social/spaces/spacestest"
)

// ActOnSpaces has do act on kipitid's spaces, by the rules, as another app would; people are subjects.
func (k *Kipitid) ActOnSpaces(do func(*spaces.Service) error) error {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	return do(k.spaces)
}

// Spaces are kipitid's now, by id.
func (k *Kipitid) Spaces() []client.Space {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	return k.allSpaces()
}

func (k *Kipitid) allSpaces() []client.Space {
	out := []client.Space{}
	for _, s := range k.spaceRepo.Spaces() {
		out = append(out, toSpace(s))
	}
	return out
}

func toSpace(s spaces.Space) client.Space {
	out := client.Space{ID: s.ID, Name: s.Name, Kind: s.Kind, Starts: s.Starts, Ends: s.Ends, ArchivedAt: s.ArchivedAt, Members: []client.SpaceMember{}}
	for _, m := range s.Members {
		out.Members = append(out.Members, client.SpaceMember{Subject: m.PersonID, Role: m.Role})
	}
	return out
}

func (k *Kipitid) newSpaceID() string {
	k.spacesMade++
	return "space" + strconv.Itoa(k.spacesMade)
}

func (k *Kipitid) createSpace(w http.ResponseWriter, r *http.Request) {
	var b client.SpaceRequest
	if !k.decode(w, r, &b, func() string { return b.From }) {
		return
	}
	sp := spaces.Space{Name: b.Name, Kind: b.Kind, Starts: b.Starts, Ends: b.Ends}
	for _, m := range b.Members {
		sp.Members = append(sp.Members, spaces.Member{PersonID: m.Subject, Role: m.Role})
	}
	id, err := k.spaces.Create(r.Context(), b.From, sp)
	k.reply(w, client.SpaceReply{ID: id}, err)
}

func (k *Kipitid) editSpace(w http.ResponseWriter, r *http.Request) {
	var b client.SpaceChange
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.spaces.Edit(r.Context(), b.From, r.PathValue("id"),
			spaces.Change{Name: b.Name, Kind: b.Kind, Starts: b.Starts, Ends: b.Ends, Archived: b.Archived}))
	}
}

func (k *Kipitid) deleteSpace(w http.ResponseWriter, r *http.Request) {
	var b client.SpaceDeletion
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.spaces.Delete(r.Context(), b.From, r.PathValue("id")))
	}
}

func (k *Kipitid) setSpaceMember(w http.ResponseWriter, r *http.Request) {
	var b client.SpaceMemberRequest
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.spaces.SetMember(r.Context(), b.From, r.PathValue("id"), b.To, b.Role))
	}
}

func (k *Kipitid) removeSpaceMember(w http.ResponseWriter, r *http.Request) {
	var b client.FriendshipRequest
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.spaces.RemoveMember(r.Context(), b.From, r.PathValue("id"), b.To))
	}
}

// spaceRepo is kipitid's spaces: spacestest's store, with an event for each one written.
type spaceRepo struct {
	*spacestest.Fake
	k *Kipitid
}

func (r spaceRepo) told(kind, id string, err error) error {
	if err == nil {
		r.k.event(kind, "", "")
		r.k.events[len(r.k.events)-1].SpaceID = id
	}
	return err
}

func (r spaceRepo) PutSpace(ctx context.Context, s spaces.Space) error {
	return r.told(client.EventSpaceUpserted, s.ID, r.Fake.PutSpace(ctx, s))
}

func (r spaceRepo) ChangeSpace(ctx context.Context, id string, change func(context.Context, *spaces.Space) error) error {
	return r.told(client.EventSpaceUpserted, id, r.Fake.ChangeSpace(ctx, id, change))
}

func (r spaceRepo) DeleteSpace(ctx context.Context, id string) error {
	err := r.told(client.EventSpaceDeleted, id, r.Fake.DeleteSpace(ctx, id))
	if err == nil {
		r.k.deletedSpaces = append(r.k.deletedSpaces, id)
	}
	return err
}

// leaveSpaces takes subject, whose account is being deleted, out of every space.
func (k *Kipitid) leaveSpaces(subject string) {
	for _, s := range k.spaceRepo.Spaces() {
		if s.RoleOf(subject) == "" {
			continue
		}
		if left, ok := s.Without(subject); ok {
			_ = k.spaceRepo.PutSpace(context.Background(), left)
		} else {
			_ = k.spaceRepo.DeleteSpace(context.Background(), s.ID)
		}
	}
}
