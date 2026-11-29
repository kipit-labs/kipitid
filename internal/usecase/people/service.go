// Package people holds what kipitid shares with the apps: their writes as one of their users (friendships, the
// profile, the import of their friendships), the event log they copy it all from, and the pokes telling them to.
package people

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/social"
)

// Repos is the storage the service runs on.
type Repos interface {
	social.Repo
	GetUser(ctx context.Context, id string) (domain.User, error)
	UpdateProfile(ctx context.Context, u domain.User) error
	domain.EventRepository
}

const (
	// Retention is how long events are kept: an app away longer takes a snapshot.
	Retention = 30 * 24 * time.Hour
	// PageSize is how many events a changes request returns at most.
	PageSize = 500
	// PokeTimeout is how long an app has to take a poke. None is retried: the app pulls every 5 minutes anyway.
	PokeTimeout = 5 * time.Second
)

var (
	ErrCursorGone  = domain.Coded(domain.ErrGone, "cursor_gone", "kipitid no longer has the events after this cursor: take a snapshot")
	ErrUnknownUser = domain.Coded(domain.ErrNotFound, "unknown_user", "no such user")
	ErrUserBanned  = domain.Coded(domain.ErrForbidden, "user_banned", "this user is banned")
)

// Options are what the service needs besides storage.
type Options struct {
	// Clients are the apps; the ones with a poke URL are poked after each change.
	Clients []domain.OIDCClient
	Poker   domain.Poker
	// PokeTimeout replaces the default PokeTimeout, for tests.
	PokeTimeout time.Duration
	Now         func() time.Time
	Log         *slog.Logger
}

type Service struct {
	repos  Repos
	social *social.Service
	opts   Options
	// kick wakes the poker up to look for new events; one pending wake-up is as good as many.
	kick chan struct{}
}

func NewService(repos Repos, opts Options) *Service {
	if opts.PokeTimeout == 0 {
		opts.PokeTimeout = PokeTimeout
	}
	return &Service{repos: repos, social: social.NewService(repos, opts.Now), opts: opts, kick: make(chan struct{}, 1)}
}

// acting checks that the user an app acts as exists and isn't banned.
func (s *Service) acting(ctx context.Context, subject string) error {
	u, err := s.repos.GetUser(ctx, subject)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return ErrUnknownUser
	case err != nil:
		return err
	case u.BannedAt != nil:
		return ErrUserBanned
	}
	return nil
}

// AddFriend sends from's friend request to to, or accepts the one to sent.
func (s *Service) AddFriend(ctx context.Context, from, to string) (social.Relation, error) {
	if err := s.acting(ctx, from); err != nil {
		return "", err
	}
	return s.social.AddFriend(ctx, from, to)
}

// AcceptFriend accepts the request to sent from; ErrNotFound without one.
func (s *Service) AcceptFriend(ctx context.Context, from, to string) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	rel, err := s.social.Relation(ctx, from, to)
	if err == nil && rel != social.RelationIncoming {
		err = domain.ErrNotFound
	}
	if err == nil {
		_, err = s.social.AddFriend(ctx, from, to)
	}
	return err
}

// RemoveFriend unfriends, cancels from's request or declines to's.
func (s *Service) RemoveFriend(ctx context.Context, from, to string) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.social.RemoveFriend(ctx, from, to)
}

// UpdateProfile changes subject's profile by the account page's rules.
func (s *Service) UpdateProfile(ctx context.Context, subject string, p auth.Profile) (domain.User, error) {
	u, err := s.repos.GetUser(ctx, subject)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, ErrUnknownUser
	}
	if err != nil {
		return domain.User{}, err
	}
	if u, err = p.Apply(u); err != nil {
		return domain.User{}, err
	}
	return u, s.repos.UpdateProfile(ctx, u)
}

// Import merges an app's friendships into kipitid's, and says how many it changed: accepted wins over pending, and a
// pair pending both ways is accepted. Pairs with someone kipitid doesn't know (yet) are skipped.
func (s *Service) Import(ctx context.Context, fs []social.Friendship) (int, error) {
	merged := 0
	for _, f := range fs {
		changed, err := s.merge(ctx, f)
		if err != nil {
			return merged, err
		}
		if changed {
			merged++
		}
	}
	return merged, nil
}

func (s *Service) merge(ctx context.Context, f social.Friendship) (bool, error) {
	if f.RequesterID == f.AddresseeID {
		return false, nil
	}
	for _, id := range []string{f.RequesterID, f.AddresseeID} {
		if _, _, err := s.repos.GetPerson(ctx, id); errors.Is(err, domain.ErrNotFound) {
			return false, nil
		} else if err != nil {
			return false, err
		}
	}
	now := s.opts.Now().UTC()
	have, err := s.repos.GetFriendship(ctx, f.RequesterID, f.AddresseeID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		if err := s.repos.CreateFriendship(ctx, social.Friendship{RequesterID: f.RequesterID, AddresseeID: f.AddresseeID, CreatedAt: now}); err != nil {
			return false, err
		}
		if f.Accepted {
			return true, s.repos.AcceptFriendship(ctx, f.RequesterID, f.AddresseeID, now)
		}
		return true, nil
	case err != nil:
		return false, err
	case have.Accepted, have.RequesterID == f.RequesterID && !f.Accepted:
		return false, nil
	}
	return true, s.repos.AcceptFriendship(ctx, have.RequesterID, have.AddresseeID, now)
}

// Changes are the events after the cursor, pruning those past Retention first. A cursor naming no event kipitid
// keeps is ErrCursorGone; one naming an event kipitid never kept means its log went back (a restored backup): a new
// epoch tells every app to take a snapshot.
func (s *Service) Changes(ctx context.Context, after int64) (domain.Changes, error) {
	if err := s.repos.PruneEvents(ctx, s.opts.Now().Add(-Retention)); err != nil {
		return domain.Changes{}, err
	}
	ch, err := s.repos.Changes(ctx, after, PageSize)
	switch {
	case errors.Is(err, domain.ErrCursorUnknown):
		s.opts.Log.Warn("an app's sync cursor names an event kipitid never kept: restored from a backup? starting a new epoch", "cursor", after)
		if err := s.repos.NewEpoch(ctx); err != nil {
			return domain.Changes{}, err
		}
		s.Kick()
		return domain.Changes{}, ErrCursorGone
	case errors.Is(err, domain.ErrCursorPruned):
		return domain.Changes{}, ErrCursorGone
	}
	return ch, err
}

func (s *Service) Snapshot(ctx context.Context) (domain.Snapshot, error) {
	return s.repos.Snapshot(ctx)
}
