package accountstest

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// linked is an account with email linked to kipitid's subject, signed in, with a reset link; an admin kipitid made when
// admin.
func linked[U any](t *testing.T, fx KipitidFixture[U], email, subject string, admin bool, groups ...string) accounts.Account {
	t.Helper()
	a := create(t, fx.Fixture, email, subject, groups...)
	now := time.Now().UTC().Truncate(time.Second)
	for what, err := range map[string]error{
		"UpdatePassword": fx.Repo.UpdatePassword(ctx, a.ID, ""), // the link takes it
		"HandOver":       fx.Kipitid.HandOver(ctx, accounts.ExternalIdentity{UserID: a.ID, Issuer: fx.Issuer, Subject: subject, Email: email}),
		"CreateSession":  fx.Repo.CreateSession(ctx, newSession(fx.Fixture, a.ID, subject, now, now.Add(time.Hour))),
		"ReplaceReset": fx.Repo.ReplaceReset(ctx, accounts.PasswordReset{TokenHash: accounts.HashToken("reset " + subject), UserID: a.ID,
			CreatedAt: now, ExpiresAt: now.Add(time.Hour)}),
	} {
		if err != nil {
			t.Fatalf("%s of %s: %v", what, subject, err)
		}
	}
	if admin {
		is(t, "SetProviderAdmin", fx.Repo.SetProviderAdmin(ctx, a.ID, true), nil)
	}
	return a
}

// holder is who has subject at issuer, "" for no one.
func holder[U any](t *testing.T, fx KipitidFixture[U], issuer, subject string) string {
	t.Helper()
	i, err := fx.Repo.GetIdentity(ctx, issuer, subject)
	if err != nil {
		is(t, "GetIdentity of "+subject, err, accounts.ErrNotFound)
		return ""
	}
	return i.UserID
}

func runLeaveKipitid[U any](t *testing.T, fx KipitidFixture[U]) {
	person := fx.Sync(t, "s-person", "Person")
	pid, kept := fx.Account(&person).ID, accounts.LeftIssuer(fx.Issuer)
	local := create(t, fx.Fixture, "local@example.com", "Local", accounts.GroupAdmin)
	now := time.Now().UTC().Truncate(time.Second)
	is(t, "CreateSession", fx.Repo.CreateSession(ctx, newSession(fx.Fixture, local.ID, "local", now, now.Add(time.Hour))), nil)
	boss := linked(t, fx, "boss@example.com", "s-boss", true)
	other := linked(t, fx, "other@example.com", "s-other", true)
	own := linked(t, fx, "own@example.com", "s-own", false, accounts.GroupAdmin)
	banned := linked(t, fx, "banned@example.com", "s-banned", true)
	fx.Ban(t, banned.ID)

	is(t, "leaving with no one", fx.Kipitid.Leave(ctx, fx.Issuer, fx.id()), accounts.ErrNotFound)
	is(t, "leaving with someone who never signed in", fx.Kipitid.Leave(ctx, fx.Issuer, pid), accounts.ErrNotFound)
	is(t, "leaving with someone banned", fx.Kipitid.Leave(ctx, fx.Issuer, banned.ID), accounts.ErrConflict)
	is(t, "leaving a kipitid the app isn't on", fx.Kipitid.Leave(ctx, "https://another.example", boss.ID), accounts.ErrNotOnKipitid)
	if left, err := fx.Kipitid.Left(ctx); left || err != nil || !fx.Connected(t) || holder(t, fx, fx.Issuer, "s-boss") != boss.ID {
		t.Fatalf("a refused leave: left %v, %v, connected %v", left, err, fx.Connected(t))
	}

	for _, when := range []string{"once", "twice"} {
		is(t, "leaving "+when, fx.Kipitid.Leave(ctx, fx.Issuer, boss.ID), nil)
		if left, err := fx.Kipitid.Left(ctx); !left || err != nil || fx.Connected(t) {
			t.Fatalf("left %s: %v, %v, still connected %v", when, left, err, fx.Connected(t))
		}
		for subject, id := range map[string]string{"s-person": pid, "s-boss": boss.ID, "s-other": other.ID, "s-own": own.ID, "s-banned": banned.ID} {
			if holder(t, fx, fx.Issuer, subject) != "" || holder(t, fx, kept, subject) != id {
				t.Errorf("left %s: %s is still kipitid's, or lost", when, subject)
			}
			ss, err := fx.Repo.ListSessions(ctx, id)
			_, reset := fx.Repo.FindReset(ctx, accounts.HashToken("reset "+subject))
			if err != nil || len(ss) != 0 || reset == nil {
				t.Errorf("left %s: %s has %d sessions, %v, its reset link %v", when, subject, len(ss), err, reset)
			}
		}
	}
	if ss, err := fx.Repo.ListSessions(ctx, local.ID); err != nil || len(ss) != 1 {
		t.Errorf("an account of the app's own has %d sessions, %v", len(ss), err)
	}
	for what, c := range map[string]struct {
		id   string
		want bool
	}{"the admin named": {boss.ID, true}, "kipitid's other admin": {other.ID, false}, "the app's own admin, linked": {own.ID, true},
		"the app's own admin": {local.ID, true}, "someone banned": {banned.ID, false}} {
		isAdmin(t, fx.Fixture, what, c.id, c.want)
	}
	is(t, "SetProviderAdmin", fx.Repo.SetProviderAdmin(ctx, boss.ID, false), nil)
	isAdmin(t, fx.Fixture, "the admin named, the app's own now", boss.ID, true)
	if a := get(t, fx.Fixture, banned.ID); a.BannedAt == nil || a.Email != "banned@example.com" {
		t.Errorf("banned at kipitid = %+v", a)
	}
	u, err := fx.Repo.GetUser(ctx, banned.ID)
	if _, still := fx.Kipitid.Synced(u); err != nil || still {
		t.Errorf("kipitid's ban, the app's now, is still kipitid's: %v, %v", still, err)
	}
	if a := get(t, fx.Fixture, other.ID); a.BannedAt != nil || a.LinkOwed || a.Email != "other@example.com" || a.Name != "s-other" {
		t.Errorf("a member = %+v", a)
	}

	// Who never signed in is listed, and joins with an email of theirs.
	us, err := fx.Repo.ListUsers(ctx)
	if err != nil || len(us) != 6 || !slices.ContainsFunc(us, func(u U) bool { return fx.Account(&u).ID == pid }) {
		t.Errorf("ListUsers = %d people, %v, want 6 with the one who never signed in", len(us), err)
	}
	is(t, "the sync of a server still running", fx.Pull(t, "s-new", "New"), accounts.ErrLeftKipitid)
	is(t, "the sync again, someone known", fx.Pull(t, "s-person", "Renamed"), accounts.ErrLeftKipitid)
	if fx.Connected(t) || holder(t, fx, fx.Issuer, "s-new") != "" || holder(t, fx, fx.Issuer, "s-person") != "" || get(t, fx.Fixture, pid).Name != "Person" {
		t.Error("the sync wrote people after the app left")
	}
	is(t, "JoinUser after leaving", fx.Repo.JoinUser(ctx, pid, "person@example.com"), nil)

	// Kept identities are no tie to kipitid: a deleted account goes for good.
	is(t, "DeleteUser after leaving", fx.Repo.DeleteUser(ctx, other.ID), nil)
	_, err = fx.Repo.GetUser(ctx, other.ID)
	is(t, "an account deleted after leaving", err, accounts.ErrNotFound)
	if holder(t, fx, kept, "s-other") != "" {
		t.Error("an account deleted after leaving left its identity")
	}
}

