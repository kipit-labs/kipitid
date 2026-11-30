package auth

import (
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Ana lost her passkey and her recovery codes. The admin emails her a recovery link: it removes every second factor
// she had and adds the passkey she makes now, with new codes; the admin never sees it.
func TestRecoveryLink(t *testing.T) {
	e := newEnv(t, true, Options{Passkeys: &fakeWebAuthn{}, Secrets: fakeSecrets{}})
	admin := e.admin(t)
	ana, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	e.enroll(t, anaToken)
	e.addPasskey(t, anaToken, "lost", "Phone")

	is(t, "a member", e.svc.RecoveryLink(ctx, ana, admin.ID), ErrNotAdmin)
	is(t, "oneself", e.svc.RecoveryLink(ctx, admin, admin.ID), ErrSelf)
	is(t, "unknown", e.svc.RecoveryLink(ctx, admin, "nope"), domain.ErrNotFound)
	if err := e.svc.RecoveryLink(ctx, admin, ana.ID); err != nil {
		t.Fatal(err)
	}
	mail := e.mailer.sent[len(e.mailer.sent)-1]
	if mail.to != "ana@b.c" || mail.subject != "Get back into your kipitid account" {
		t.Fatalf("mail %+v", mail)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditRecoveryLink || ev.Email != "ana@b.c" || ev.Actor != admin.Email {
		t.Errorf("event %+v", ev)
	}
	token := tokenOf(t, linkIn(mail.body))
	if st, err := e.svc.RecoverOptions(ctx, token); err != nil || st.Code {
		t.Fatalf("options %+v, %v: a recovery link asks no code", st, err)
	}
	_, _, added, err := e.recover(t, token, "", "k1")
	if err != nil || len(added.RecoveryCodes) != recoveryCodeCount {
		t.Fatalf("recover %+v, %v", added, err)
	}
	if st, _ := e.svc.MFAState(ctx, ana); st.TOTP || len(st.Passkeys) != 1 || st.Passkeys[0].Name != "New phone" || st.RecoveryCodes != recoveryCodeCount {
		t.Errorf("factors after %+v", st)
	}
	if !slices.ContainsFunc(e.repos.audit, func(ev domain.AuditEvent) bool {
		return ev.Kind == domain.AuditSecondFactorsRemoved && ev.Email == "ana@b.c"
	}) {
		t.Error("removal not audited")
	}

	// Another admin may get one: it goes to their address alone.
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, true)
	if err := e.svc.RecoveryLink(ctx, admin, bo.ID); err != nil {
		t.Errorf("to an admin: %v", err)
	}

	// Undelivered, it fails and leaves no link behind.
	e.mailer.failing = true
	if err := e.svc.RecoveryLink(ctx, admin, bo.ID); err == nil || len(e.repos.resets) != 0 {
		t.Errorf("failed send: %v, %d links", err, len(e.repos.resets))
	}
	e.mailer.failing = false
	e.repos.fail["ReplaceReset"] = true
	is(t, "storage", e.svc.RecoveryLink(ctx, admin, bo.ID), errStorage)
	delete(e.repos.fail, "ReplaceReset")

	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	is(t, "banned", e.svc.RecoveryLink(ctx, admin, ana.ID), ErrBannedUser)

	off := newEnv(t, false, Options{})
	offAdmin := off.admin(t)
	cy, _ := off.member(t, offAdmin, "cy@b.c", "Cy")
	is(t, "email off", off.svc.RecoveryLink(ctx, offAdmin, cy.ID), ErrRecoveryNeedsEmail)
}

// A recovery link chooses a new password too: the second factors go, so no second step stands in the way.
func TestRecoveryLinkNewPassword(t *testing.T) {
	e := newEnv(t, false, Options{Secrets: fakeSecrets{}})
	admin := e.admin(t)
	ana, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	e.enroll(t, anaToken)
	link, err := e.svc.CommandRecoveryLink(ctx, " Ana@b.c ")
	if err != nil {
		t.Fatal(err)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditRecoveryLink || ev.Detail != "kipitid recovery-link" || ev.Actor != "" {
		t.Errorf("event %+v", ev)
	}
	e.repos.fail["RemoveSecondFactors"] = true
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "a new password")
	is(t, "storage", err, errStorage)
	delete(e.repos.fail, "RemoveSecondFactors")

	link, _ = e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	u, session, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "a new password")
	if err != nil || session == "" || u.MFA {
		t.Fatalf("reset %+v, %q, %v", u, session, err)
	}
	if st, _ := e.svc.MFAState(ctx, ana); st.TOTP || st.RecoveryCodes != 0 {
		t.Errorf("factors after %+v", st)
	}

	_, err = e.svc.CommandRecoveryLink(ctx, "nope")
	is(t, "not an email", err, ErrInvalidEmail)
	_, err = e.svc.CommandRecoveryLink(ctx, "nobody@b.c")
	is(t, "unknown", err, domain.ErrNotFound)
	e.repos.fail["ReplaceReset"] = true
	_, err = e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	is(t, "storage", err, errStorage)
	delete(e.repos.fail, "ReplaceReset")
	_ = e.svc.Ban(ctx, admin, ana.ID, "spam")
	_, err = e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	is(t, "banned", err, ErrBannedUser)
}

// A recovery link that can't remove the second factors adds no passkey.
func TestRecoveryLinkStorage(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	link, _ := e.svc.CommandRecoveryLink(ctx, "ana@b.c")
	e.repos.fail["RemoveSecondFactors"] = true
	_, _, _, err := e.recover(t, tokenOf(t, link), "", "k1")
	is(t, "storage", err, errStorage)
	if e.repos.hasPasskey(ana.ID) {
		t.Error("a passkey was added")
	}
}
