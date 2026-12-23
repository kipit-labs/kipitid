package socialtest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/social"
)

func runBlocks(t *testing.T, newRepo func(t *testing.T) Fixture) {
	ctx := context.Background()
	fx := newRepo(t)
	repo := fx.Repo
	ana, bo, cy := fx.NewPerson("Ana", social.VisibilityPublic), fx.NewPerson("Bo", social.VisibilityPublic), fx.NewPerson("Cy", social.VisibilityPublic)
	between := func(a, b string, wantA, wantB bool) {
		t.Helper()
		if ab, ba, err := repo.BlocksBetween(ctx, a, b); err != nil || ab != wantA || ba != wantB {
			t.Errorf("BlocksBetween = %v, %v, %v; want %v, %v", ab, ba, err, wantA, wantB)
		}
	}
	connections := func(of string, want ...string) {
		t.Helper()
		cs, err := repo.ListConnections(ctx, of)
		var got []string
		for _, c := range cs {
			got = append(got, c.Person.ID)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("connections = %v, %v; want %v", got, err, want)
		}
	}
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}

	between(ana, bo, false, false)
	if err := repo.DeleteBlock(ctx, ana, bo); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("DeleteBlock without one = %v, want ErrNotFound", err)
	}
	// Friends, whoever asked: the block ends it, and leaves the other friendships.
	must(repo.CreateFriendship(ctx, social.Friendship{RequesterID: bo, AddresseeID: ana, CreatedAt: at(8)}), repo.AcceptFriendship(ctx, bo, ana, at(9)),
		repo.CreateFriendship(ctx, social.Friendship{RequesterID: cy, AddresseeID: ana, CreatedAt: at(8)}))
	must(repo.CreateBlock(ctx, social.Block{BlockerID: ana, BlockedID: bo, CreatedAt: at(10)}))
	must(repo.CreateBlock(ctx, social.Block{BlockerID: ana, BlockedID: bo, CreatedAt: at(12)})) // again: the first stays
	between(ana, bo, true, false)
	between(bo, ana, false, true)
	between(ana, cy, false, false)
	connections(ana, cy)
	connections(bo)

	must(repo.CreateBlock(ctx, social.Block{BlockerID: ana, BlockedID: cy, CreatedAt: at(11)}))
	list, err := repo.ListBlocks(ctx, ana)
	if err != nil || len(list) != 2 || !samePerson(list[0], cy, "Cy", true) || !samePerson(list[1], bo, "Bo", true) {
		t.Errorf("ListBlocks = %+v, %v; want Cy then Bo", list, err)
	}
	if list, err := repo.ListBlocks(ctx, bo); err != nil || len(list) != 0 {
		t.Errorf("the blocked person's own list = %+v, %v", list, err)
	}

	// Bo asks again: only Bo sees the request, and unblocking doesn't bring it back.
	must(repo.CreateFriendship(ctx, social.Friendship{RequesterID: bo, AddresseeID: ana, CreatedAt: at(13)}))
	connections(bo, ana)
	connections(ana)

	must(repo.DeleteBlock(ctx, ana, bo))
	between(ana, bo, false, false)
	between(ana, cy, true, false)
	connections(ana)
	connections(bo)

	// Both ways: lifting one leaves the other.
	must(repo.CreateBlock(ctx, social.Block{BlockerID: ana, BlockedID: bo, CreatedAt: at(14)}), repo.CreateBlock(ctx, social.Block{BlockerID: bo, BlockedID: ana, CreatedAt: at(15)}))
	between(ana, bo, true, true)
	must(repo.DeleteBlock(ctx, ana, bo))
	between(ana, bo, false, true)
}

