package accounts_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// An invite is the word of an admin: it stops working once whoever made it no longer is one.
func TestInviteDiesWithItsAdmin(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true)
	inv, _ := e.svc.CreateInvite(ctx, e.get(t, bo.ID), "cy@b.c", false)
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, false)
	_, _, err := e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Cy", fresh(), pw)
	is(t, "maker no longer admin", err, accounts.ErrInvalidInvite)
}

func TestInvites(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, err := e.svc.CreateInvite(ctx, admin, "nope", false)
	is(t, "bad email", err, accounts.ErrInvalidEmail)
	_, err = e.svc.CreateInvite(ctx, admin, "admin@example.com", false)
	is(t, "taken", err, accounts.ErrEmailTaken)
	inv, err := e.svc.CreateInvite(ctx, admin, " Ana@B.c", true)
	if err != nil || inv.Email != "ana@b.c" || inv.EmailSent || inv.Emailed || !strings.Contains(inv.Link, "/invite#token=") {
		t.Fatalf("invite = %+v, %v", inv, err)
	}
	if list, _ := e.svc.ListInvites(ctx, admin); len(list) != 1 || list[0].ID != inv.ID {
		t.Fatalf("invites = %+v", list)
	}
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", fresh(), "short")
	is(t, "short password", err, accounts.ErrPasswordShort)
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", "", pw)
	is(t, "no username", err, accounts.ErrInvalidUsername)
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", admin.Username, pw)
	is(t, "the admin's username", err, accounts.ErrUsernameTaken)
	ana, token, err := e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), " Ana ", "Ana", pw)
	if err != nil || ana.Email != "ana@b.c" || ana.Name != "Ana" || ana.Username != "ana" || ana.IsAdmin() || token == "" || ana.EmailVerifiedAt != nil {
		t.Fatalf("accept = %+v, %v", ana, err)
	}
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Eve", fresh(), pw)
	is(t, "twice", err, accounts.ErrInvalidInvite)
	if list, _ := e.svc.ListInvites(ctx, admin); len(list) != 0 {
		t.Errorf("used invite listed: %+v", list)
	}

	_, err = e.svc.CreateInvite(ctx, ana, "bo@b.c", false)
	is(t, "member invites", err, accounts.ErrNotAdmin)
	_, err = e.svc.ListInvites(ctx, ana)
	is(t, "member lists", err, accounts.ErrNotAdmin)
	is(t, "member revokes", e.svc.DeleteInvite(ctx, ana, inv.ID), accounts.ErrNotAdmin)

	bo, _ := e.svc.CreateInvite(ctx, admin, "bo@b.c", false)
	if err := e.svc.DeleteInvite(ctx, admin, bo.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, bo.Link), "Bo", fresh(), pw)
	is(t, "revoked", err, accounts.ErrInvalidInvite)

	cy, _ := e.svc.CreateInvite(ctx, admin, "cy@b.c", false)
	e.clock.Advance(accounts.InviteTTL)
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, cy.Link), "Cy", fresh(), pw)
	is(t, "expired", err, accounts.ErrInvalidInvite)

	// Two invites for one email: the second to be used finds the email taken.
	d1, _ := e.svc.CreateInvite(ctx, admin, "di@b.c", false)
	d2, _ := e.svc.CreateInvite(ctx, admin, "di@b.c", false)
	e.member(t, admin, "ed@b.c", "Ed")
	if _, _, err := e.svc.AcceptInvite(ctx, tokenOf(t, d1.Link), "Di", fresh(), pw); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, d2.Link), "Di", fresh(), pw)
	is(t, "email taken since", err, accounts.ErrEmailTaken)
}

// With a mail server, an invite goes by email in the inviting admin's language; a failed send still gives the link.
func TestInviteEmail(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{})
	admin := e.admin(t)
	admin.Language = "fr"
	inv, err := e.svc.CreateInvite(ctx, admin, "ana@b.c", true)
	if err != nil || !inv.EmailSent || len(e.mailer.Sent) != 1 {
		t.Fatalf("invite = %+v, %v, sent %v", inv, err, e.mailer.Sent)
	}
	if m := e.mailer.Sent[0]; m.To != "ana@b.c" || m.Subject != "Vous êtes invité sur kipitid" || !strings.Contains(m.Body, inv.Link) {
		t.Errorf("mail = %+v", m)
	}
	if inv, _ := e.svc.CreateInvite(ctx, admin, "bo@b.c", false); inv.EmailSent {
		t.Error("emailed without send")
	}
	e.mailer.Failing = true
	inv, err = e.svc.CreateInvite(ctx, admin, "cy@b.c", true)
	if err != nil || inv.EmailSent || inv.Link == "" {
		t.Errorf("failed send = %+v, %v", inv, err)
	}
}

