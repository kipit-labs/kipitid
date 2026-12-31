package spaces_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
	"github.com/kipit-labs/kipitid/social/spaces"
	"github.com/kipit-labs/kipitid/social/spaces/spacestest"
)

var (
	ctx = context.Background()
	t0  = time.Date(2027, 6, 1, 8, 0, 0, 0, time.UTC)
)

func TestFake(t *testing.T) {
	spacestest.Run(t, func(*testing.T) spacestest.Fixture {
		people := socialtest.NewFake()
		f := spacestest.NewFake(people)
		return spacestest.Fixture{Repo: f, DeletePerson: f.DeletePerson,
			NewPerson: func(name string) string { return people.AddPerson(name, social.VisibilityFriends) }}
	})
}

// world is Ana, friend of Bo and Cy, and Dee, who asked her to be; Bo and Cy aren't friends.
type world struct {
	*spaces.Service
	repo   *spacestest.Fake
	people *socialtest.Fake
}

func newWorld(t *testing.T) world {
	t.Helper()
	people := socialtest.NewFake()
	for _, id := range []string{"ana", "bo", "cy", "dee"} {
		people.AddPersonWithID(id, id, social.VisibilityFriends)
	}
	repo := spacestest.NewFake(people)
	n := 0
	w := world{repo: repo, people: people, Service: spaces.NewService(repo, func() time.Time { return t0 }, func() string { n++; return "s" + strconv.Itoa(n) })}
	w.befriend(t, "ana", "bo")
	w.befriend(t, "cy", "ana")
	must(t, people.CreateFriendship(ctx, social.Friendship{RequesterID: "dee", AddresseeID: "ana", CreatedAt: t0}))
	return w
}

func (w world) befriend(t *testing.T, a, b string) {
	t.Helper()
	must(t, w.people.CreateFriendship(ctx, social.Friendship{RequesterID: a, AddresseeID: b, CreatedAt: t0}))
	must(t, w.people.AcceptFriendship(ctx, a, b, t0))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s = %v, want %v", what, err, want)
	}
}

func p[T any](v T) *T { return &v }

// trip is Ana's, with Bo an editor and Cy a viewer.
func (w world) trip(t *testing.T) string {
	t.Helper()
	id, err := w.Create(ctx, "ana", spaces.Space{Name: "  Vercors\n in  June ", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-14",
		Members: []spaces.Member{{PersonID: "bo", Role: spaces.Editor}, {PersonID: "cy", Role: spaces.Viewer}}})
	must(t, err)
	return id
}

func (w world) get(t *testing.T, id string) spaces.Space {
	t.Helper()
	s, err := w.repo.GetSpace(ctx, id)
	must(t, err)
	return s
}

func TestCreate(t *testing.T) {
	w := newWorld(t)
	want := spaces.Space{ID: "s1", Name: "Vercors in June", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-14", Members: []spaces.Member{
		{PersonID: "ana", Role: spaces.Owner}, {PersonID: "bo", Role: spaces.Editor}, {PersonID: "cy", Role: spaces.Viewer}}}
	if got := w.get(t, w.trip(t)); !reflect.DeepEqual(got, want) {
		t.Errorf("created %+v, want %+v", got, want)
	}

	for name, c := range map[string]struct {
		sp   spaces.Space
		want error
	}{
		"no name":            {spaces.Space{Name: " \t", Kind: spaces.Flat}, spaces.ErrName},
		"a long name":        {spaces.Space{Name: strings.Repeat("é", spaces.MaxName+1), Kind: spaces.Flat}, spaces.ErrName},
		"no kind":            {spaces.Space{Name: "x"}, spaces.ErrKind},
		"a personal one":     {spaces.Space{Name: "x", Kind: "personal"}, spaces.ErrKind},
		"no last day":        {spaces.Space{Name: "x", Kind: spaces.Trip, Starts: "2027-06-12"}, spaces.ErrDates},
		"no first day":       {spaces.Space{Name: "x", Kind: spaces.Trip, Ends: "2027-06-12"}, spaces.ErrDates},
		"days back to front": {spaces.Space{Name: "x", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-11"}, spaces.ErrDates},
		"no such day":        {spaces.Space{Name: "x", Kind: spaces.Trip, Starts: "2027-02-30", Ends: "2027-03-02"}, spaces.ErrDates},
		"a stranger":         {spaces.Space{Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "nobody", Role: spaces.Viewer}}}, spaces.ErrNotFriend},
		"no role":            {spaces.Space{Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "bo"}}}, spaces.ErrMemberRole},
		"its maker a viewer": {spaces.Space{Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "ana", Role: spaces.Viewer}}}, spaces.ErrLastOwner},
	} {
		if id, err := w.Create(ctx, "ana", c.sp); !errors.Is(err, c.want) || id != "" {
			t.Errorf("%s: %q, %v, want %v", name, id, err, c.want)
		}
	}
	if _, err := w.Create(ctx, "ana", spaces.Space{Name: strings.Repeat("é", spaces.MaxName), Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-12"}); err != nil {
		t.Errorf("the longest name, a single day: %v", err)
	}
	if all := w.repo.Spaces(); len(all) != 2 { // the refused ones aren't kept
		t.Errorf("kept %+v", all)
	}
}

