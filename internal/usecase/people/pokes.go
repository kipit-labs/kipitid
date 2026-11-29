package people

import (
	"context"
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
// ends. And it pokes every app with a poke URL at start (a restarted, maybe restored kipitid), then each time a Kick
// finds the log moved on. Each app has a queue of one: a poke says nothing but "pull", so one waiting is as
// good as many, and an app slow to answer delays only its own. A poke that fails is logged, never retried: the app
// pulls every 5 minutes.
func (s *Service) Run(ctx context.Context) {
	prune := time.NewTicker(s.opts.PruneEvery)
	defer prune.Stop()
	s.prune(ctx)
	var queues []chan struct{}
	for _, c := range s.opts.Clients {
		if c.Poke == "" {
			continue
		}
		q := make(chan struct{}, 1)
		queues = append(queues, q)
		go s.poking(ctx, c, q)
	}
	last := int64(-1)
	for {
		if seq, err := s.repos.LatestSeq(ctx); err != nil {
			s.opts.Log.Error("pokes: read the event log", "err", err)
		} else if seq != last {
			last = seq
			for _, q := range queues {
				select {
				case q <- struct{}{}:
				default:
				}
			}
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
