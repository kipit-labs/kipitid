package accounts_test

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The state tells the UI what AdminAccess would answer for this session, so it asks for what the server will.
func TestStateSaysAdminAccess(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	admin, token, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	_, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	access := func(token string) string {
		t.Helper()
		st, err := e.svc.State(ctx, token)
		if err != nil || st.User == nil || st.AtProvider {
			t.Fatalf("state: %+v, %v", st, err)
		}
		return st.AdminAccess
	}
	if got := access(anaToken); got != "" {
		t.Errorf("a member: %q", got)
	}
	if got := access(token); got != accounts.CodeMfaSetupRequired {
		t.Errorf("no second factor: %q", got)
	}
	e.enroll(t, token)
	if got := access(token); got != "" {
		t.Errorf("just enrolled: %q", got)
	}
	e.clock.Advance(accounts.AdminMFAWindow)
	if got := access(token); got != accounts.CodeStepUpRequired {
		t.Errorf("stale: %q", got)
	}
}

// An account the home provider signs in is said to be: its password and second factors are there. Its admin follows
// the provider's second factor and sign-in time.
func TestStateSaysAtProvider(t *testing.T) {
	for name, c := range map[string]struct {
		mfa     bool
		ago     time.Duration
		kipitid bool
		want    string
	}{
		"second factor":   {true, 0, false, ""},
		"none":            {false, 0, false, accounts.CodeProviderMfaRequired},
		"past the window": {true, accounts.AdminMFAWindow, false, accounts.CodeReauthRequired},
		"kipitid":         {true, 0, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHomeEnv(t, true, c.kipitid)
			id := boss
			id.MFA, id.AuthTime = c.mfa, e.clock.Now().Add(-c.ago)
			_, _, token := e.signIn(t, id)
			st, err := e.svc.State(ctx, token)
			if err != nil || st.User == nil || !st.AtProvider || st.AtKipitid != c.kipitid || st.AdminAccess != c.want {
				t.Fatalf("state: atProvider %v, adminAccess %q, %v", st.AtProvider, st.AdminAccess, err)
			}
		})
	}
}

// An account made here isn't kipitid's, on an app connected to kipitid.
func TestStateLocalAccountNotAtKipitid(t *testing.T) {
	e, _, token := newLinkEnv(t, false, true, false)
	if st, err := e.svc.State(ctx, token); err != nil || st.User == nil || st.AtProvider || st.AtKipitid {
		t.Errorf("state = %+v, %v", st, err)
	}
}
