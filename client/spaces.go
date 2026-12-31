package client

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// Space is a space people share, whole. In a restricted app's copy its Members are only those who may sign in to the
// app: maybe no owner, and with none of them the space is its ID and nothing else.
type Space struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Kind       spaces.Kind   `json:"kind"`
	Starts     string        `json:"starts,omitempty"`
	Ends       string        `json:"ends,omitempty"`
	ArchivedAt *time.Time    `json:"archivedAt,omitempty"`
	Members    []SpaceMember `json:"members"`
}

// SpaceMember is a person in a space, who joined first first.
type SpaceMember struct {
	Subject string      `json:"subject"`
	Role    spaces.Role `json:"role"`
}

// SpaceRequest is the body of POST /api/v1/spaces: From makes the space, owns it, and adds Members, friends of theirs.
type SpaceRequest struct {
	From    string        `json:"from"`
	Name    string        `json:"name"`
	Kind    spaces.Kind   `json:"kind"`
	Starts  string        `json:"starts,omitempty"`
	Ends    string        `json:"ends,omitempty"`
	Members []SpaceMember `json:"members,omitempty"`
}

// SpaceReply answers it.
type SpaceReply struct {
	ID string `json:"id"`
}

// SpaceChange is the body of PATCH /api/v1/spaces/{id}: the fields to change.
type SpaceChange struct {
	From     string       `json:"from"`
	Name     *string      `json:"name,omitempty"`
	Kind     *spaces.Kind `json:"kind,omitempty"`
	Starts   *string      `json:"starts,omitempty"`
	Ends     *string      `json:"ends,omitempty"`
	Archived *bool        `json:"archived,omitempty"`
}

// SpaceMemberRequest is the body of PUT /api/v1/spaces/{id}/members: From adds To, or changes their role. Taking To out
// (DELETE) takes a FriendshipRequest.
type SpaceMemberRequest struct {
	From string      `json:"from"`
	To   string      `json:"to"`
	Role spaces.Role `json:"role"`
}

// SpaceDeletion is the body of DELETE /api/v1/spaces/{id}.
type SpaceDeletion struct {
	From string `json:"from"`
}

// SpaceCopy is the app's copy of kipitid's spaces, which Sync keeps. The ids are kipitid's: an app with spaces of its own
// keeps kipitid's beside its own.
type SpaceCopy interface {
	// PutSpace makes or updates the space s.ID and makes its members exactly s.Members, the app's own user ids: whoever
	// isn't among them is let in no more. In a restricted app there may be no owner among them.
	PutSpace(ctx context.Context, s spaces.Space) error
	// EmptySpace takes everyone out of the space id: nobody the app knows is in it any more. Its content stays, someone
	// may come back. nil when the app has no such space.
	EmptySpace(ctx context.Context, id string) error
	// UnlinkSpace says kipitid deleted the space id: the app keeps its content as a space of its own, with the members it
	// had. nil when the app has no such space.
	UnlinkSpace(ctx context.Context, id string) error
}

// CopySpaces has the sync keep the app's spaces too. Call it before Run; without it kipitid sends none. An app that comes
// to it takes a snapshot, which has those made before.
func (p *Puller) CopySpaces(s SpaceCopy) { p.spaces = s }

// Spaces is spaces.Service once connected to kipitid: it writes there, as the users' subjects, and pulls before it
// returns, as Friends does. People are the app's ids, spaces kipitid's.
type Spaces struct{ p *Puller }

// Spaces sends the app's space actions to kipitid.
func (p *Puller) Spaces() *Spaces { return &Spaces{p: p} }

// Create makes a space of sp's name, kind and dates, by's own, with sp's members. It returns its id.
func (s *Spaces) Create(ctx context.Context, by string, sp spaces.Space) (string, error) {
	req := SpaceRequest{Name: sp.Name, Kind: sp.Kind, Starts: sp.Starts, Ends: sp.Ends}
	for _, m := range sp.Members {
		subject, err := s.p.people.Subject(ctx, m.PersonID)
		if err != nil {
			return "", err
		}
		req.Members = append(req.Members, SpaceMember{Subject: subject, Role: m.Role})
	}
	var out SpaceReply
	err := s.write(ctx, http.MethodPost, "", by, &req.From, &req, &out)
	return out.ID, err
}

