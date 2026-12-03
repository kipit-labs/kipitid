package accountshttp

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFailLimiter(t *testing.T) {
	l := newFailLimiter(2, time.Minute)
	ctx := context.Background()
	// Two requests running: distinct contexts, as the server gives them.
	first, stop1 := context.WithCancel(ctx)
	defer stop1()
	second, stop2 := context.WithCancel(ctx)
	defer stop2()
	if !l.allow(first, "a") || !l.allow(second, "a") {
		t.Fatal("first attempts refused")
	}
	if l.allow(ctx, "a") {
		t.Error("a third attempt while two run")
	}
	l.fail(first, "a") // one failed, one runs: still two
	if l.allow(ctx, "a") {
		t.Error("allowed with a failure and an attempt running")
	}
	l.pass(second, "a") // the running one passed: the failure still counts
	if !l.allow(ctx, "a") {
		t.Error("refused with one failure and nothing running")
	}
	l = newFailLimiter(2, time.Minute)
	l.fail(context.Background(), "b")
	l.fail(context.Background(), "b")
	if l.allow(context.Background(), "b") {
		t.Error("allowed after two failures")
	}
	l.pass(context.Background(), "b")
	if l.allow(context.Background(), "b") {
		t.Error("a success forgave the failures")
	}
	l.fails["old"] = []time.Time{time.Now().Add(-2 * time.Minute)}
	if !l.allow(context.Background(), "old") || l.fails["old"] != nil {
		t.Error("an expired failure counts")
	}
}

// The limiter remembers at most maxTrackedIPs addresses: a caller rotating them can't grow it forever.
func TestFailLimiterEvicts(t *testing.T) {
	l := newFailLimiter(1, time.Minute)
	for i := range maxTrackedIPs + 10 {
		l.fail(context.Background(), fmt.Sprint(i))
	}
	if len(l.fails) > maxTrackedIPs {
		t.Errorf("tracks %d addresses", len(l.fails))
	}
}

// The app's own limiter counts by the request's network, as the account routes' do.
func TestLimiter(t *testing.T) {
	l := NewLimiter(1, time.Minute)
	r := httptest.NewRequest("POST", "/oidc/token", nil)
	if !l.Allow(r) || l.Failed(r) {
		t.Fatal("first attempt refused")
	}
	l.Fail(r)
	if l.Allow(r) || !l.Failed(r) {
		t.Error("allowed after a failure")
	}
	other := httptest.NewRequest("POST", "/oidc/token", nil)
	other.RemoteAddr = "[2001:db8::1]:1234"
	if !l.Allow(other) {
		t.Error("another network refused")
	}
	l.Pass(other)
	if !l.Allow(other) {
		t.Error("a pass counted")
	}
}

// An attempt without a network is never allowed: counted, it would be everyone's.
func TestFailLimiterNoNetwork(t *testing.T) {
	l := newFailLimiter(10, time.Minute)
	if l.allow(context.Background(), "") {
		t.Error("allowed no network")
	}
}
