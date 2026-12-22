package accountstest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// runGetters checks that every getter (GetUser, GetUserByEmail, ListUsers) returns every field the rules read: a
// store that drops one in a single getter (MFA in GetUserByEmail, which Login reads) would let a sign-in skip a rule.
func runGetters[U any](t *testing.T, fx Fixture[U]) {
	now := time.Now().UTC().Truncate(time.Second)
	create(t, fx, "root@example.com", "Root", accounts.GroupAdmin) // so banning the others isn't banning the last admin

	full := newUser(fx, "bo@example.com", "Bo", "bo", "editors")
	verified := now.Add(-time.Hour)
	fx.Account(&full).EmailVerifiedAt, fx.Account(&full).Language = &verified, "fr"
	bo := stored(t, fx, full)
	banned := now.Add(-time.Minute)
	if err := fx.Repo.SetBan(ctx, bo.ID, &banned, "spam"); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.SetTOTP(ctx, bo.ID, "sealed", []string{"h1"}); err != nil {
		t.Fatal(err)
	}
	bo.BannedAt, bo.BanReason, bo.TOTPSecret, bo.MFA = &banned, "spam", "sealed", true

	ana := create(t, fx, "ana@example.com", "Ana", accounts.GroupAdmin)
	if _, err := fx.Repo.CreatePasskey(ctx, accounts.Passkey{UserID: ana.ID, Name: "Phone", CredentialID: "ana-key", Credential: []byte("k")}); err != nil {
		t.Fatal(err)
	}
	ana.MFA = true // by its passkey alone

	cy := create(t, fx, "cy@example.com", "Cy") // nothing set: nothing read

	for _, want := range []accounts.Account{bo, ana, cy} {
		byID, err := fx.Repo.GetUser(ctx, want.ID)
		if err != nil {
			t.Fatalf("GetUser(%s) = %v", want.Email, err)
		}
		byEmail, err := fx.Repo.GetUserByEmail(ctx, want.Email)
		if err != nil {
			t.Fatalf("GetUserByEmail(%s) = %v", want.Email, err)
		}
		list, err := fx.Repo.ListUsers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(u U) bool { return fx.Account(&u).ID == want.ID })
		if i < 0 {
			t.Fatalf("ListUsers has no %s", want.Email)
		}
		for getter, u := range map[string]U{"GetUser": byID, "GetUserByEmail": byEmail, "ListUsers": list[i]} {
			if diff := differs(*fx.Account(&u), want); diff != "" {
				t.Errorf("%s(%s): %s", getter, want.Email, diff)
			}
		}
	}
}

// differs names the first field the rules read where got isn't want.
func differs(got, want accounts.Account) string {
	sameTime := func(a, b *time.Time) bool { return a == nil && b == nil || a != nil && b != nil && a.Equal(*b) }
	groups := slices.Clone(got.Groups)
	slices.Sort(groups)
	wantGroups := slices.Clone(want.Groups)
	slices.Sort(wantGroups)
	switch {
	case got.ID != want.ID || got.Email != want.Email || got.Name != want.Name || got.Username != want.Username:
		return "identity differs"
	case !sameTime(got.EmailVerifiedAt, want.EmailVerifiedAt):
		return "EmailVerifiedAt differs"
	case got.PasswordHash != want.PasswordHash:
		return "PasswordHash differs"
	case !slices.Equal(groups, wantGroups):
		return "Groups differ"
	case got.Language != want.Language:
		return "Language differs"
	case !sameTime(got.BannedAt, want.BannedAt) || got.BanReason != want.BanReason:
		return "the ban differs"
	case !got.CreatedAt.Equal(want.CreatedAt):
		return "CreatedAt differs"
	case got.TOTPSecret != want.TOTPSecret:
		return "TOTPSecret differs"
	case got.MFA != want.MFA:
		return "MFA differs"
	case got.LinkOwed != want.LinkOwed:
		return "LinkOwed differs"
	}
	return ""
}

// The ways runLastAdminRace stages the last two admins.
const (
	ownAdmins      = iota // of the app's own
	besideProvider        // of the app's own, an admin of the home provider's there too
	providerAdmins        // both of the home provider's (SetProviderAdmin)
)