// Edit changes the space id: an editor its dates, an owner anything.
func (s *Spaces) Edit(ctx context.Context, by, id string, c spaces.Change) error {
	req := SpaceChange{Name: c.Name, Kind: c.Kind, Starts: c.Starts, Ends: c.Ends, Archived: c.Archived}
	return s.write(ctx, http.MethodPatch, "/"+url.PathEscape(id), by, &req.From, &req, nil)
}

// SetMember adds by's friend personID to the space id, or gives a member another role.
func (s *Spaces) SetMember(ctx context.Context, by, id, personID string, role spaces.Role) error {
	to, err := s.p.people.Subject(ctx, personID)
	if err != nil {
		return err
	}
	req := SpaceMemberRequest{To: to, Role: role}
	return s.write(ctx, http.MethodPut, "/"+url.PathEscape(id)+"/members", by, &req.From, &req, nil)
}

// RemoveMember has an owner take personID out of the space id, or by leave it.
func (s *Spaces) RemoveMember(ctx context.Context, by, id, personID string) error {
	to, err := s.p.people.Subject(ctx, personID)
	if err != nil {
		return err
	}
	req := FriendshipRequest{To: to}
	return s.write(ctx, http.MethodDelete, "/"+url.PathEscape(id)+"/members", by, &req.From, &req, nil)
}

// Delete deletes the space id for every app; each keeps what it has in it.
func (s *Spaces) Delete(ctx context.Context, by, id string) error {
	var req SpaceDeletion
	return s.write(ctx, http.MethodDelete, "/"+url.PathEscape(id), by, &req.From, &req, nil)
}

// write sends req, whose from is by's subject, and pulls the change.
func (s *Spaces) write(ctx context.Context, method, path, by string, from *string, req, out any) error {
	if by == "" {
		return social.ErrUnauthorized
	}
	var err error
	if *from, err = s.p.people.Subject(ctx, by); err != nil {
		return err
	}
	if err = s.p.c.call(ctx, method, "/spaces"+path, req, out); err == nil {
		s.p.pull(ctx)
	}
	return err
}

// know is what the app says it knows, as parameters of what it pulls. Spaces have one of their own: a kipitid that
// doesn't know them takes a with of blocks alone.
func (p *Puller) know() string {
	if p.spaces == nil {
		return "with=" + WithBlocks
	}
	return "with=" + WithBlocks + "&spaces=1"
}

// putSpace makes the app's copy of s kipitid's. A member the app doesn't have yet is left out: they were added since,
// and a later event says so.
func (p *Puller) putSpace(ctx context.Context, s Space) error {
	out := spaces.Space{ID: s.ID, Name: s.Name, Kind: s.Kind, Starts: s.Starts, Ends: s.Ends, ArchivedAt: s.ArchivedAt}
	for _, m := range s.Members {
		id, err := p.people.UserID(ctx, m.Subject)
		if err := ignoreNotFound(err); err != nil {
			return err
		}
		if id != "" {
			out.Members = append(out.Members, spaces.Member{PersonID: id, Role: m.Role})
		}
	}
	if len(out.Members) == 0 {
		return p.spaces.EmptySpace(ctx, s.ID)
	}
	return p.spaces.PutSpace(ctx, out)
}

// snapshotSpaces makes the app's copy of the snapshot's spaces kipitid's. One only missing from it is kept, as a user is:
// kipitid may be empty or restored from an old backup.
func (p *Puller) snapshotSpaces(ctx context.Context, snap Snapshot) error {
	if p.spaces == nil {
		return nil
	}
	for _, s := range snap.Spaces {
		if err := p.putSpace(ctx, s); err != nil {
			return err
		}
	}
	for _, id := range snap.DeletedSpaces {
		if err := p.spaces.UnlinkSpace(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
