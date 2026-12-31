package people

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Kick tells the poker something may have changed: it looks at the log and pokes the apps if it moved. It never
// blocks.
func (s *Service) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run prunes the log of the events past Retention at start and every PruneEvery, whether apps pull or not, until ctx
// ends. And it pokes every app with a poke URL at start (a restarted, maybe restored kipitid) and when it appears
// (connected while kipitid runs), then each time a Kick finds the log moved on. Each app has a queue of one: a poke
// says nothing but "pull", so one waiting is as good as many, and an app slow to answer delays only its own. A poke
// that fails is logged, never retried: the app pulls every 5 minutes.
func (s *Service) Run(ctx context.Context) {
	prune := time.NewTicker(s.opts.PruneEvery)
	defer prune.Stop()
	s.prune(ctx)
	pokers := map[string]poker{}
	last := int64(-1)
	for {
		added := s.follow(ctx, pokers)
		if seq, err := s.repos.LatestSeq(ctx); err != nil {
			s.opts.Log.Error("pokes: read the event log", "err", err)
		} else if seq != last {
			last, added = seq, slices.Collect(maps.Values(pokers))
		}
		for _, p := range added {
			p.poke()
		}
		for wait := true; wait; {
			select {
			case <-ctx.Done():
				return
			case <-prune.C:
				s.prune(ctx)
			case <-s.kick:
				wait = false
			}
		}
	}
}

// poker is the queue of one app's pokes, and how to stop its goroutine.
type poker struct {
	q    chan struct{}
	stop context.CancelFunc
}

func (p poker) poke() {
	select {
	case p.q <- struct{}{}:
	default:
	}
}

// follow adds to pokers the apps with a poke URL it lacks, returned to be poked once, and stops the gone ones. An
// app whose poke URL changed is a new one, and a restricted one when who may sign in to it did: the log doesn't move
// for that. When the apps can't be read, pokers stays as it is.
func (s *Service) follow(ctx context.Context, pokers map[string]poker) (added []poker) {
	if s.opts.Clients == nil {
		return nil
	}
	clients, err := s.opts.Clients(ctx)
	if err != nil {
		s.opts.Log.Error("pokes: read the apps", "err", err)
		return nil
	}
	seen := map[string]bool{}
	for _, c := range clients {
		if c.Poke == "" {
			continue
		}
		in, err := s.access(ctx, c)
		if err != nil {
			s.opts.Log.Error("pokes: read who may sign in", "client", c.ID, "err", err)
			return added
		}
		key := c.ID + " " + c.Poke + " " + in.epoch("", Aware{})
		seen[key] = true
		if _, ok := pokers[key]; ok {
			continue
		}
		pctx, stop := context.WithCancel(ctx)
		p := poker{q: make(chan struct{}, 1), stop: stop}
		pokers[key] = p
		go s.poking(pctx, c, p.q)
		added = append(added, p)
	}
	for key, p := range pokers {
		if !seen[key] {
			p.stop()
			delete(pokers, key)
		}
	}
	return added
}

func (s *Service) prune(ctx context.Context) {
	if err := s.repos.PruneEvents(ctx, s.opts.Now().Add(-Retention)); err != nil && ctx.Err() == nil {
		s.opts.Log.Error("prune the event log", "err", err)
	}
}

func (s *Service) poking(ctx context.Context, c domain.OIDCClient, q <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-q:
		}
		pctx, cancel := context.WithTimeout(ctx, s.opts.PokeTimeout)
		start := time.Now()
		if err := s.opts.Poker.Poke(pctx, c.Poke); err != nil && ctx.Err() == nil {
			s.opts.Log.Warn("poke failed: the app pulls on its own within 5 minutes", "client", c.ID, "err", err, "after", time.Since(start))
		}
		cancel()
	}
}
