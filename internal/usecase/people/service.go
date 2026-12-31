// Package people holds what kipitid shares with the apps: their writes as one of their users (friendships, blocks and spaces,
// the import of theirs), the event log they copy it all from, and the pokes telling them to.
package people

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// Repos is the storage the service runs on.
type Repos interface {
	social.Repo
	spaces.Repo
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
	// MaxImport is how many friendships and blocks an import takes at most: an app with more sends them in parts.
	MaxImport = 5000
)

var (
	ErrCursorGone     = domain.Coded(domain.ErrGone, "cursor_gone", "kipitid no longer has the events after this cursor: take a snapshot")
	ErrUnknownUser    = domain.Coded(domain.ErrNotFound, "unknown_user", "no such user")
	ErrUserBanned     = domain.Coded(domain.ErrForbidden, "user_banned", "this user is banned")
	ErrImportTooLarge = domain.Coded(domain.ErrInvalid, "import_too_large",
		"an import takes 5000 friendships and blocks at most: send them in parts")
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
	spaces *spaces.Service
	opts   Options
	// kick wakes the poker up to look for new events; one pending wake-up is as good as many.
	kick chan struct{}
	// unaware are the apps that last pulled without knowing blocks.
	mu      sync.Mutex
	unaware map[string]bool
}

func NewService(repos Repos, opts Options) *Service {
	if opts.PokeTimeout == 0 {
		opts.PokeTimeout = PokeTimeout
	}
	if opts.PruneEvery == 0 {
		opts.PruneEvery = PruneEvery
	}
	return &Service{repos: repos, social: social.NewService(repos, opts.Now),
		spaces: spaces.NewService(repos, opts.Now, ids.New), opts: opts, kick: make(chan struct{}, 1),
		unaware: map[string]bool{}}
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

// Import merges the app clientID's friendships and blocks into kipitid's, all or none, and says how many it changed:
// accepted wins over pending, and a pair pending both ways is accepted. Pairs with someone kipitid doesn't know (yet), or
// banned, are skipped, and so are pairs both of whose users the app imported already: kipitid holds those since, and
// the app's copy may be stale (a retried first sync, a lost cursor). Pairs with linked, the user the app just linked
// to an account of its own, merge though: those friendships are new to kipitid. done are the users whose
// friendships this completes, recorded in the same transaction. Another app's first import still merges its pairs:
// one removed in an app can come back from another app's copy. More than MaxImport friendships and blocks is
// ErrImportTooLarge.
//
// The blocks add to kipitid's and win over any friendship: a pair with a block isn't merged. They are added even for
// users imported already, or banned: a stale block is one its owner can lift, a lost one goes unnoticed.
func (s *Service) Import(ctx context.Context, clientID string, fs []social.Friendship, bs []social.Block, done []string, linked string) (int, error) {
	if len(fs)+len(bs) > MaxImport {
		return 0, ErrImportTooLarge
	}
	refused := map[string]error{} // why each may not act, nil when they may
	may := func(id string) (bool, error) {
		if _, seen := refused[id]; !seen {
			err := s.acting(ctx, id)
			if err != nil && !errors.Is(err, ErrUnknownUser) && !errors.Is(err, ErrUserBanned) {
				return false, err
			}
			refused[id] = err
		}
		return refused[id] == nil, nil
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
	var blocks []social.Block
	for _, b := range bs {
		known := b.BlockerID != b.BlockedID
		for _, id := range []string{b.BlockerID, b.BlockedID} {
			if _, err := may(id); err != nil {
				return 0, err
			}
			known = known && !errors.Is(refused[id], ErrUnknownUser)
		}
		if known {
			blocks = append(blocks, b)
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
		count := func(changed bool, err error) error {
			if changed {
				merged++
			}
			return err
		}
		for _, b := range blocks { // first: they win over the friendships
			if err := count(s.importBlock(ctx, b)); err != nil {
				return err
			}
		}
		for _, f := range merge {
			if imported[f.RequesterID] && imported[f.AddresseeID] && linked != f.RequesterID && linked != f.AddresseeID {
				continue
			}
			if err := count(s.merge(ctx, f)); err != nil {
				return err
			}
		}
		return s.repos.MarkImported(ctx, clientID, mark)
	})
	if err != nil {
		return 0, err
	}
	return merged, nil
}

// merge writes f, both of whose people may act, over the friendship kipitid has; nothing when either blocked the other.
func (s *Service) merge(ctx context.Context, f social.Friendship) (bool, error) {
	if blocked, err := s.social.Blocked(ctx, f.RequesterID, f.AddresseeID); blocked || err != nil {
		return false, err
	}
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
// every app snapshot again and again: the operator does, after a restore (kipitid epoch new). knows is what the app says
// it knows: it gets that, in an epoch of its own.
func (s *Service) Changes(ctx context.Context, clientID string, after int64, knows Aware) (domain.Changes, error) {
	c, err := s.client(ctx, clientID)
	if err != nil {
		return domain.Changes{}, err
	}
	s.saw(c, knows.Blocks)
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
	ch.Epoch = in.epoch(ch.Epoch, knows)
	ch.Events = slices.DeleteFunc(ch.Events, func(e domain.Event) bool { return !in.event(e) || e.SpaceID != "" && !knows.Spaces })
	for i, e := range ch.Events {
		if e.Space != nil {
			sp := in.space(*e.Space)
			ch.Events[i].Space = &sp
		}
	}
	if !knows.Blocks {
		ch.Events, err = s.withoutBlocks(ctx, ch.Events)
	}
	return ch, err
}

// Snapshot is everyone who may sign in to app clientID, the friendships and blocks between them, and the spaces they are
// in; knows as for Changes.
func (s *Service) Snapshot(ctx context.Context, clientID string, knows Aware) (domain.Snapshot, error) {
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
	snap.Epoch = in.epoch(snap.Epoch, knows)
	snap.Users = slices.DeleteFunc(snap.Users, func(u domain.User) bool { return !in.has(u.ID) })
	snap.Friendships = slices.DeleteFunc(snap.Friendships, func(f domain.Friendship) bool { return !in.has(f.RequesterID, f.AddresseeID) })
	snap.Blocks = slices.DeleteFunc(snap.Blocks, func(b social.Block) bool { return !in.has(b.BlockerID, b.BlockedID) })
	if !knows.Blocks {
		hideBlocks(&snap)
	}
	if !knows.Spaces {
		snap.Spaces, snap.DeletedSpaces = nil, nil
	}
	for i, sp := range snap.Spaces {
		snap.Spaces[i] = in.space(sp)
	}
	return snap, nil
}
