// Package socialtest holds the contract every social storage adapter passes,
// the visibility table feed queries are tested against, and an in-memory
// store to unit-test code built on social.
package socialtest

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/kipit-labs/kipitid/social"
)

// Fake is an in-memory social.Repo and social.InteractionRepo, kept like the
// SQL stores: one friendship per pair. Not safe for concurrent use.
type Fake struct {
	people   map[string]fakePerson
	pairs    map[[2]string]fakeFriendship
	kudos    map[[2]string]bool
	comments []social.Comment
	next     int
	blocks   []social.Block
	owners   map[string]string // by item
}

type fakePerson struct {
	person     social.Person
	visibility social.Visibility
}

type fakeFriendship struct {
	social.Friendship
	acceptedAt time.Time
}

func NewFake() *Fake {
	return &Fake{people: map[string]fakePerson{}, pairs: map[[2]string]fakeFriendship{}, kudos: map[[2]string]bool{}, owners: map[string]string{}}
}

func (f *Fake) id() string {
	f.next++
	return strconv.Itoa(f.next)
}

// AddPerson adds an account and returns its id.
func (f *Fake) AddPerson(name string, v social.Visibility) string {
	id := f.id()
	f.AddPersonWithID(id, name, v)
	return id
}

// AddPersonWithID adds an account under an id the app chose, such as one its
// sessions carry. The fake's own ids are small numbers: don't reuse those.
func (f *Fake) AddPersonWithID(id, name string, v social.Visibility) {
	f.people[id] = fakePerson{social.Person{ID: id, Name: name}, v}
}

// SetVisibility changes who sees an account's items; an unknown id is left
// unknown.
func (f *Fake) SetVisibility(id string, v social.Visibility) {
	if p, ok := f.people[id]; ok {
		p.visibility = v
		f.people[id] = p
	}
}

// SetJoined says whether an account joined the app; until then the fake doesn't
// say. An unknown id is left unknown.
func (f *Fake) SetJoined(id string, joined bool) {
	if p, ok := f.people[id]; ok {
		p.person.Joined = &joined
		f.people[id] = p
	}
}

// AddItem returns the id of a new item of ownerID's; the fake keeps only that, and its kudos and comments.
func (f *Fake) AddItem(ownerID string) string {
	id := "item" + f.id()
	f.owners[id] = ownerID
	return id
}

func key(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}

func (f *Fake) GetPerson(_ context.Context, id string) (social.Person, social.Visibility, error) {
	p, ok := f.people[id]
	if !ok {
		return social.Person{}, "", social.ErrNotFound
	}
	return p.person, p.visibility, nil
}

func (f *Fake) GetFriendship(_ context.Context, a, b string) (social.Friendship, error) {
	fr, ok := f.pairs[key(a, b)]
	if !ok {
		return social.Friendship{}, social.ErrNotFound
	}
	return fr.Friendship, nil
}

func (f *Fake) CreateFriendship(_ context.Context, fr social.Friendship) error {
	k := key(fr.RequesterID, fr.AddresseeID)
	if _, ok := f.pairs[k]; ok {
		return social.ErrConflict
	}
	f.pairs[k] = fakeFriendship{Friendship: fr}
	return nil
}

func (f *Fake) AcceptFriendship(_ context.Context, requesterID, addresseeID string, at time.Time) error {
	k := key(requesterID, addresseeID)
	fr, ok := f.pairs[k]
	if !ok || fr.RequesterID != requesterID || fr.Accepted {
		return social.ErrNotFound
	}
	fr.Accepted, fr.acceptedAt = true, at
	f.pairs[k] = fr
	return nil
}

func (f *Fake) DeleteFriendship(_ context.Context, a, b string) error {
	k := key(a, b)
	if _, ok := f.pairs[k]; !ok {
		return social.ErrNotFound
	}
	delete(f.pairs, k)
	return nil
}

func (f *Fake) ListConnections(_ context.Context, userID string) ([]social.Connection, error) {
	out := []social.Connection{}
	for k, fr := range f.pairs {
		other := k[0]
		if other == userID {
			other = k[1]
		} else if k[1] != userID {
			continue
		}
		if fr.RelationFor(userID) == social.RelationIncoming && f.blocked(userID, other) {
			continue
		}
		since := fr.CreatedAt
		if fr.Accepted {
			since = fr.acceptedAt
		}
		out = append(out, social.Connection{Person: f.people[other].person, Relation: fr.RelationFor(userID), Since: since})
	}
	slices.SortFunc(out, func(a, b social.Connection) int {
		return cmp.Or(b.Since.Compare(a.Since), cmp.Compare(a.Person.ID, b.Person.ID))
	})
	return out, nil
}

func (f *Fake) InteractionCounts(_ context.Context, viewerID string, itemIDs []string) (map[string]social.Counts, error) {
	out := map[string]social.Counts{}
	for k := range f.kudos {
		if slices.Contains(itemIDs, k[0]) && f.shows(viewerID, k[0], k[1]) {
			c := out[k[0]]
			c.Kudos++
			c.Kudoed = c.Kudoed || k[1] == viewerID
			out[k[0]] = c
		}
	}
	for _, cm := range f.comments {
		if slices.Contains(itemIDs, cm.ItemID) && f.shows(viewerID, cm.ItemID, cm.Author.ID) {
			c := out[cm.ItemID]
			c.Comments++
			out[cm.ItemID] = c
		}
	}
	return out, nil
}

func (f *Fake) AddKudos(_ context.Context, itemID, userID string, _ time.Time) error {
	f.kudos[[2]string{itemID, userID}] = true
	return nil
}

func (f *Fake) RemoveKudos(_ context.Context, itemID, userID string) error {
	delete(f.kudos, [2]string{itemID, userID})
	return nil
}

func (f *Fake) ListComments(_ context.Context, viewerID, itemID string) ([]social.Comment, error) {
	out := []social.Comment{}
	for _, c := range f.comments {
		if c.ItemID == itemID && f.shows(viewerID, itemID, c.Author.ID) {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b social.Comment) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (f *Fake) CreateComment(_ context.Context, c social.Comment) (social.Comment, error) {
	c.ID = "comment" + f.id()
	c.Author = f.people[c.Author.ID].person
	f.comments = append(f.comments, c)
	return c, nil
}

func (f *Fake) GetComment(_ context.Context, itemID, id string) (social.Comment, error) {
	i := slices.IndexFunc(f.comments, func(c social.Comment) bool { return c.ID == id && c.ItemID == itemID })
	if i < 0 {
		return social.Comment{}, social.ErrNotFound
	}
	return f.comments[i], nil
}

func (f *Fake) DeleteComment(_ context.Context, id string) error {
	n := len(f.comments)
	f.comments = slices.DeleteFunc(f.comments, func(c social.Comment) bool { return c.ID == id })
	if len(f.comments) == n {
		return social.ErrNotFound
	}
	return nil
}