// Who may do what: every action by every role, by someone who isn't in the space, and signed out.
func TestRoles(t *testing.T) {
	actions := map[string]struct {
		do func(w world, by, id string) error
		// least is the lowest role that may.
		least spaces.Role
	}{
		"rename":         {func(w world, by, id string) error { return w.Edit(ctx, by, id, spaces.Change{Name: p("New")}) }, spaces.Owner},
		"make it a flat": {func(w world, by, id string) error { return w.Edit(ctx, by, id, spaces.Change{Kind: p(spaces.Flat)}) }, spaces.Owner},
		"archive":        {func(w world, by, id string) error { return w.Edit(ctx, by, id, spaces.Change{Archived: p(true)}) }, spaces.Owner},
		"dates": {func(w world, by, id string) error {
			return w.Edit(ctx, by, id, spaces.Change{Starts: p(""), Ends: p("")})
		}, spaces.Editor},
		"rename with dates": {func(w world, by, id string) error {
			return w.Edit(ctx, by, id, spaces.Change{Starts: p(""), Ends: p(""), Name: p("New")})
		}, spaces.Owner},
		"promote":      {func(w world, by, id string) error { return w.SetMember(ctx, by, id, "cy", spaces.Owner) }, spaces.Owner},
		"take one out": {func(w world, by, id string) error { return w.RemoveMember(ctx, by, id, "el") }, spaces.Owner},
		"delete":       {func(w world, by, id string) error { return w.Delete(ctx, by, id) }, spaces.Owner},
	}
	rank := map[spaces.Role]int{spaces.Viewer: 1, spaces.Editor: 2, spaces.Owner: 3}
	for name, a := range actions {
		for by, role := range map[string]spaces.Role{"ana": spaces.Owner, "bo": spaces.Editor, "cy": spaces.Viewer, "dee": "", "": ""} {
			w := newWorld(t)
			w.people.AddPersonWithID("el", "el", social.VisibilityFriends)
			w.befriend(t, "ana", "el")
			id := w.trip(t)
			must(t, w.SetMember(ctx, "ana", id, "el", spaces.Viewer))
			before := w.get(t, id)
			var want error
			switch {
			case by == "":
				want = social.ErrUnauthorized
			case role == "":
				want = social.ErrNotFound
			case rank[role] < rank[a.least]:
				want = spaces.ErrRole
			}
			err := a.do(w, by, id)
			is(t, name+" by "+by, err, want)
			if after, _ := w.repo.GetSpace(ctx, id); reflect.DeepEqual(after, before) != (want != nil) {
				t.Errorf("%s by %q (%v): %+v", name, by, err, after)
			}
			is(t, name+" of no space", a.do(w, "ana", "none"), social.ErrNotFound)
		}
	}
	if _, err := newWorld(t).Create(ctx, "", spaces.Space{Name: "x", Kind: spaces.Flat}); !errors.Is(err, social.ErrUnauthorized) {
		t.Errorf("create signed out = %v", err)
	}
}

func TestEdit(t *testing.T) {
	w := newWorld(t)
	id := w.trip(t)
	must(t, w.Edit(ctx, "ana", id, spaces.Change{Name: p(" Our  trip "), Archived: p(true)}))
	s := w.get(t, id)
	if s.Name != "Our trip" || s.Kind != spaces.Trip || s.Starts != "2027-06-12" || s.ArchivedAt == nil || !s.ArchivedAt.Equal(t0) {
		t.Errorf("edited: %+v", s)
	}
	is(t, "one day only", w.Edit(ctx, "bo", id, spaces.Change{Starts: p("")}), spaces.ErrDates)
	must(t, w.Edit(ctx, "bo", id, spaces.Change{Ends: p("2027-06-15")}))
	must(t, w.Edit(ctx, "ana", id, spaces.Change{Archived: p(false)}))
	if s = w.get(t, id); s.Starts != "2027-06-12" || s.Ends != "2027-06-15" || s.ArchivedAt != nil {
		t.Errorf("brought back: %+v", s)
	}
}

