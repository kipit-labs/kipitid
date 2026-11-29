package http

import (
	"context"
	"fmt"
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
