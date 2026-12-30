package client_test

import "testing"

// Someone new who signs in to the app while it fetches a snapshot isn't in it: they aren't missing, and stay signed in.
func TestSyncSignInDuringSnapshot(t *testing.T) {
	e := newSyncEnv(t)
	e.k.snapped = func() { e.app.users["ana"] = user("ana", "Ana") }
	e.sync(t)
	if len(e.app.users) != 1 || len(e.app.revoked) != 0 {
		t.Errorf("users %+v, revoked %v", e.app.users, e.app.revoked)
	}
}