// An invite that went out by email verifies the email it is accepted with; the same invite's link, copied, doesn't.
func TestInviteEmailedVerifies(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{})
	admin := e.admin(t)
	inv, err := e.svc.CreateInvite(ctx, admin, "ana@b.c", true)
	if err != nil || !inv.EmailSent || !inv.Emailed {
		t.Fatalf("emailed invite = %+v, %v", inv, err)
	}
	ana, _, err := e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", fresh(), pw)
	if err != nil || ana.EmailVerifiedAt == nil {
		t.Fatalf("accepted = %+v, %v", ana, err)
	}
	copied, _ := e.svc.CreateInvite(ctx, admin, "bo@b.c", false)
	if bo, _, err := e.svc.AcceptInvite(ctx, tokenOf(t, copied.Link), "Bo", fresh(), pw); err != nil || bo.EmailVerifiedAt != nil {
		t.Errorf("a copied link verified %+v, %v", bo, err)
	}
	e.repos.Fail["MarkInviteEmailed"] = true
	_, err = e.svc.CreateInvite(ctx, admin, "cy@b.c", true)
	is(t, "MarkInviteEmailed failing", err, accountstest.ErrStorage)
}

// An invite's page learns its email from the token alone, and every invite it can't accept answers alike.
func TestPreviewInvite(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	invite := func(maker user, email string) accounts.InviteLink {
		inv, err := e.svc.CreateInvite(ctx, maker, email, false)
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}
	expired := invite(admin, "ex@b.c")
	e.clock.Advance(accounts.InviteTTL)
	live, used, revoked, taken := invite(admin, "ana@b.c"), invite(admin, "bo@b.c"), invite(admin, "cy@b.c"), invite(admin, "ed@b.c")
	bo, _, err := e.svc.AcceptInvite(ctx, tokenOf(t, used.Link), "Bo", fresh(), pw)
	if err != nil {
		t.Fatal(err)
	}
	_ = e.svc.DeleteInvite(ctx, admin, revoked.ID)
	e.member(t, admin, "ed@b.c", "Ed")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true)
	demoted := invite(e.get(t, bo.ID), "gi@b.c")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, false)

	for _, c := range []struct {
		name, token, email string
		err                error
	}{
		{"unknown", "nope", "", accounts.ErrInvalidInvite},
		{"empty", "", "", accounts.ErrInvalidInvite},
		{"expired", tokenOf(t, expired.Link), "", accounts.ErrInvalidInvite},
		{"used", tokenOf(t, used.Link), "", accounts.ErrInvalidInvite},
		{"revoked", tokenOf(t, revoked.Link), "", accounts.ErrInvalidInvite},
		{"maker no longer admin", tokenOf(t, demoted.Link), "", accounts.ErrInvalidInvite},
		{"email taken since", tokenOf(t, taken.Link), "", accounts.ErrEmailTaken},
		{"live", tokenOf(t, live.Link), "ana@b.c", nil},
	} {
		n := len(e.repos.Events())
		email, err := e.svc.PreviewInvite(ctx, c.token)
		if email != c.email || !errors.Is(err, c.err) {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, email, err, c.email, c.err)
		}
		evs := e.repos.Events()
		if opened := len(evs) > n; opened != (c.err == nil) {
			t.Errorf("%s: audited %v", c.name, opened)
		} else if opened && (evs[len(evs)-1].Kind != accounts.AuditInviteOpened || evs[len(evs)-1].Email != c.email) {
			t.Errorf("%s: audit %+v", c.name, evs[len(evs)-1])
		}
	}
	// Opened again (a reload, or a leaked link opened over and over): the same answer, audited once.
	n := len(e.repos.Events())
	if email, err := e.svc.PreviewInvite(ctx, tokenOf(t, live.Link)); email != "ana@b.c" || err != nil || len(e.repos.Events()) != n {
		t.Errorf("opened again: %q, %v, %d new audit rows", email, err, len(e.repos.Events())-n)
	}

	unopened := invite(admin, "hu@b.c")
	for _, method := range []string{"GetInvite", "GetUserByEmail", "OpenInvite"} {
		e.repos.Fail[method] = true
		if _, err := e.svc.PreviewInvite(ctx, tokenOf(t, unopened.Link)); !errors.Is(err, accountstest.ErrStorage) {
			t.Errorf("%s down: %v", method, err)
		}
		e.repos.Fail[method] = false
	}
}
