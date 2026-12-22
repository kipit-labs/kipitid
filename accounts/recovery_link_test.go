package accounts_test

import (
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// Ana lost her passkey and her recovery codes. The admin emails her a recovery link: it removes every second factor
// she had and adds the passkey she makes now, with new codes; the admin never sees it.
func TestRecoveryLink(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}, Secrets: accountstest.Secrets{}})
	admin := e.admin(t)
	ana, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	e.enroll(t, anaToken)
	e.addPasskey(t, anaToken, "lost", "Phone")

	is(t, "a member", e.svc.RecoveryLink(ctx, ana, admin.ID), accounts.ErrNotAdmin)
	is(t, "oneself", e.svc.RecoveryLink(ctx, admin, admin.ID), accounts.ErrSelf)
	is(t, "unknown", e.svc.RecoveryLink(ctx, admin, "nope"), accounts.ErrNotFound)
	if err := e.svc.RecoveryLink(ctx, admin, ana.ID); err != nil {
		t.Fatal(err)
	}
	mail := e.mailer.Sent[len(e.mailer.Sent)-1]
	if mail.To != "ana@b.c" || mail.Subject != "Get back into your kipitid account" {
		t.Fatalf("mail %+v", mail)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-1]; ev.Kind != accounts.AuditRecoveryLink || ev.Email != "ana@b.c" || ev.Actor != admin.Email {
		t.Errorf("event %+v", ev)
	}
	token := tokenOf(t, linkIn(mail.Body))
	if st, err := e.svc.RecoverOptions(ctx, token); err != nil || st.Code {
		t.Fatalf("options %+v, %v: a recovery link asks no code", st, err)
	}
	_, _, added, err := e.recover(t, token, "", "k1")
	if err != nil || len(added.RecoveryCodes) != accounts.RecoveryCodeCount {
		t.Fatalf("recover %+v, %v", added, err)
	}
	if st, _ := e.svc.MFAState(ctx, ana); st.TOTP || len(st.Passkeys) != 1 || st.Passkeys[0].Name != "New phone" || st.RecoveryCodes != accounts.RecoveryCodeCount {
		t.Errorf("factors after %+v", st)
	}
	if !slices.ContainsFunc(e.repos.Events(), func(ev accounts.AuditEvent) bool {
		return ev.Kind == accounts.AuditSecondFactorsRemoved && ev.Email == "ana@b.c"
	}) {
		t.Error("removal not audited")
	}

	// Another admin may get one: it goes to their address alone.
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true)
	if err := e.svc.RecoveryLink(ctx, admin, bo.ID); err != nil {
		t.Errorf("to an admin: %v", err)
	}

	// Undelivered, it fails and leaves no link behind.
	e.mailer.Failing = true
	err = e.svc.RecoveryLink(ctx, admin, bo.ID)
	if resets, _ := e.repos.Links(); err == nil || resets != 0 {
		t.Errorf("failed send: %v, %d links", err, resets)
	}
	e.mailer.Failing = false
	e.repos.Fail["ReplaceReset"] = true
	is(t, "storage", e.svc.RecoveryLink(ctx, admin, bo.ID), accountstest.ErrStorage)
	e.repos.Fail["ReplaceReset"] = false

	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	is(t, "banned", e.svc.RecoveryLink(ctx, admin, ana.ID), accounts.ErrBannedUser)

	off := newEnv(t, false, accounts.Options[user]{})
	offAdmin := off.admin(t)
	cy, _ := off.member(t, offAdmin, "cy@b.c", "Cy")
	is(t, "email off", off.svc.RecoveryLink(ctx, offAdmin, cy.ID), accounts.ErrRecoveryNeedsEmail)
}

// A recovery link chooses a new password too: the second factors go, so no second step stands in the way.
func TestRecoveryLinkNewPassword(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Secrets: accountstest.Secrets{}})
	admin := e.admin(t)
	ana, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	e.enroll(t, anaToken)
	link, err := e.svc.CommandRecoveryLink(ctx, " Ana@b.c ")
	if err != nil {
		t.Fatal(err)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-1]; ev.Kind != accounts.AuditRecoveryLink || ev.Detail != "kipitid recovery-link" || ev.Actor != "" {
		t.Errorf("event %+v", ev)
	}
	e.repos.Fail["RemoveSecondFactors"] = true
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "a new password", "")
	is(t, "storage", err, accountstest.ErrStorage)
	e.repos.Fail["RemoveSecondFactors"] = false

	link, _ = e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	u, session, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "a new password", "")
	if err != nil || session == "" || u.MFA {
		t.Fatalf("reset %+v, %q, %v", u, session, err)
	}
	if st, _ := e.svc.MFAState(ctx, ana); st.TOTP || st.RecoveryCodes != 0 {
		t.Errorf("factors after %+v", st)
	}

	_, err = e.svc.CommandRecoveryLink(ctx, "nope")
	is(t, "not an email", err, accounts.ErrInvalidEmail)
	_, err = e.svc.CommandRecoveryLink(ctx, "nobody@b.c")
	is(t, "unknown", err, accounts.ErrNotFound)
	e.repos.Fail["ReplaceReset"] = true
	_, err = e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	is(t, "storage", err, accountstest.ErrStorage)
	e.repos.Fail["ReplaceReset"] = false
	_ = e.svc.Ban(ctx, admin, ana.ID, "spam")
	_, err = e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	is(t, "banned", err, accounts.ErrBannedUser)
}

// A recovery link that can't remove the second factors adds no passkey.
func TestRecoveryLinkStorage(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	link, _ := e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	e.repos.Fail["RemoveSecondFactors"] = true
	_, _, _, err := e.recover(t, tokenOf(t, link), "", "k1")
	is(t, "storage", err, accountstest.ErrStorage)
	if ps, _ := e.repos.ListPasskeys(ctx, ana.ID); len(ps) != 0 {
		t.Error("a passkey was added")
	}
}
