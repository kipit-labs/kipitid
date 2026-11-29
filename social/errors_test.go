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

// Coded errors are invalid input the apps can tell apart and translate.
func TestCodedErrors(t *testing.T) {
	for _, e := range []*social.Error{social.ErrSelfFriend, social.ErrCommentEmpty, social.ErrCommentTooLong, social.ErrBody} {
		if !errors.Is(e, social.ErrInvalid) || !slices.Contains(social.Codes, e.Code) || e.Error() != "invalid input: "+e.Msg {
			t.Errorf("%s: kind, code list or message wrong: %v", e.Code, e)
		}
	}
	if social.ErrCommentTooLong.Params["max"] != social.MaxComment {
		t.Errorf("too long params = %v", social.ErrCommentTooLong.Params)
	}
}

var errDown = errors.New("database down")

// broken fails the one storage call named by fail.
type broken struct {
	*socialtest.Fake
	fail string
}

func (b broken) err(name string) error {
	if b.fail == name {
		return errDown
	}
	return nil
}

func (b broken) GetPerson(ctx context.Context, id string) (social.Person, social.Visibility, error) {
	if err := b.err("GetPerson"); err != nil {
		return social.Person{}, "", err
	}
	return b.Fake.GetPerson(ctx, id)
}

func (b broken) GetFriendship(ctx context.Context, x, y string) (social.Friendship, error) {
	if err := b.err("GetFriendship"); err != nil {
		return social.Friendship{}, err
	}
	return b.Fake.GetFriendship(ctx, x, y)
}

func (b broken) CreateFriendship(ctx context.Context, f social.Friendship) error {
	if err := b.err("CreateFriendship"); err != nil {
		return err
	}
	return b.Fake.CreateFriendship(ctx, f)
}

func (b broken) AcceptFriendship(ctx context.Context, x, y string, at time.Time) error {
	if err := b.err("AcceptFriendship"); err != nil {
		return err
	}
	return b.Fake.AcceptFriendship(ctx, x, y, at)
}

func (b broken) ListConnections(ctx context.Context, id string) ([]social.Connection, error) {
	if err := b.err("ListConnections"); err != nil {
		return nil, err
	}
	return b.Fake.ListConnections(ctx, id)
}

// A storage failure comes back as it is, never as a rule's answer.
func TestStorageFailures(t *testing.T) {
	ctx := context.Background()
	f := socialtest.NewFake()
	ana, bo, cy := f.AddPerson("Ana", social.VisibilityFriends), f.AddPerson("Bo", social.VisibilityFriends), f.AddPerson("Cy", social.VisibilityFriends)
	if _, err := social.NewService(f, time.Now).AddFriend(ctx, cy, ana); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		fail string
		call func(*social.Service) error
	}{
		{"GetFriendship", func(s *social.Service) error { _, err := s.Relation(ctx, ana, bo); return err }},
		{"GetFriendship", func(s *social.Service) error { _, err := s.Profile(ctx, ana, bo); return err }},
		{"GetFriendship", func(s *social.Service) error { _, err := s.CanView(ctx, ana, bo); return err }},
		{"GetFriendship", func(s *social.Service) error { _, err := s.AddFriend(ctx, ana, bo); return err }},
		{"GetPerson", func(s *social.Service) error { _, err := s.Profile(ctx, ana, bo); return err }},
		{"GetPerson", func(s *social.Service) error { _, err := s.CanViewItem(ctx, ana, social.Item{OwnerID: bo}); return err }},
		{"CreateFriendship", func(s *social.Service) error { _, err := s.AddFriend(ctx, ana, bo); return err }},
		{"AcceptFriendship", func(s *social.Service) error { _, err := s.AddFriend(ctx, ana, cy); return err }},
		{"ListConnections", func(s *social.Service) error { _, err := s.Connections(ctx, ana); return err }},
	}
	for _, c := range cases {
		if err := c.call(social.NewService(broken{f, c.fail}, time.Now)); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", c.fail, err)
		}
	}
	in := social.NewInteractions(social.NewService(broken{f, "GetPerson"}, time.Now), f)
	if _, err := in.Comments(ctx, ana, social.Item{OwnerID: ana}); !errors.Is(err, errDown) {
		t.Errorf("interactions over a failing store: %v", err)
	}
}