func TestMembers(t *testing.T) {
	w := newWorld(t)
	id := w.trip(t)
	is(t, "someone who asked to be a friend", w.SetMember(ctx, "ana", id, "dee", spaces.Viewer), spaces.ErrNotFriend)
	must(t, w.SetMember(ctx, "ana", id, "bo", spaces.Owner))
	must(t, w.people.AcceptFriendship(ctx, "dee", "ana", t0))
	is(t, "a friend of another owner's", w.SetMember(ctx, "bo", id, "dee", spaces.Viewer), spaces.ErrNotFriend)
	must(t, w.SetMember(ctx, "ana", id, "dee", spaces.Viewer))

	// Cy, no friend of Bo's, is in already: Bo may change their role. A friendship that ends leaves everyone in.
	must(t, w.SetMember(ctx, "bo", id, "cy", spaces.Editor))
	must(t, w.people.DeleteFriendship(ctx, "ana", "cy"))
	must(t, w.SetMember(ctx, "ana", id, "cy", spaces.Viewer))
	is(t, "an unknown role", w.SetMember(ctx, "ana", id, "cy", "admin"), spaces.ErrMemberRole)
	is(t, "taking out someone who isn't in", w.RemoveMember(ctx, "ana", id, "nobody"), social.ErrNotFound)

	// Everyone may leave, the last owner aside.
	must(t, w.RemoveMember(ctx, "dee", id, "dee"))
	must(t, w.RemoveMember(ctx, "ana", id, "ana"))
	is(t, "the last owner leaves", w.RemoveMember(ctx, "bo", id, "bo"), spaces.ErrLastOwner)
	is(t, "the last owner steps down", w.SetMember(ctx, "bo", id, "bo", spaces.Viewer), spaces.ErrLastOwner)
	is(t, "someone who left", w.Edit(ctx, "ana", id, spaces.Change{Name: p("Mine")}), social.ErrNotFound)
	if got, want := w.get(t, id).Members, []spaces.Member{{PersonID: "bo", Role: spaces.Owner}, {PersonID: "cy", Role: spaces.Viewer}}; !reflect.DeepEqual(got, want) {
		t.Errorf("left: %+v, want %+v", got, want)
	}
}

// Someone blocked, either way, isn't added, and the answer is a stranger's.
func TestBlocked(t *testing.T) {
	for _, b := range []social.Block{{BlockerID: "ana", BlockedID: "bo"}, {BlockerID: "bo", BlockedID: "ana"}} {
		w := newWorld(t)
		must(t, w.people.CreateBlock(ctx, b))
		_, err := w.Create(ctx, "ana", spaces.Space{Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "bo", Role: spaces.Viewer}}})
		is(t, b.BlockerID+" blocked "+b.BlockedID, err, spaces.ErrNotFriend)
	}
}

func TestFull(t *testing.T) {
	w := newWorld(t)
	id := w.trip(t)
	for i := range spaces.MaxMembers - 2 {
		f := "f" + strconv.Itoa(i)
		w.people.AddPersonWithID(f, f, social.VisibilityFriends)
		w.befriend(t, "ana", f)
		var want error
		if i == spaces.MaxMembers-3 {
			want = spaces.ErrFull
		}
		is(t, "friend "+f, w.SetMember(ctx, "ana", id, f, spaces.Viewer), want)
	}
	must(t, w.SetMember(ctx, "ana", id, "f0", spaces.Editor)) // in already
}

func TestWithout(t *testing.T) {
	o, e, v := spaces.Owner, spaces.Editor, spaces.Viewer
	space := func(roles ...spaces.Role) (s spaces.Space) {
		for i, r := range roles {
			s.Members = append(s.Members, spaces.Member{PersonID: strconv.Itoa(i), Role: r})
		}
		return s
	}
	for name, c := range map[string]struct {
		s    spaces.Space
		want []spaces.Role
	}{
		"another owner":     {space(o, v, o, e), []spaces.Role{v, o, e}},
		"the first editor":  {space(o, v, e, e), []spaces.Role{v, o, e}},
		"the first viewer":  {space(o, v, v), []spaces.Role{o, v}},
		"a viewer goes":     {space(v, o, e), []spaces.Role{o, e}},
		"nobody else is in": {space(o), nil},
	} {
		left, ok := c.s.Without("0")
		var got []spaces.Role
		for _, m := range left.Members {
			got = append(got, m.Role)
		}
		if ok != (c.want != nil) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, %v, want %v", name, got, ok, c.want)
		}
	}
	s := space(o, v)
	if s.Without("0"); len(s.Members) != 2 || s.Members[1].Role != v {
		t.Errorf("the space it was called on changed: %+v", s)
	}
}

// failing is a store whose friendships can't be read.
type failing struct{ *spacestest.Fake }

var errStorage = errors.New("disk on fire")

func (failing) GetFriendship(context.Context, string, string) (social.Friendship, error) {
	return social.Friendship{}, errStorage
}

func TestStorageFails(t *testing.T) {
	w := newWorld(t)
	s := spaces.NewService(failing{w.repo}, time.Now, func() string { return "s1" })
	_, err := s.Create(ctx, "ana", spaces.Space{Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "bo", Role: spaces.Viewer}}})
	is(t, "create", err, errStorage)
}

func TestCodes(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range spaces.Errors {
		if e.Code == "" || seen[e.Code] {
			t.Errorf("code %q: empty or used twice", e.Code)
		}
		seen[e.Code] = true
	}
}
