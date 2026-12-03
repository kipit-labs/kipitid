package auth

import (
	"fmt"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// Full, expired entries go first, then the ones that expire first.
func TestExpiringFull(t *testing.T) {
	c := accountstest.NewClock()
	m := newExpiring[int](c.Now)
	m.put("gone", -1, c.Now().Add(time.Second))
	c.Advance(time.Second)
	for i := range maxExpiring + 5 {
		m.put(fmt.Sprint(i), i, c.Now().Add(time.Minute+time.Duration(i)*time.Millisecond))
	}
	if len(m.m) > maxExpiring {
		t.Errorf("%d entries", len(m.m))
	}
	for key, want := range map[string]bool{"gone": false, "0": false, "4": false, "5": true, fmt.Sprint(maxExpiring + 4): true} {
		if _, _, ok := m.take(key); ok != want {
			t.Errorf("%s kept: %v", key, ok)
		}
	}
}
