package accountstest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// runLinkFirstRace links many identities of one issuer to one account at once: exactly one goes through, the others
// are ErrConflict, as two links of the account racing must link one. Passing doesn't prove the write atomic; failing
// proves it isn't.
func runLinkFirstRace[U any](t *testing.T, fx Fixture[U]) {
	for round := range 10 {
		a := create(t, fx, fmt.Sprintf("u%d@example.com", round), "U")
		start := make(chan struct{})
		errs := make(chan error, 16)
		var wg sync.WaitGroup
		for n := range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := fx.Repo.LinkFirstIdentity(ctx, accounts.ExternalIdentity{UserID: a.ID, Issuer: fx.Issuer,
					Subject: fmt.Sprintf("s-%d-%d", round, n)})
				errs <- err
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		ok := 0
		for err := range errs {
			switch {
			case err == nil:
				ok++
			case !errors.Is(err, accounts.ErrConflict):
				t.Fatalf("LinkFirstIdentity at once: %v", err)
			}
		}
		if list, err := fx.Repo.ListIdentities(ctx, a.ID); ok != 1 || err != nil || len(list) != 1 {
			t.Fatalf("round %d: %d linked, %d stored, %v", round, ok, len(list), err)
		}
	}
}

// runProviderAdmin checks SetProviderAdmin writes the admin group as the provider says, the last admin's too: the
// provider decides.
func runProviderAdmin[U any](t *testing.T, fx Fixture[U]) {
	a := create(t, fx, "ana@example.com", "Ana", "editors")
	for _, admin := range []bool{true, true, false, false} {
		if err := fx.Repo.SetProviderAdmin(ctx, a.ID, admin); err != nil {
			t.Fatalf("SetProviderAdmin(%v) = %v", admin, err)
		}
		if got := get(t, fx, a.ID); got.IsAdmin() != admin || !slices.Contains(got.Groups, "editors") {
			t.Errorf("after SetProviderAdmin(%v): groups %v", admin, got.Groups)
		}
	}
	is(t, "SetProviderAdmin of nobody", fx.Repo.SetProviderAdmin(ctx, "nobody", true), accounts.ErrNotFound)
}