func runRejoin[U any](t *testing.T, fx KipitidFixture[U]) {
	person := fx.Sync(t, "s-person", "Person")
	pid, kept := fx.Account(&person).ID, accounts.LeftIssuer(fx.Issuer)
	boss := linked(t, fx, "boss@example.com", "s-boss", true)
	bo := linked(t, fx, "bo@example.com", "s-bo", false)
	ana := linked(t, fx, "ana@example.com", "s-ana", false)
	is(t, "leaving", fx.Kipitid.Leave(ctx, fx.Issuer, boss.ID), nil)
	is(t, "UpdatePassword", fx.Repo.UpdatePassword(ctx, bo.ID, "hash"), nil)
	if _, err := fx.Repo.CreatePasskey(ctx, accounts.Passkey{UserID: ana.ID, Name: "Phone", CredentialID: "cred-ana", Credential: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	is(t, "connecting again", fx.Kipitid.Rejoin(ctx, "https://another.example"), nil)
	if left, err := fx.Kipitid.Left(ctx); left || err != nil || holder(t, fx, kept, "s-boss") != boss.ID {
		t.Fatalf("connected to another kipitid: left %v, %v", left, err)
	}
	for range 2 { // the second finds nothing to do
		is(t, "connecting again", fx.Kipitid.Rejoin(ctx, fx.Issuer), nil)
	}
	for subject, c := range map[string]struct {
		id         string
		back, owes bool
	}{"s-person": {pid, true, false}, "s-boss": {boss.ID, true, true}, "s-bo": {bo.ID, false, false}, "s-ana": {ana.ID, false, false}} {
		at, was := fx.Issuer, kept
		if !c.back {
			at, was = kept, fx.Issuer
		}
		if holder(t, fx, at, subject) != c.id || holder(t, fx, was, subject) != "" {
			t.Errorf("%s: back at kipitid is not %v", subject, c.back)
		}
		if a := get(t, fx.Fixture, c.id); a.LinkOwed != c.owes {
			t.Errorf("%s owes a link: %v", subject, a.LinkOwed)
		}
	}
	isAdmin(t, fx.Fixture, "the admin named when leaving", boss.ID, true)

	// The sync finds its people again; who has a way in here gets a person beside, until they link.
	for _, subject := range []string{"s-person", "s-bo", "s-ana"} {
		is(t, "a sync of "+subject, fx.Pull(t, subject, "Again"), nil)
	}
	dup := holder(t, fx, fx.Issuer, "s-bo")
	if holder(t, fx, fx.Issuer, "s-person") != pid || dup == "" || dup == bo.ID || !fx.Connected(t) {
		t.Fatalf("after a sync: s-person is %q, s-bo %q", holder(t, fx, fx.Issuer, "s-person"), dup)
	}
	is(t, "HandOver", fx.Kipitid.HandOver(ctx, accounts.ExternalIdentity{UserID: bo.ID, Issuer: fx.Issuer, Subject: "s-bo"}), nil)
	again := holder(t, fx, fx.Issuer, "s-ana")
	is(t, "leaving again", fx.Kipitid.Leave(ctx, fx.Issuer, boss.ID), nil)
	if holder(t, fx, kept, "s-bo") != bo.ID || holder(t, fx, fx.Issuer, "s-bo") != "" {
		t.Error("s-bo isn't kept after leaving again")
	}
	_, err := fx.Repo.GetUser(ctx, again)
	is(t, "the person beside an account that didn't link again", err, accounts.ErrNotFound)
	if holder(t, fx, kept, "s-ana") != ana.ID || holder(t, fx, fx.Issuer, "s-ana") != "" {
		t.Error("s-ana isn't her account's after leaving again")
	}
}
