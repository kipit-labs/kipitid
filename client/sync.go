package client

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kipit-labs/kipitid/social"
)

const (
	// PokePath is where an app serves Poke (POST): its client's poke URL at kipitid.
	PokePath = "/api/kipitid/poke"
	// PullInterval is how often Run pulls without a poke, so a lost poke only delays.
	PullInterval = 5 * time.Minute
	// PokeEvery is how often pokes make Run pull at most: anyone may poke, a flood costs a pull a second.
	PokeEvery = time.Second
	// maxSnapshots bounds the snapshots of one Sync: kipitid starting epochs over and over is an error, not a loop.
	maxSnapshots = 3
)

// Cursor is how far the app's copy of kipitid's people goes: an epoch of kipitid's log, and the last change in it.
// The zero Cursor is no copy yet.
type Cursor struct {
	Epoch string
	Seq   int64
}

// People is the app's copy of kipitid's people, which Sync keeps. The app's friendships are written through its
// social.Repo, by its own user ids (UserID).
type People interface {
	// UpsertUser makes or updates the app's user of u.Subject, signed in there yet or not, so friendships have
	// someone to point to. It keeps u.Banned: a ban comes with it (on user.banned, then RevokeSessions), and so does
	// its lifting (user.upserted); the app refuses a banned user's sessions.
	UpsertUser(ctx context.Context, u User) error
	// DeleteUser deletes the user of subject and their data, as the app's own account deletion does; nil when the
	// app has no such user.
	DeleteUser(ctx context.Context, subject string) error
	// RevokeSessions ends the app's sessions of subject's made before before. With a sid, only those signed in
	// from that kipitid session (Identity.SID), and those that recorded none; with "", all of them.
	RevokeSessions(ctx context.Context, subject, sid string, before time.Time) error
	// UserID is the app's id of subject's user, the one its social.Repo takes; social.ErrNotFound when it has none.
	UserID(ctx context.Context, subject string) (string, error)
	// Subject is the reverse of UserID: the subject of the app's user userID; social.ErrNotFound when it has none
	// (a user of the app's own, not linked yet).
	Subject(ctx context.Context, userID string) (string, error)
	// Subjects lists the subject of every user the app has from kipitid, for a snapshot to delete those kipitid
	// names deleted.
	Subjects(ctx context.Context) ([]string, error)
	// Cursor and SetCursor keep the app's Cursor, in its own storage.
	Cursor(ctx context.Context) (Cursor, error)
	SetCursor(ctx context.Context, c Cursor) error
}

// Puller keeps an app's copy of kipitid's people, friendships and blocks: Sync pulls the changes since the app's cursor,
// Run does it at start, on each poke and every PullInterval.
type Puller struct {
	c      *Client
	people People
	repo   social.Repo
	kick   chan struct{}
	// Log gets what the app should know of, though no error: a snapshot lacking a user it never deleted.
	// slog.Default() unless set before Run.
	Log *slog.Logger
	// after is time.After, for tests.
	after func(time.Duration) <-chan time.Time
	// mu makes the syncs one at a time.
	mu sync.Mutex
	// theme is the last one pulled, nil before.
	theme atomic.Pointer[Theme]
	// spaces is the app's copy of them, nil in an app without (CopySpaces).
	spaces SpaceCopy
}

// Puller keeps people's copy, and the friendships in repo, the app's social.Repo. Connected, the sync is the only
// writer of repo's friendships and blocks: the app's buttons go through Friends. The profile is edited on kipitid's
// account page only, and comes through the sync like the rest.
func (c *Client) Puller(people People, repo social.Repo) *Puller {
	return &Puller{c: c, people: people, repo: repo, kick: make(chan struct{}, 1), Log: slog.Default(),
		after: time.After}
}

// Poke is the handler of PokePath: kipitid saying people changed. It answers at once and Run pulls; a poke carries
// nothing, so anyone may send one, and it costs one pull.
func (p *Puller) Poke(w http.ResponseWriter, _ *http.Request) {
	select {
	case p.kick <- struct{}{}:
	default:
	}
	w.WriteHeader(http.StatusAccepted)
}

// Run syncs at once, then on each poke and every PullInterval, until ctx ends: a poke less than PokeEvery after the
// last sync waits for the rest of it, and the pokes meanwhile add nothing. A failed sync goes to failed (the app's
// log) and is tried again on the next poke or tick.
func (p *Puller) Run(ctx context.Context, failed func(error)) {
	t := time.NewTicker(PullInterval)
	defer t.Stop()
	for {
		select { // this sync covers the pokes so far
		case <-p.kick:
		default:
		}
		last := p.c.now()
		if err := p.Sync(ctx); err != nil && ctx.Err() == nil {
			failed(err)
		}
		var wait <-chan time.Time
		for pull := false; !pull; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pull = true
			case <-wait:
				pull = true
			case <-p.kick:
				d := last.Add(PokeEvery).Sub(p.c.now())
				if pull = d <= 0; !pull && wait == nil {
					wait = p.after(d)
				}
			}
		}
	}
}

// Sync brings the app's copy up to date: a snapshot when it has none, when kipitid's epoch changed (it was restored)
// or when kipitid no longer has its cursor, then every change after the cursor, which is saved page by page. The
// first sync of all (no cursor saved yet) pushes the app's friendships and blocks between linked users first, which kipitid
// merges. ErrNotKipitid when the provider isn't kipitid. Then it gets the app's Theme.
func (p *Puller) Sync(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.syncPeople(ctx); err != nil {
		return err
	}
	p.pullTheme(ctx)
	return nil
}

