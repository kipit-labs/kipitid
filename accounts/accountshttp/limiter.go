package accountshttp

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// maxTrackedIPs caps how many addresses a limiter remembers: entries only
// expire when their IP comes back, so a caller rotating addresses (IPv6)
// would otherwise grow the map forever.
const maxTrackedIPs = 10_000

// failLimiter blocks an IP after too many failed attempts within a window.
// Attempts still running count too: concurrent requests would otherwise all
// pass the check before any of them fails.
type failLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
	busy   map[string]map[context.Context]bool // attempts running, by request
}

func newFailLimiter(maxFails int, window time.Duration) *failLimiter {
	return &failLimiter{max: maxFails, window: window, fails: map[string][]time.Time{}, busy: map[string]map[context.Context]bool{}}
}

// allow reports whether ip may make an attempt, which then counts until it
// fails or ctx (the request's) ends. No ip never may: it would be everyone's.
func (l *failLimiter) allow(ctx context.Context, ip string) bool {
	if ip == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.recent(ip))+len(l.busy[ip]) >= l.max {
		return false
	}
	if l.busy[ip] == nil {
		l.busy[ip] = map[context.Context]bool{}
	}
	l.busy[ip][ctx] = true
	context.AfterFunc(ctx, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.done(ctx, ip)
	})
	return true
}

// failed reports whether ip has failed too often, not counting the attempts running: for checks too cheap to race.
func (l *failLimiter) failed(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(ip)) >= l.max
}

// fail records ctx's attempt as failed.
func (l *failLimiter) fail(ctx context.Context, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.done(ctx, ip)
	if _, ok := l.fails[ip]; !ok && len(l.fails) >= maxTrackedIPs {
		l.evict()
	}
	l.fails[ip] = append(l.recent(ip), time.Now())
}

// done stops counting ctx's attempt as running; callers hold mu.
func (l *failLimiter) done(ctx context.Context, ip string) {
	if delete(l.busy[ip], ctx); len(l.busy[ip]) == 0 {
		delete(l.busy, ip)
	}
}

// evict drops every expired entry, then arbitrary ones if the map is still
// full; callers hold mu.
func (l *failLimiter) evict() {
	for ip := range l.fails {
		l.recent(ip)
	}
	for ip := range l.fails {
		if len(l.fails) < maxTrackedIPs {
			break
		}
		delete(l.fails, ip)
	}
}

// pass records ctx's attempt as passed: it stops counting as running, and the failures before it still count, so
// succeeding with an account of one's own doesn't buy more guesses on others.
func (l *failLimiter) pass(ctx context.Context, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.done(ctx, ip)
}

// recent drops expired entries; callers hold mu.
func (l *failLimiter) recent(ip string) []time.Time {
	cutoff := time.Now().Add(-l.window)
	ts := l.fails[ip]
	i := 0
	for i < len(ts) && ts[i].Before(cutoff) {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(l.fails, ip)
	} else {
		l.fails[ip] = ts
	}
	return ts
}

// Limiter is a per-network failure limiter, for the app's own routes taking credentials (kipitid's OpenID Connect
// token route, an app's client secrets).
type Limiter struct{ l *failLimiter }

func NewLimiter(maxFails int, window time.Duration) Limiter {
	return Limiter{newFailLimiter(maxFails, window)}
}

// Allow reports whether r's network may make an attempt; Fail and Pass record how it went.
func (l Limiter) Allow(r *http.Request) bool { return l.l.allow(r.Context(), clientNet(r)) }

func (l Limiter) Fail(r *http.Request) { l.l.fail(r.Context(), clientNet(r)) }

func (l Limiter) Pass(r *http.Request) { l.l.pass(r.Context(), clientNet(r)) }

// Failed reports whether r's network failed too often, not counting the attempts running: for checks too cheap to
// race.
func (l Limiter) Failed(r *http.Request) bool { return l.l.failed(clientNet(r)) }
