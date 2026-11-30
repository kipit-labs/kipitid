package sqlite

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func TestTOTPAndRecoveryCodes(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	if u.MFA || u.TOTPSecret != "" {
		t.Fatalf("new user = %+v", u)
	}
	if err := s.SetTOTP(ctx, u.ID, "SECRET", []string{"h1", "h2"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetUser(ctx, u.ID)
	if got.TOTPSecret != "SECRET" || !got.MFA {
		t.Fatalf("with TOTP = %+v", got)
	}
	if err := s.UseTOTPStep(ctx, u.ID, 100); err != nil {
		t.Fatal(err)
	}
	is(t, "same step again", s.UseTOTPStep(ctx, u.ID, 100), domain.ErrConflict)
	is(t, "an earlier step", s.UseTOTPStep(ctx, u.ID, 99), domain.ErrConflict)
	if err := s.UseTOTPStep(ctx, u.ID, 101); err != nil {
		t.Fatal(err)
	}
	if err := s.UseRecoveryCode(ctx, u.ID, "h1"); err != nil {
		t.Fatal(err)
	}
	is(t, "a used code", s.UseRecoveryCode(ctx, u.ID, "h1"), domain.ErrNotFound)
	is(t, "another's code", s.UseRecoveryCode(ctx, "other", "h2"), domain.ErrNotFound)
	if n, err := s.CountRecoveryCodes(ctx, u.ID); err != nil || n != 1 {
		t.Errorf("codes left = %d, %v", n, err)
	}
	// Turning it on again starts over: new codes, steps from zero.
	if err := s.SetTOTP(ctx, u.ID, "OTHER", []string{"h3"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UseTOTPStep(ctx, u.ID, 50); err != nil {
		t.Errorf("steps kept across secrets: %v", err)
	}
	is(t, "an old code", s.UseRecoveryCode(ctx, u.ID, "h2"), domain.ErrNotFound)
	if err := s.SetTOTP(ctx, u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, u.ID); got.MFA || got.TOTPSecret != "" {
		t.Errorf("off = %+v", got)
	}
	if n, _ := s.CountRecoveryCodes(ctx, u.ID); n != 0 {
		t.Errorf("%d codes left after turning off", n)
	}
	is(t, "unknown user", s.SetTOTP(ctx, "nope", "S", nil), domain.ErrNotFound)
}

func TestPasskeys(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	other := user(t, s, "o@b.c")
	p, err := s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "Phone", CredentialID: "cred1", Credential: []byte(`{"a":1}`), Synced: true})
	if err != nil || p.ID == "" || p.CreatedAt.IsZero() || p.LastUsedAt != nil {
		t.Fatalf("created = %+v, %v", p, err)
	}
	_, err = s.CreatePasskey(ctx, domain.Passkey{UserID: other.ID, Name: "Same key", CredentialID: "cred1", Credential: []byte("{}")})
	is(t, "a credential registered twice", err, domain.ErrConflict)
	key, _ := s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "Key", CredentialID: "cred2", Credential: []byte("{}")})
	if got, _ := s.GetUser(ctx, u.ID); !got.MFA {
		t.Error("a passkey is a second factor")
	}
	if us, _ := s.ListUsers(ctx); us[0].MFA != true || us[1].MFA != false {
		t.Errorf("list = %+v", us)
	}

	if err := s.RenamePasskey(ctx, u.ID, p.ID, "Pixel"); err != nil {
		t.Fatal(err)
	}
	is(t, "rename another's", s.RenamePasskey(ctx, other.ID, p.ID, "Mine"), domain.ErrNotFound)
	at := time.Now()
	if err := s.PasskeyUsed(ctx, p.ID, []byte(`{"a":2}`), at); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPasskeyByCredentialID(ctx, "cred1")
	if err != nil || got.Name != "Pixel" || string(got.Credential) != `{"a":2}` || !got.Synced || got.LastUsedAt == nil ||
		!got.LastUsedAt.Equal(ts(at)) || got.UserID != u.ID {
		t.Fatalf("got = %+v, %v", got, err)
	}
	_, err = s.GetPasskeyByCredentialID(ctx, "nope")
	is(t, "unknown credential", err, domain.ErrNotFound)
	if list, err := s.ListPasskeys(ctx, u.ID); err != nil || len(list) != 2 || list[0].ID != p.ID || list[1].ID != key.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	_, err = s.DeletePasskey(ctx, other.ID, p.ID)
	is(t, "delete another's", err, domain.ErrNotFound)
	if gone, err := s.DeletePasskey(ctx, u.ID, p.ID); err != nil || gone.Name != "Pixel" {
		t.Fatalf("deleted = %+v, %v", gone, err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetPasskeyByCredentialID(ctx, "cred2")
	is(t, "deleted with the account", err, domain.ErrNotFound)
}

func TestSessionSignInMethods(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	exp := time.Now().Add(time.Hour)
	if err := s.CreateSession(ctx, domain.Session{ID: "a", TokenHash: "a-hash", UserID: u.ID, ExpiresAt: exp, AMR: []string{"pwd"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSession(ctx, "a-hash"); len(got.AMR) != 1 || got.AMR[0] != "pwd" || got.MFAAt != nil {
		t.Fatalf("password session = %+v", got)
	}
	at := time.Now()
	if err := s.SetSessionMFA(ctx, "a-hash", []string{"pwd", "otp", "mfa"}, at); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSession(ctx, "a-hash"); len(got.AMR) != 3 || got.AMR[1] != "otp" || got.MFAAt == nil || !got.MFAAt.Equal(ts(at)) {
		t.Fatalf("after a second factor = %+v", got)
	}
	is(t, "unknown session", s.SetSessionMFA(ctx, "nope", nil, at), domain.ErrNotFound)
	if err := s.CreateSession(ctx, domain.Session{ID: "b", TokenHash: "b-hash", UserID: u.ID, ExpiresAt: exp, AMR: []string{"swk", "mfa"}, MFAAt: &at}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSession(ctx, "b-hash"); got.AMR[0] != "swk" || got.MFAAt == nil {
		t.Errorf("passkey session = %+v", got)
	}
}

// Recovery codes live while the account has a second factor: a passkey's codes stay when TOTP goes, and go with the
// last passkey when TOTP is off.
func TestRecoveryCodesWithPasskeys(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	count := func(want int, what string) {
		t.Helper()
		if n, err := s.CountRecoveryCodes(ctx, u.ID); err != nil || n != want {
			t.Errorf("%s: %d codes, %v", what, n, err)
		}
	}
	phone, _ := s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "Phone", CredentialID: "c1", Credential: []byte("{}")})
	if added, err := s.AddRecoveryCodes(ctx, u.ID, []string{"p1", "p2"}); err != nil || !added {
		t.Fatalf("first codes: %v, %v", added, err)
	}
	if added, err := s.AddRecoveryCodes(ctx, u.ID, []string{"p3"}); err != nil || added {
		t.Errorf("codes over codes: %v, %v", added, err)
	}
	count(2, "the first passkey's")
	key, _ := s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "Key", CredentialID: "c2", Credential: []byte("{}")})
	if err := s.SetTOTP(ctx, u.ID, "SECRET", []string{"t1"}); err != nil {
		t.Fatal(err)
	}
	count(1, "TOTP's replace them")
	if err := s.SetTOTP(ctx, u.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	count(1, "TOTP off, passkeys left")
	if _, err := s.DeletePasskey(ctx, u.ID, phone.ID); err != nil {
		t.Fatal(err)
	}
	count(1, "a passkey left")
	if _, err := s.DeletePasskey(ctx, u.ID, key.ID); err != nil {
		t.Fatal(err)
	}
	count(0, "no second factor left")

	if err := s.SetTOTP(ctx, u.ID, "SECRET", []string{"t2"}); err != nil {
		t.Fatal(err)
	}
	last, _ := s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "Phone", CredentialID: "c3", Credential: []byte("{}")})
	if _, err := s.DeletePasskey(ctx, u.ID, last.ID); err != nil {
		t.Fatal(err)
	}
	count(1, "the last passkey gone, TOTP on")

	_, _ = s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "Phone", CredentialID: "c4", Credential: []byte("{}")})
	if err := s.RemoveSecondFactors(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	count(0, "all removed")
	if got, _ := s.GetUser(ctx, u.ID); got.MFA || got.TOTPSecret != "" {
		t.Errorf("after removing them all: %+v", got)
	}
	is(t, "an unknown user", s.RemoveSecondFactors(ctx, "nope"), domain.ErrNotFound)
}
