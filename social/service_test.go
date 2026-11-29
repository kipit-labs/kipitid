package social_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

type people struct {
	repo          *socialtest.Fake
	svc           *social.Service
	ana, bo, cy   string // friends-only, friends-only, public
	friend, maybe string // ana's friend, and someone ana asked
}

// at is every write's time: the service takes its clock, so stores keep what it gives.
var at = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

func clock() time.Time { return at }

// newPeople is ana with a friend, a pending request she sent, and a public
// stranger, cy.
func newPeople(t *testing.T) people {
	t.Helper()
	f := socialtest.NewFake()
	p := people{repo: f, svc: social.NewService(f, clock), ana: f.AddPerson("Ana", social.VisibilityFriends),
		bo: f.AddPerson("Bo", social.VisibilityFriends), cy: f.AddPerson("Cy", social.VisibilityPublic)}
	p.friend, p.maybe = f.AddPerson("Fred", social.VisibilityPrivate), f.AddPerson("May", social.VisibilityFriends)
	ctx := context.Background()
	for _, pair := range [][2]string{{p.ana, p.friend}, {p.friend, p.ana}, {p.ana, p.maybe}} {
		if _, err := p.svc.AddFriend(ctx, pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// A request becomes a friendship when the other side adds back; either side
// can end it, and only once.
func TestFriendRequests(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	s := p.svc
	steps := []struct {
		name     string
		by, to   string
		want     social.Relation
		wantErr  error
		relation social.Relation // of to, as by sees them, after the step
	}{
		{name: "befriend yourself", by: p.ana, to: p.ana, wantErr: social.ErrSelfFriend, relation: social.RelationSelf},
		{name: "befriend nobody", by: p.ana, to: "nobody", wantErr: social.ErrNotFound, relation: social.RelationNone},
		{name: "signed out", by: "", to: p.bo, wantErr: social.ErrUnauthorized, relation: social.RelationNone},
		{name: "ana asks bo", by: p.ana, to: p.bo, want: social.RelationOutgoing, relation: social.RelationOutgoing},
		{name: "ana asks again", by: p.ana, to: p.bo, want: social.RelationOutgoing, relation: social.RelationOutgoing},
		{name: "bo asks cy", by: p.bo, to: p.cy, want: social.RelationOutgoing, relation: social.RelationOutgoing},
		{name: "bo accepts", by: p.bo, to: p.ana, want: social.RelationFriends, relation: social.RelationFriends},
		{name: "bo adds a friend", by: p.bo, to: p.ana, want: social.RelationFriends, relation: social.RelationFriends},
	}
	for _, st := range steps {
		rel, err := s.AddFriend(ctx, st.by, st.to)
		if !errors.Is(err, st.wantErr) || rel != st.want {
			t.Fatalf("%s: AddFriend = %q, %v; want %q, %v", st.name, rel, err, st.want, st.wantErr)
		}
		if got, err := s.Relation(ctx, st.by, st.to); err != nil || got != st.relation {
			t.Fatalf("%s: Relation = %q, %v; want %q", st.name, got, err, st.relation)
		}
	}
	if got, _ := s.Relation(ctx, p.cy, p.bo); got != social.RelationIncoming {
		t.Errorf("cy sees bo's request as %q", got)
	}

	c, err := s.Connections(ctx, p.ana)
	ana := func(ids ...string) []social.Person {
		out := []social.Person{}
		for _, id := range ids {
			person, _, _ := p.repo.GetPerson(ctx, id)
			out = append(out, person)
		}
		return out
	}
	if err != nil || !slices.Equal(c.Friends, ana(p.bo, p.friend)) || !slices.Equal(c.Outgoing, ana(p.maybe)) || len(c.Incoming) != 0 {
		t.Fatalf("ana's connections = %+v, %v", c, err)
	}

	// Unfriending, cancelling and declining are the same removal.
	for _, other := range []string{p.bo, p.maybe} {
		if err := s.RemoveFriend(ctx, p.ana, other); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveFriend(ctx, other, p.ana); !errors.Is(err, social.ErrNotFound) {
			t.Errorf("remove twice = %v, want ErrNotFound", err)
		}
	}
	if err := s.RemoveFriend(ctx, "", p.ana); !errors.Is(err, social.ErrUnauthorized) {
		t.Errorf("signed out remove = %v", err)
	}
	if _, err := s.Connections(ctx, ""); !errors.Is(err, social.ErrUnauthorized) {
		t.Errorf("signed out connections = %v", err)
	}
	if got, _ := s.Relation(ctx, p.ana, p.bo); got != social.RelationNone {
		t.Errorf("after unfriending: %q", got)
	}
}

// race makes Create fail as if the other side's request landed just before.
type race struct {
	social.Repo
	before func() // runs once, before the first Create
	ghost  bool   // Get never finds what Create conflicts with
}

func (r *race) CreateFriendship(ctx context.Context, f social.Friendship) error {
	if r.before != nil {
		r.before()
		r.before = nil
	}
	if r.ghost {
		return social.ErrConflict
	}
	return r.Repo.CreateFriendship(ctx, f)
}

func (r *race) GetFriendship(ctx context.Context, a, b string) (social.Friendship, error) {
	if r.ghost {
		return social.Friendship{}, social.ErrNotFound
	}
	return r.Repo.GetFriendship(ctx, a, b)
}

// Two people asking each other at once end up friends; a conflict that
// never shows up again is reported instead of retried forever.
func TestAddFriendRace(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		ghost   bool
		want    social.Relation
		wantErr error
	}{
		{name: "the other side asked at the same time", want: social.RelationFriends},
		{name: "the conflict never shows", ghost: true, wantErr: social.ErrConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := socialtest.NewFake()
			ana, bo := f.AddPerson("Ana", social.VisibilityFriends), f.AddPerson("Bo", social.VisibilityFriends)
			r := &race{Repo: f, ghost: c.ghost, before: func() {
				_, _ = social.NewService(f, time.Now).AddFriend(ctx, bo, ana)
			}}
			rel, err := social.NewService(r, time.Now).AddFriend(ctx, ana, bo)
			if rel != c.want || !errors.Is(err, c.wantErr) {
				t.Fatalf("AddFriend = %q, %v; want %q, %v", rel, err, c.want, c.wantErr)
			}
		})
	}
}

// Friendships carry the service's clock, not the store's.
func TestFriendshipTime(t *testing.T) {
	p := newPeople(t)
	f, err := p.repo.GetFriendship(context.Background(), p.ana, p.maybe)
	if err != nil || !f.CreatedAt.Equal(at) {
		t.Fatalf("created %v, %v; want %v", f.CreatedAt, err, at)
	}
}
