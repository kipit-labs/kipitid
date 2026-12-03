package accounts

import (
	"maps"
	"sync"
	"time"
)

// maxExpiring caps how many entries an expiring map holds: anyone may start a passkey sign-in, so entries must not
// grow without bound.
const maxExpiring = 10_000

// expiring keeps what a ceremony needs between its two requests (a passkey challenge, a sign-in waiting for its second
// factor), in memory: a restart only makes people start over.
type expiring[V any] struct {
	mu  sync.Mutex
	now func() time.Time
	m   map[string]expiringEntry[V]
}

type expiringEntry[V any] struct {
	v   V
	exp time.Time
}

func newExpiring[V any](now func() time.Time) *expiring[V] {
	return &expiring[V]{now: now, m: map[string]expiringEntry[V]{}}
}

// put keeps v under key until exp. When full, expired entries go, then the one that expires first.
func (e *expiring[V]) put(key string, v V, exp time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.m) >= maxExpiring {
		now := e.now()
		maps.DeleteFunc(e.m, func(_ string, x expiringEntry[V]) bool { return !now.Before(x.exp) })
	}
	if len(e.m) >= maxExpiring {
		oldest := ""
		for k, x := range e.m {
			if oldest == "" || x.exp.Before(e.m[oldest].exp) {
				oldest = k
			}
		}
		delete(e.m, oldest)
	}
	e.m[key] = expiringEntry[V]{v, exp}
}

// drop removes the entries whose value matches.
func (e *expiring[V]) drop(match func(V) bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	maps.DeleteFunc(e.m, func(_ string, x expiringEntry[V]) bool { return match(x.v) })
}

// peek returns the live entry under key, leaving it.
func (e *expiring[V]) peek(key string) (V, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x, ok := e.m[key]
	if ok && !e.now().Before(x.exp) {
		delete(e.m, key)
		ok = false
	}
	return x.v, ok
}

// take removes the entry under key and returns it with its expiry, if it was live.
func (e *expiring[V]) take(key string) (V, time.Time, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x, ok := e.m[key]
	delete(e.m, key)
	return x.v, x.exp, ok && e.now().Before(x.exp)
}