// runBlockedInteractions checks who sees the kudos and comments of whom: three people on one item, and its owner.
func runBlockedInteractions(t *testing.T, fx InteractionFixture) {
	ctx := context.Background()
	owner, ana, bo, cy := fx.NewPerson("Olga", social.VisibilityPublic), fx.NewPerson("Ana", social.VisibilityPublic),
		fx.NewPerson("Bo", social.VisibilityPublic), fx.NewPerson("Cy", social.VisibilityPublic)
	item := fx.NewItem(owner)
	for i, who := range []string{ana, bo, cy} {
		_, err := fx.Repo.CreateComment(ctx, social.Comment{ItemID: item, Author: social.Person{ID: who}, Body: "Hi", CreatedAt: at(8 + i)})
		if err := errors.Join(err, fx.Repo.AddKudos(ctx, item, who, at(8))); err != nil {
			t.Fatal(err)
		}
	}
	sees := func(when, viewer string, want ...string) {
		t.Helper()
		cs, err := fx.Repo.ListComments(ctx, viewer, item)
		var got []string
		for _, c := range cs {
			got = append(got, c.Author.ID)
		}
		counts, err2 := fx.Repo.InteractionCounts(ctx, viewer, []string{item})
		wantCounts := social.Counts{Kudos: len(want), Comments: len(want), Kudoed: slices.Contains(want, viewer)}
		if errors.Join(err, err2) != nil || !slices.Equal(got, want) || counts[item] != wantCounts {
			t.Errorf("%s: %q sees comments of %v, counts %+v (%v); want %v", when, viewer, got, counts[item], errors.Join(err, err2), want)
		}
	}
	sees("no block", ana, ana, bo, cy)
	if fx.Block == nil {
		t.Fatal("InteractionFixture needs Block")
	}
	if err := fx.Block(ana, bo); err != nil {
		t.Fatal(err)
	}
	sees("ana blocked bo", ana, ana, cy)
	sees("ana blocked bo", bo, bo, cy)
	sees("ana blocked bo", cy, ana, bo, cy)
	sees("ana blocked bo", "", ana, bo, cy)
	if err := fx.Block(owner, cy); err != nil {
		t.Fatal(err)
	}
	sees("the owner blocked cy", owner, ana, bo)
	sees("the owner blocked cy", ana, ana)
	sees("the owner blocked cy", "", ana, bo)
	sees("the owner blocked cy", cy, ana, bo, cy)
}

// BlockedRead is one read an app makes of other people: a route, a notification, an MCP tool.
type BlockedRead struct {
	Name string
	// Read is what viewer gets about other, or in a list other is in, as text: the status and the body, say. Leave out
	// what changes from one call to the next.
	Read func(viewer, other string) string
	// Names is a read where who blocked still finds the other's name, as on their profile, which offers to unblock.
	Names bool
}

// BlockedFixture is an app with nobody in it, and its reads of other people.
type BlockedFixture struct {
	// NewPerson adds an account and one of everything a person can show others in the app (an item, a comment on
	// someone else's), and returns its id. A private one leaves nothing on others' items.
	NewPerson func(name string, v social.Visibility) string
	// Befriend makes a and b friends; Block has blocker block blocked, as the app's own route does.
	Befriend func(a, b string)
	Block    func(blocker, blocked string)
	Reads    []BlockedRead
}

// RunBlocked checks that an app's reads respect blocks. Of someone they blocked, a person finds neither the id nor the
// name, but where Names says so. Of someone who blocked them, a person gets the very answer they get of someone
// private who isn't their friend, so nothing tells them. Each read must show a friend first: one that doesn't proves
// nothing.
func RunBlocked(t *testing.T, newApp func(t *testing.T) BlockedFixture) {
	for i, name := range readNames(newApp(t)) {
		t.Run(name, func(t *testing.T) {
			fx := newApp(t)
			read := fx.Reads[i]
			// One name for both, so their answers compare; no other text of an app's has it.
			blocker, blocked := fx.NewPerson("Zebulon", social.VisibilityPublic), fx.NewPerson("Yolanda", social.VisibilityPublic)
			private := fx.NewPerson("Zebulon", social.VisibilityPrivate)
			fx.Befriend(blocker, blocked)
			shows := func(text, id, name string) bool { return strings.Contains(text, id) || strings.Contains(text, name) }
			if got := read.Read(blocked, blocker); !shows(got, blocker, "Zebulon") {
				t.Fatalf("shows nothing of a friend, so it proves nothing: %s", got)
			}
			fx.Block(blocker, blocked)
			if got := read.Read(blocker, blocked); !read.Names && shows(got, blocked, "Yolanda") {
				t.Errorf("who blocked still finds them: %s", got)
			}
			got := strings.ReplaceAll(read.Read(blocked, blocker), blocker, "ID")
			want := strings.ReplaceAll(read.Read(blocked, private), private, "ID")
			if got != want {
				t.Errorf("tells the person blocked:\n%s\nof someone private:\n%s", got, want)
			}
		})
	}
}

func readNames(fx BlockedFixture) []string {
	out := make([]string, len(fx.Reads))
	for i, r := range fx.Reads {
		out[i] = r.Name
	}
	return out
}