func (p *Puller) syncPeople(ctx context.Context) error {
	cur, err := p.people.Cursor(ctx)
	if err != nil {
		return err
	}
	if cur == (Cursor{}) {
		if err := p.importAll(ctx); err != nil {
			return err
		}
	}
	for snapshots := 0; ; {
		if cur.Epoch == "" {
			if snapshots++; snapshots > maxSnapshots {
				return errors.New("kipitid's epoch keeps changing: try again later")
			}
			if cur, err = p.snapshot(ctx); err != nil {
				return err
			}
		}
		var ch Changes
		err := p.c.call(ctx, http.MethodGet, "/changes?after="+strconv.FormatInt(cur.Seq, 10)+"&"+p.know(), nil, &ch)
		var apiErr *APIError
		switch {
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusGone, err == nil && ch.Epoch != cur.Epoch:
			cur = Cursor{}
			continue
		case err != nil:
			return err
		}
		if ch.More && ch.Cursor <= cur.Seq {
			return fmt.Errorf("kipitid's changes after %d say more but don't move the cursor", cur.Seq)
		}
		for _, e := range ch.Events {
			if err := p.apply(ctx, e); err != nil {
				return err
			}
		}
		cur.Seq = ch.Cursor
		if err := p.people.SetCursor(ctx, cur); err != nil {
			return err
		}
		if !ch.More {
			return nil
		}
	}
}

func (p *Puller) apply(ctx context.Context, e Event) error {
	switch e.Kind {
	case EventUserUpserted:
		if e.User != nil {
			return p.people.UpsertUser(ctx, *e.User)
		}
	case EventUserDeleted:
		return p.people.DeleteUser(ctx, e.Subject)
	case EventUserBanned:
		if e.User != nil {
			if err := p.people.UpsertUser(ctx, *e.User); err != nil {
				return err
			}
		}
		return p.people.RevokeSessions(ctx, e.Subject, "", e.At)
	case EventSessionsRevoked:
		return p.people.RevokeSessions(ctx, e.Subject, e.SID, e.At)
	case EventFriendshipUpserted:
		if e.Friendship != nil {
			return p.upsertFriendship(ctx, *e.Friendship)
		}
	case EventFriendshipDeleted:
		a, b, err := p.pair(ctx, e.Subject, e.Other)
		if err == nil {
			err = p.repo.DeleteFriendship(ctx, a, b)
		}
		return ignoreNotFound(err)
	case EventBlockUpserted:
		if e.Block != nil {
			return p.upsertBlock(ctx, *e.Block)
		}
	case EventBlockDeleted:
		if e.Block != nil {
			return nil // blocked again since
		}
		blocker, blocked, err := p.pair(ctx, e.Subject, e.Other)
		if err == nil {
			err = p.repo.DeleteBlock(ctx, blocker, blocked)
		}
		return ignoreNotFound(err)
	case EventSpaceUpserted:
		if e.Space != nil && p.spaces != nil {
			return p.putSpace(ctx, *e.Space)
		}
	case EventSpaceDeleted:
		if p.spaces != nil {
			return p.spaces.UnlinkSpace(ctx, e.SpaceID)
		}
	}
	return nil // a kind this version doesn't know, or a row gone since: a later event says so
}

// pair is the app's ids of subjects a and b; social.ErrNotFound when it lacks one.
func (p *Puller) pair(ctx context.Context, a, b string) (string, string, error) {
	ia, err := p.people.UserID(ctx, a)
	if err != nil {
		return "", "", err
	}
	ib, err := p.people.UserID(ctx, b)
	return ia, ib, err
}

// upsertFriendship makes the app's friendship of the pair f, replacing one the other way round or accepted while f
// is pending. A friendship with someone the app doesn't have is skipped.
func (p *Puller) upsertFriendship(ctx context.Context, f Friendship) error {
	a, b, err := p.pair(ctx, f.Requester, f.Addressee)
	if err != nil {
		return ignoreNotFound(err)
	}
	have, err := p.repo.GetFriendship(ctx, a, b)
	switch {
	case errors.Is(err, social.ErrNotFound):
	case err != nil:
		return err
	case have.RequesterID == a && (have.Accepted == f.Accepted || f.Accepted):
		if have.Accepted == f.Accepted {
			return nil
		}
		return p.repo.AcceptFriendship(ctx, a, b, acceptedAt(f))
	default:
		if err := p.repo.DeleteFriendship(ctx, a, b); err != nil {
			return err
		}
	}
	if err := p.repo.CreateFriendship(ctx, social.Friendship{RequesterID: a, AddresseeID: b, CreatedAt: f.CreatedAt}); err != nil {
		return err
	}
	if f.Accepted {
		return p.repo.AcceptFriendship(ctx, a, b, acceptedAt(f))
	}
	return nil
}

func acceptedAt(f Friendship) time.Time {
	if f.AcceptedAt != nil {
		return *f.AcceptedAt
	}
	return f.CreatedAt
}

func ignoreNotFound(err error) error {
	if errors.Is(err, social.ErrNotFound) {
		return nil
	}
	return err
}