// runLastAdminRace removes the last two admins at once, from two goroutines, many times over, by each way an admin
// goes (leaving the group, deletion): exactly one may succeed. A store that counts admins in one statement and
// writes in another, under READ COMMITTED, lets both through. Passing doesn't prove a store atomic, as the race may
// not land; failing proves it isn't.
func runLastAdminRace[U any](t *testing.T, fx Fixture[U], staged int) {
	ways := map[string]func(id string) error{
		"leaving": func(id string) error { return fx.Repo.SetGroup(ctx, id, accounts.GroupAdmin, false) },
		"deleted": func(id string) error { return fx.Repo.DeleteUser(ctx, id) },
	}
	providerAdmin := func(id string) {
		t.Helper()
		if err := fx.Repo.SetProviderAdmin(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		for name, remove := range ways {
			var groups []string
			if staged != providerAdmins {
				groups = []string{accounts.GroupAdmin}
			}
			a := create(t, fx, fmt.Sprintf("a%d-%s@example.com", i, name), "A", groups...)
			b := create(t, fx, fmt.Sprintf("b%d-%s@example.com", i, name), "B", groups...)
			if staged == providerAdmins {
				providerAdmin(a.ID)
				providerAdmin(b.ID)
			}
			// The admins from the rounds before go first: a and b are the last two.
			for _, u := range admins(t, fx) {
				if u != a.ID && u != b.ID {
					if err := fx.Repo.SetGroup(ctx, u, accounts.GroupAdmin, false); err != nil {
						t.Fatal(err)
					}
				}
			}
			left := 1
			if staged == besideProvider {
				k := create(t, fx, fmt.Sprintf("k%d-%s@example.com", i, name), "K")
				providerAdmin(k.ID)
				left++
			}
			ok, conflicts := raceTwo(t, remove, a.ID, b.ID)
			if ok != 1 || conflicts != 1 || len(admins(t, fx)) != left {
				t.Fatalf("the last two admins %s at once: %d went, %d refused, %d admins left", name, ok, conflicts, len(admins(t, fx)))
			}
		}
	}
}

// raceTwo runs remove on a and b at once, and counts how many went and how many were refused (ErrConflict).
func raceTwo(t *testing.T, remove func(id string) error, a, b string) (ok, conflicts int) {
	t.Helper()
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, id := range []string{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- remove(id)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, accounts.ErrConflict):
			conflicts++
		default:
			t.Fatalf("at once: %v", err)
		}
	}
	return ok, conflicts
}

func admins[U any](t *testing.T, fx Fixture[U]) []string {
	t.Helper()
	list, err := fx.Repo.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, u := range list {
		if a := fx.Account(&u); a.IsAdmin() {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

// runSetEmail checks a changed email moves the account whole: found by the new one only, its verification replaced,
// its reset links gone, its sessions kept; and nothing of that when the email is another account's.
func runSetEmail[U any](t *testing.T, fx Fixture[U]) {
	ana := create(t, fx, "ana@example.com", "Ana")
	create(t, fx, "bo@example.com", "Bo")
	now := time.Now().UTC().Truncate(time.Second)
	hash := accounts.HashToken("reset")
	reset := accounts.PasswordReset{TokenHash: hash, UserID: ana.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := fx.Repo.ReplaceReset(ctx, reset); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.CreateSession(ctx, newSession(fx, ana.ID, "ana", now, now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	is(t, "SetEmail to a taken email", fx.Repo.SetEmail(ctx, ana.ID, "bo@example.com", &now), accounts.ErrConflict)
	if got := get(t, fx, ana.ID); got.Email != "ana@example.com" || got.EmailVerifiedAt != nil {
		t.Errorf("a refused SetEmail = %q, verified %v", got.Email, got.EmailVerifiedAt)
	}
	if _, err := fx.Repo.FindReset(ctx, hash); err != nil {
		t.Errorf("a refused SetEmail dropped the reset link: %v", err)
	}
	is(t, "SetEmail of nobody", fx.Repo.SetEmail(ctx, fx.id(), "new@example.com", nil), accounts.ErrNotFound)

	if err := fx.Repo.SetEmail(ctx, ana.ID, "new@example.com", &now); err != nil {
		t.Fatal(err)
	}
	u, err := fx.Repo.GetUserByEmail(ctx, "new@example.com")
	if a := fx.Account(&u); err != nil || a.ID != ana.ID || a.EmailVerifiedAt == nil || !a.EmailVerifiedAt.Equal(now) || a.PasswordHash != ana.PasswordHash {
		t.Errorf("by the new email = %+v, %v", a, err)
	}
	_, err = fx.Repo.GetUserByEmail(ctx, "ana@example.com")
	is(t, "by the old email", err, accounts.ErrNotFound)
	_, err = fx.Repo.FindReset(ctx, hash)
	is(t, "the reset link sent to the old email", err, accounts.ErrNotFound)
	if list, err := fx.Repo.ListSessions(ctx, ana.ID); err != nil || len(list) != 1 {
		t.Errorf("sessions after SetEmail = %d, %v", len(list), err)
	}
	if err := fx.Repo.SetEmail(ctx, ana.ID, "newer@example.com", nil); err != nil || get(t, fx, ana.ID).EmailVerifiedAt != nil {
		t.Errorf("SetEmail unverified = %v", err)
	}
	create(t, fx, "ana@example.com", "The old email, free again")
}
