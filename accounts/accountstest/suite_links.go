package accountstest

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

func runInvites[U any](t *testing.T, fx Fixture[U]) {
	al := create(t, fx, "al@example.com", "Al", accounts.GroupAdmin)
	bo := create(t, fx, "bo@example.com", "Bo")
	now := time.Now().UTC().Truncate(time.Second)
	invite := func(token, email, by string, expires time.Time) accounts.Invite {
		t.Helper()
		i, err := fx.Repo.CreateInvite(ctx, accounts.Invite{TokenHash: accounts.HashToken(token), Email: email, CreatedBy: by, ExpiresAt: expires})
		if err != nil || i.ID == "" || i.CreatedAt.IsZero() {
			t.Fatalf("CreateInvite = %+v, %v", i, err)
		}
		return i
	}
	first := invite("first", "cy@example.com", al.ID, now.Add(time.Hour))
	second := invite("second", "di@example.com", al.ID, now.Add(time.Hour))
	invite("expired", "ed@example.com", al.ID, now.Add(-time.Second))
	invite("by-member", "fi@example.com", bo.ID, now.Add(time.Hour))
	if list, err := fx.Repo.ListInvites(ctx); err != nil || len(list) != 3 || list[0].ID == first.ID {
		t.Errorf("ListInvites isn't the live ones, newest first: %+v, %v", list, err)
	}
	if got, err := fx.Repo.GetInvite(ctx, accounts.HashToken("first")); err != nil || got.ID != first.ID || got.Email != "cy@example.com" {
		t.Errorf("GetInvite = %+v, %v", got, err)
	}
	for _, token := range []string{"expired", "by-member", "nothing"} {
		_, err := fx.Repo.GetInvite(ctx, accounts.HashToken(token))
		is(t, "GetInvite of "+token, err, accounts.ErrNotFound)
	}
	if opened, err := fx.Repo.OpenInvite(ctx, first.ID); err != nil || !opened {
		t.Errorf("first OpenInvite = %v, %v", opened, err)
	}
	if opened, err := fx.Repo.OpenInvite(ctx, first.ID); err != nil || opened {
		t.Errorf("second OpenInvite = %v, %v", opened, err)
	}

	cy, err := fx.Repo.AcceptInvite(ctx, accounts.HashToken("first"), newUser(fx, "", "Cy", "cy", accounts.GroupAdmin))
	if a := fx.Account(&cy); err != nil || a.ID == "" || a.Email != "cy@example.com" || a.IsAdmin() || a.EmailVerifiedAt != nil {
		t.Fatalf("AcceptInvite = %+v, %v", a, err)
	}
	_, err = fx.Repo.AcceptInvite(ctx, accounts.HashToken("first"), newUser(fx, "", "Cy again", ""))
	is(t, "a used invite", err, accounts.ErrNotFound)
	_, err = fx.Repo.GetInvite(ctx, accounts.HashToken("first"))
	is(t, "GetInvite of a used invite", err, accounts.ErrNotFound)
	_, err = fx.Repo.AcceptInvite(ctx, accounts.HashToken("second"), newUser(fx, "", "Di", "cy"))
	is(t, "a taken username", err, accounts.ErrUsernameTaken)

	if err := fx.Repo.MarkInviteEmailed(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	di, err := fx.Repo.AcceptInvite(ctx, accounts.HashToken("second"), newUser(fx, "", "Di", ""))
	if a := fx.Account(&di); err != nil || a.EmailVerifiedAt == nil {
		t.Errorf("an emailed invite accepted verifies the email: %+v, %v", a, err)
	}

	taken := invite("taken", "bo@example.com", al.ID, now.Add(time.Hour))
	_, err = fx.Repo.AcceptInvite(ctx, accounts.HashToken("taken"), newUser(fx, "", "Bo again", ""))
	is(t, "an invite to a taken email", err, accounts.ErrConflict)
	if got, err := fx.Repo.DeleteInvite(ctx, taken.ID); err != nil || got.Email != "bo@example.com" {
		t.Errorf("DeleteInvite = %+v, %v", got, err)
	}
	_, err = fx.Repo.DeleteInvite(ctx, taken.ID)
	is(t, "deleting a deleted invite", err, accounts.ErrNotFound)
}

func runLinks[U any](t *testing.T, fx Fixture[U]) {
	bo := create(t, fx, "bo@example.com", "Bo")
	now := time.Now().UTC().Truncate(time.Second)
	reset := func(token string, expires time.Time) accounts.PasswordReset {
		return accounts.PasswordReset{TokenHash: accounts.HashToken(token), UserID: bo.ID, CreatedAt: now, ExpiresAt: expires}
	}
	if err := fx.Repo.ReplaceReset(ctx, reset("one", now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.ReplaceReset(ctx, reset("two", now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	_, err := fx.Repo.FindReset(ctx, accounts.HashToken("one"))
	is(t, "a replaced reset", err, accounts.ErrNotFound)
	if r, err := fx.Repo.GetReset(ctx, bo.ID); err != nil || r.TokenHash != accounts.HashToken("two") || !r.CreatedAt.Equal(now) {
		t.Errorf("GetReset = %+v, %v", r, err)
	}
	if r, err := fx.Repo.FindReset(ctx, accounts.HashToken("two")); err != nil || r.UserID != bo.ID {
		t.Errorf("FindReset = %+v, %v", r, err)
	}
	if r, err := fx.Repo.ConsumeReset(ctx, accounts.HashToken("two")); err != nil || r.UserID != bo.ID || r.Recovery {
		t.Errorf("ConsumeReset = %+v, %v", r, err)
	}
	_, err = fx.Repo.ConsumeReset(ctx, accounts.HashToken("two"))
	is(t, "a reset used twice", err, accounts.ErrNotFound)
	recovery := reset("recovery", now.Add(time.Hour))
	recovery.Recovery = true
	if err := fx.Repo.ReplaceReset(ctx, recovery); err != nil {
		t.Fatal(err)
	}
	if r, err := fx.Repo.FindReset(ctx, accounts.HashToken("recovery")); err != nil || !r.Recovery {
		t.Errorf("a recovery link = %+v, %v", r, err)
	}
	if err := fx.Repo.DeleteResets(ctx, bo.ID); err != nil {
		t.Fatal(err)
	}
	_, err = fx.Repo.GetReset(ctx, bo.ID)
	is(t, "deleted resets", err, accounts.ErrNotFound)
	if err := fx.Repo.ReplaceReset(ctx, reset("expired", now.Add(-time.Second))); err != nil {
		t.Fatal(err)
	}
	_, err = fx.Repo.ConsumeReset(ctx, accounts.HashToken("expired"))
	is(t, "an expired reset", err, accounts.ErrNotFound)

	signUp := func(token, email string, expires time.Time) {
		t.Helper()
		if err := fx.Repo.ReplaceSignUp(ctx, accounts.SignUp{TokenHash: accounts.HashToken(token), Email: email, Name: "Cy",
			Username: "cy", PasswordHash: "h", CreatedAt: now, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	signUp("first", "cy@example.com", now.Add(time.Hour))
	signUp("again", "cy@example.com", now.Add(time.Hour))
	signUp("old", "di@example.com", now.Add(-time.Second))
	_, err = fx.Repo.ConsumeSignUp(ctx, accounts.HashToken("first"))
	is(t, "a replaced sign-up", err, accounts.ErrNotFound)
	_, err = fx.Repo.ConsumeSignUp(ctx, accounts.HashToken("old"))
	is(t, "an expired sign-up", err, accounts.ErrNotFound)
	if s, err := fx.Repo.ConsumeSignUp(ctx, accounts.HashToken("again")); err != nil || s.Email != "cy@example.com" || s.Username != "cy" || s.PasswordHash != "h" {
		t.Errorf("ConsumeSignUp = %+v, %v", s, err)
	}
	_, err = fx.Repo.ConsumeSignUp(ctx, accounts.HashToken("again"))
	is(t, "a sign-up used twice", err, accounts.ErrNotFound)
}

func runAudit[U any](t *testing.T, fx Fixture[U]) {
	now := time.Now().UTC().Truncate(time.Second)
	record := func(kind accounts.AuditKind, email, net string, at time.Time) {
		t.Helper()
		if err := fx.Repo.Record(ctx, accounts.AuditEvent{Kind: kind, Email: email, IP: net, Net: net, At: at}); err != nil {
			t.Fatal(err)
		}
	}
	record(accounts.AuditSignInFailed, "bo@example.com", "192.0.2.1", now.Add(-2*time.Hour))
	record(accounts.AuditSignInFailed, "bo@example.com", "192.0.2.1", now.Add(-time.Minute))
	record(accounts.AuditSignInFailed, "bo@example.com", "192.0.2.2", now.Add(-time.Minute))
	record(accounts.AuditMFAFailed, "bo@example.com", "192.0.2.1", now.Add(-time.Minute))
	record(accounts.AuditSignInFailed, "ana@example.com", "192.0.2.1", now.Add(-time.Minute))
	since := now.Add(-time.Hour)
	count := func(kind accounts.AuditKind, net string) int {
		t.Helper()
		n, err := fx.Repo.Failures(ctx, kind, "bo@example.com", net, since)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n, m, all := count(accounts.AuditSignInFailed, "192.0.2.1"), count(accounts.AuditMFAFailed, ""), count(accounts.AuditSignInFailed, ""); n != 1 || m != 1 || all != 2 {
		t.Errorf("Failures = %d from the network, %d codes, %d from anywhere", n, m, all)
	}
	// A password changed clears wrong passwords, not wrong codes; a sign-in clears both.
	record(accounts.AuditPasswordChanged, "bo@example.com", "", now)
	if n, m := count(accounts.AuditSignInFailed, ""), count(accounts.AuditMFAFailed, ""); n != 0 || m != 1 {
		t.Errorf("after a password change: %d wrong passwords, %d wrong codes", n, m)
	}
	record(accounts.AuditSignIn, "bo@example.com", "", now)
	if m := count(accounts.AuditMFAFailed, ""); m != 0 {
		t.Errorf("after a sign-in: %d wrong codes", m)
	}

	page, err := fx.Repo.ListAudit(ctx, accounts.AuditFilter{}, "", 3)
	if err != nil || len(page) != 3 || page[0].Kind != accounts.AuditSignIn || page[0].ID == "" {
		t.Fatalf("ListAudit = %+v, %v", page, err)
	}
	next, err := fx.Repo.ListAudit(ctx, accounts.AuditFilter{}, page[2].ID, 10)
	if err != nil || len(next) != 4 {
		t.Errorf("the next page = %d events, %v", len(next), err)
	}
	only, err := fx.Repo.ListAudit(ctx, accounts.AuditFilter{Kinds: []accounts.AuditKind{accounts.AuditSignInFailed}, Email: "ANA@example.com"}, "", 10)
	if err != nil || len(only) != 1 || only[0].Email != "ana@example.com" {
		t.Errorf("filtered = %+v, %v", only, err)
	}

	// An account's last sign-in is its last event of SignInKinds.
	bo := create(t, fx, "bo@example.com", "Bo")
	list, err := fx.Repo.ListUsers(ctx)
	if a := fx.Account(&list[0]); err != nil || a.ID != bo.ID || a.LastSignInAt == nil || !a.LastSignInAt.Equal(now) {
		t.Errorf("LastSignInAt = %v, %v", a.LastSignInAt, err)
	}
	runPruneAudit(t, fx, record, now)
}

// runPruneAudit checks what goes when the log is pruned, and that an account keeps its last sign-in.
func runPruneAudit[U any](t *testing.T, fx Fixture[U], record func(accounts.AuditKind, string, string, time.Time), now time.Time) {
	create(t, fx, "cy@example.com", "Cy")
	record(accounts.AuditRegistered, "cy@example.com", "", now.Add(-72*time.Hour))
	record(accounts.AuditSignIn, "cy@example.com", "", now.Add(-48*time.Hour))
	record(accounts.AuditPasswordChanged, "cy@example.com", "", now.Add(-47*time.Hour))
	record(accounts.AuditSignIn, "deleted@example.com", "", now.Add(-48*time.Hour))
	before := now.Add(-time.Hour)
	record(accounts.AuditBanned, "edge@example.com", "", before)
	if err := fx.Repo.PruneAudit(ctx, before); err != nil {
		t.Fatal(err)
	}
	left, err := fx.Repo.ListAudit(ctx, accounts.AuditFilter{}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var old, recent []string
	for _, e := range left {
		if e.At.Before(before) {
			old = append(old, string(e.Kind)+" "+e.Email)
		} else {
			recent = append(recent, string(e.Kind)+" "+e.Email)
		}
	}
	if !slices.Equal(old, []string{"sign_in cy@example.com"}) || len(recent) != 7 || !slices.Contains(recent, "banned edge@example.com") {
		t.Errorf("PruneAudit left %v from before, %v since", old, recent)
	}
	list, err := fx.Repo.ListUsers(ctx)
	i := slices.IndexFunc(list, func(u U) bool { return fx.Account(&u).Email == "cy@example.com" })
	if err != nil || i < 0 || fx.Account(&list[i]).LastSignInAt == nil || !fx.Account(&list[i]).LastSignInAt.Equal(now.Add(-48*time.Hour)) {
		t.Errorf("last sign-in once pruned: %+v, %v", list, err)
	}
}

func runMFA[U any](t *testing.T, fx Fixture[U]) {
	bo := create(t, fx, "bo@example.com", "Bo")
	if err := fx.Repo.SetTOTP(ctx, bo.ID, "sealed", []string{"h1", "h2"}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, fx, bo.ID); got.TOTPSecret != "sealed" || !got.MFA {
		t.Errorf("with TOTP = %q, mfa %v", got.TOTPSecret, got.MFA)
	}
	if n, err := fx.Repo.CountRecoveryCodes(ctx, bo.ID); err != nil || n != 2 {
		t.Errorf("CountRecoveryCodes = %d, %v", n, err)
	}
	if added, err := fx.Repo.AddRecoveryCodes(ctx, bo.ID, []string{"h3"}); err != nil || added {
		t.Errorf("AddRecoveryCodes over some = %v, %v", added, err)
	}
	if err := fx.Repo.UseRecoveryCode(ctx, bo.ID, "h1"); err != nil {
		t.Errorf("UseRecoveryCode = %v", err)
	}
	is(t, "a recovery code used twice", fx.Repo.UseRecoveryCode(ctx, bo.ID, "h1"), accounts.ErrNotFound)
	if err := fx.Repo.UseTOTPStep(ctx, bo.ID, 10); err != nil {
		t.Errorf("UseTOTPStep = %v", err)
	}
	is(t, "a step used again", fx.Repo.UseTOTPStep(ctx, bo.ID, 10), accounts.ErrConflict)
	is(t, "an earlier step", fx.Repo.UseTOTPStep(ctx, bo.ID, 9), accounts.ErrConflict)

	p, err := fx.Repo.CreatePasskey(ctx, accounts.Passkey{UserID: bo.ID, Name: "Phone", CredentialID: "cred", Credential: []byte("rec"), Synced: true})
	if err != nil || p.ID == "" || p.CreatedAt.IsZero() {
		t.Fatalf("CreatePasskey = %+v, %v", p, err)
	}
	_, err = fx.Repo.CreatePasskey(ctx, accounts.Passkey{UserID: bo.ID, Name: "Copy", CredentialID: "cred"})
	is(t, "a credential registered twice", err, accounts.ErrConflict)
	if got, err := fx.Repo.GetPasskeyByCredentialID(ctx, "cred"); err != nil || got.ID != p.ID || got.UserID != bo.ID || !got.Synced {
		t.Errorf("GetPasskeyByCredentialID = %+v, %v", got, err)
	}
	if err := fx.Repo.RenamePasskey(ctx, bo.ID, p.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	if err := fx.Repo.PasskeyUsed(ctx, p.ID, []byte("rec+"), at); err != nil {
		t.Fatal(err)
	}
	if list, err := fx.Repo.ListPasskeys(ctx, bo.ID); err != nil || len(list) != 1 || list[0].Name != "Laptop" ||
		string(list[0].Credential) != "rec+" || list[0].LastUsedAt == nil || !list[0].LastUsedAt.Equal(at) {
		t.Errorf("ListPasskeys = %+v, %v", list, err)
	}
	// TOTP off, the passkey's codes stay; the passkey gone too, they go with it.
	if err := fx.Repo.SetTOTP(ctx, bo.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := fx.Repo.CountRecoveryCodes(ctx, bo.ID); n != 1 || !get(t, fx, bo.ID).MFA {
		t.Errorf("TOTP off with a passkey: %d codes", n)
	}
	other := create(t, fx, "ana@example.com", "Ana")
	_, err = fx.Repo.DeletePasskey(ctx, other.ID, p.ID)
	is(t, "someone else's passkey", err, accounts.ErrNotFound)
	if got, err := fx.Repo.DeletePasskey(ctx, bo.ID, p.ID); err != nil || got.Name != "Laptop" {
		t.Errorf("DeletePasskey = %+v, %v", got, err)
	}
	if n, _ := fx.Repo.CountRecoveryCodes(ctx, bo.ID); n != 0 || get(t, fx, bo.ID).MFA {
		t.Errorf("no second factor left: %d codes", n)
	}
	if added, err := fx.Repo.AddRecoveryCodes(ctx, bo.ID, []string{"h4"}); err != nil || !added {
		t.Errorf("AddRecoveryCodes to none = %v, %v", added, err)
	}

	// A recovery link takes everything at once.
	if _, err := fx.Repo.CreatePasskey(ctx, accounts.Passkey{UserID: bo.ID, Name: "Key", CredentialID: "key"}); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.SetTOTP(ctx, bo.ID, "sealed", []string{"h5"}); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.RemoveSecondFactors(ctx, bo.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := fx.Repo.ListPasskeys(ctx, bo.ID)
	n, _ := fx.Repo.CountRecoveryCodes(ctx, bo.ID)
	if got := get(t, fx, bo.ID); got.MFA || got.TOTPSecret != "" || len(list) != 0 || n != 0 {
		t.Errorf("after RemoveSecondFactors: mfa %v, %d passkeys, %d codes", got.MFA, len(list), n)
	}
	if !slices.Equal(get(t, fx, other.ID).Groups, []string{}) {
		t.Errorf("an account in no group lists none: %v", get(t, fx, other.ID).Groups)
	}
}
