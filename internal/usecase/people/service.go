// Package people holds what kipitid shares with the apps: their writes as one of their users (friendships, the
// import of their friendships), the event log they copy it all from, and the pokes telling them to.
package people

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

// Repos is the storage the service runs on.
type Repos interface {
	social.Repo
	GetUser(ctx context.Context, id string) (domain.User, error)
	domain.EventRepository
	// ImportedUsers are the users whose friendships the app clientID imported already; MarkImported records more.
	ImportedUsers(ctx context.Context, clientID string) (map[string]bool, error)
	MarkImported(ctx context.Context, clientID string, ids []string) error
	// Atomic runs fn in one transaction, in which fn calls only the social.Repo methods and the two above.
	Atomic(ctx context.Context, fn func(context.Context) error) error
}

const (
	// Retention is how long events are kept: an app away longer takes a snapshot.
	Retention = 30 * 24 * time.Hour
	// PageSize is how many events a changes request returns at most.
	PageSize = 500
	// PokeTimeout is how long an app has to take a poke. None is retried: the app pulls every 5 minutes anyway.
	PokeTimeout = 5 * time.Second
	// PruneEvery is how often Run prunes the log of the events past Retention.
	PruneEvery = time.Hour
	// MaxImport is how many friendships an import takes at most: an app with more sends them in parts.
	MaxImport = 5000
)

var (
	ErrCursorGone     = domain.Coded(domain.ErrGone, "cursor_gone", "kipitid no longer has the events after this cursor: take a snapshot")
	ErrUnknownUser    = domain.Coded(domain.ErrNotFound, "unknown_user", "no such user")
	ErrUserBanned     = domain.Coded(domain.ErrForbidden, "user_banned", "this user is banned")
	ErrImportTooLarge = domain.Coded(domain.ErrInvalid, "import_too_large",
		"an import takes 5000 friendships at most: send them in parts")
)

// Options are what the service needs besides storage.
type Options struct {
	// Clients are the apps; the ones with a poke URL are poked after each change. Read again each time Run wakes up,
	// so an app connected or deleted while kipitid runs is followed.
	Clients func(context.Context) ([]domain.OIDCClient, error)
	Poker   domain.Poker
	// PokeTimeout and PruneEvery replace the defaults, for tests.
	PokeTimeout time.Duration
	PruneEvery  time.Duration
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
	if opts.PruneEvery == 0 {
		opts.PruneEvery = PruneEvery
	}
	return &Service{repos: repos, social: social.NewService(repos, opts.Now), opts: opts, kick: make(chan struct{}, 1)}
}

// acting checks that the user an app acts as exists and isn't banned.
func (s *Service) acting(ctx context.Context, subject string) error {
	u, err := s.repos.GetUser(ctx, subject)
	switch {
	case domain.IsKind(err, domain.ErrNotFound):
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

// Import merges the app clientID's friendships into kipitid's, all or none, and says how many it changed: accepted
// wins over pending, and a pair pending both ways is accepted. Pairs with someone kipitid doesn't know (yet), or
// banned, are skipped, and so are pairs both of whose users the app imported already: kipitid holds those since, and
// the app's copy may be stale (a retried first sync, a lost cursor). Pairs with linked, the user the app just linked
// to an account of its own, merge though: those friendships are new to kipitid. done are the users whose
// friendships this completes, recorded in the same transaction. Another app's first import still merges its pairs:
// one removed in an app can come back from another app's copy. More than MaxImport friendships is ErrImportTooLarge.
func (s *Service) Import(ctx context.Context, clientID string, fs []social.Friendship, done []string, linked string) (int, error) {
	if len(fs) > MaxImport {
		return 0, ErrImportTooLarge
	}
	ok := map[string]bool{}
	may := func(id string) (bool, error) {
		if _, seen := ok[id]; !seen {
			err := s.acting(ctx, id)
			if err != nil && !errors.Is(err, ErrUnknownUser) && !errors.Is(err, ErrUserBanned) {
				return false, err
			}
			ok[id] = err == nil
		}
		return ok[id], nil
	}
	var merge []social.Friendship
	for _, f := range fs {
		if f.RequesterID == f.AddresseeID {
			continue
		}
		both := true
		for _, id := range []string{f.RequesterID, f.AddresseeID} {
			yes, err := may(id)
			if err != nil {
				return 0, err
			}
			both = both && yes
		}
		if both {
			merge = append(merge, f)
		}
	}
	var mark []string
	for _, id := range done {
		yes, err := may(id)
		if err != nil {
			return 0, err
		}
		if yes {
			mark = append(mark, id)
		}
	}
	merged := 0
	err := s.repos.Atomic(ctx, func(ctx context.Context) error {
		imported, err := s.repos.ImportedUsers(ctx, clientID)
		if err != nil {
			return err
		}
		for _, f := range merge {
			if imported[f.RequesterID] && imported[f.AddresseeID] && linked != f.RequesterID && linked != f.AddresseeID {
				continue
			}
			changed, err := s.merge(ctx, f)
			if err != nil {
				return err
			}
			if changed {
				merged++
			}
		}
		return s.repos.MarkImported(ctx, clientID, mark)
	})
	if err != nil {
		return 0, err
	}
	return merged, nil
}

// merge writes f, both of whose people may act, over the friendship kipitid has.
func (s *Service) merge(ctx context.Context, f social.Friendship) (bool, error) {
	now := s.opts.Now().UTC()
	have, err := s.repos.GetFriendship(ctx, f.RequesterID, f.AddresseeID)
	switch {
	case domain.IsKind(err, domain.ErrNotFound):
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

// Changes are the events after the cursor that app clientID may be told; it writes nothing (Run prunes the log). A
// cursor naming no event kipitid keeps is ErrCursorGone, whether pruned or never kept (kipitid restored from a backup,
// or a cursor made up): that app takes a snapshot, and only it. An app can't start a new epoch, or any app could make
// every app snapshot again and again: the operator does, after a restore (kipitid epoch new).
func (s *Service) Changes(ctx context.Context, clientID string, after int64) (domain.Changes, error) {
	c, err := s.client(ctx, clientID)
	if err != nil {
		return domain.Changes{}, err
	}
	ch, err := s.repos.Changes(ctx, after, PageSize)
	if errors.Is(err, domain.ErrGone) {
		return domain.Changes{}, ErrCursorGone
	} else if err != nil {
		return domain.Changes{}, err
	}
	// Read after the events: someone who loses access meanwhile is left out.
	in, err := s.access(ctx, c)
	if err != nil {
		return domain.Changes{}, err
	}
	ch.Epoch = in.epoch(ch.Epoch)
	ch.Events = slices.DeleteFunc(ch.Events, func(e domain.Event) bool { return !in.event(e) })
	return ch, nil
}

// Snapshot is everyone who may sign in to app clientID, and the friendships between them.
func (s *Service) Snapshot(ctx context.Context, clientID string) (domain.Snapshot, error) {
	c, err := s.client(ctx, clientID)
	if err != nil {
		return domain.Snapshot{}, err
	}
	snap, err := s.repos.Snapshot(ctx)
	if err != nil {
		return domain.Snapshot{}, err
	}
	in, err := s.access(ctx, c)
	if err != nil {
		return domain.Snapshot{}, err
	}
	snap.Epoch = in.epoch(snap.Epoch)
	snap.Users = slices.DeleteFunc(snap.Users, func(u domain.User) bool { return !in.has(u.ID) })
	snap.Friendships = slices.DeleteFunc(snap.Friendships, func(f domain.Friendship) bool { return !in.has(f.RequesterID, f.AddresseeID) })
	return snap, nil
}
