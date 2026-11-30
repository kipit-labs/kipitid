package sqlite

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// A refresh token is kept whole and swapped once: of two uses, one wins. Its family starts only from a session still
// there, outlives the session running out, ends with the session signed out, every session but the one kept, the
// grant, the client or the user, and expired tokens go.
func TestRefreshTokens(t *testing.T) {
	s := newStore(t)
	at := time.Now().UTC().Truncate(time.Microsecond)
	ana, bo := user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	for _, sess := range []domain.Session{{ID: "s1", TokenHash: "s1-hash", UserID: ana.ID}, {ID: "s2", TokenHash: "s2-hash", UserID: ana.ID},
		{ID: "s9", TokenHash: "s9-hash", UserID: ana.ID}, {ID: "s-gone", TokenHash: "s-gone-hash", UserID: ana.ID},
		{ID: "s3", TokenHash: "s3-hash", UserID: bo.ID}, {ID: "s4", TokenHash: "s4-hash", UserID: bo.ID}} {
		sess.ExpiresAt = at.Add(time.Hour)
		if err := s.CreateSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}
	token := func(id, user, client, session string) domain.RefreshToken {
		return domain.RefreshToken{ID: id, TokenHash: "h-" + id, Family: id, UserID: user, ClientID: client, SessionID: session,
			Scopes: []string{"openid", "offline_access"}, AMR: []string{"pwd"}, AuthTime: at, CreatedAt: at, ExpiresAt: at.Add(time.Hour)}
	}
	for _, r := range []domain.RefreshToken{token("t1", ana.ID, "photos", "s1"), token("t2", ana.ID, "photos", "s2"), token("t3", ana.ID, "notes", "s2"),
		token("t4", bo.ID, "photos", "s3")} {
		if err := s.CreateRefreshToken(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	is(t, "its session signed out", s.CreateRefreshToken(ctx, token("t0", ana.ID, "photos", "s-unknown")), domain.ErrNotFound)
	if _, err := s.GetRefreshToken(ctx, "h-t0"); err == nil {
		t.Error("a family started from a session signed out")
	}
	got, err := s.GetRefreshToken(ctx, "h-t1")
	if err != nil || got.ID != "t1" || got.Family != "t1" || got.UserID != ana.ID || got.ClientID != "photos" || got.SessionID != "s1" ||
		!slices.Equal(got.Scopes, []string{"openid", "offline_access"}) || !slices.Equal(got.AMR, []string{"pwd"}) || !got.AuthTime.Equal(at) ||
		!got.ExpiresAt.Equal(at.Add(time.Hour)) || got.UsedAt != nil {
		t.Fatalf("t1 = %+v, %v", got, err)
	}
	_, err = s.GetRefreshToken(ctx, "nope")
	is(t, "unknown", err, domain.ErrNotFound)

	next := token("t1b", ana.ID, "photos", "s1")
	next.Family = "t1"
	if err := s.RotateRefreshToken(ctx, "t1", at, next); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetRefreshToken(ctx, "h-t1"); got.UsedAt == nil || !got.UsedAt.Equal(at) {
		t.Errorf("used t1 = %+v", got)
	}
	again := token("t1c", ana.ID, "photos", "s1")
	is(t, "a second use", s.RotateRefreshToken(ctx, "t1", at, again), domain.ErrNotFound)
	if _, err := s.GetRefreshToken(ctx, "h-t1c"); err == nil {
		t.Error("the losing use stored its token")
	}

	if err := s.DeleteRefreshFamily(ctx, "notes", "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetRefreshToken(ctx, "h-t1b"); err != nil {
		t.Errorf("another app's family call ended it: %v", err)
	}
	if err := s.DeleteRefreshFamily(ctx, "photos", "t1"); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"h-t1", "h-t1b"} {
		_, err := s.GetRefreshToken(ctx, h)
		is(t, "the family ended: "+h, err, domain.ErrNotFound)
	}

	if err := s.SaveGrant(ctx, domain.Grant{UserID: ana.ID, ClientID: "notes", Scopes: []string{"openid"}, At: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteGrant(ctx, ana.ID, "notes"); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetRefreshToken(ctx, "h-t3")
	is(t, "its grant deleted", err, domain.ErrNotFound)

	// Ana signs out everywhere but session s9, from which no token came: t2 goes (s2 signed out), t6 too (its session
	// ran out before, which ended nothing); Bo's stays.
	if err := s.CreateRefreshToken(ctx, token("t6", ana.ID, "photos", "s-gone")); err != nil {
		t.Fatal(err)
	}
	if err := s.ExpireSession(ctx, "s-gone-hash"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetRefreshToken(ctx, "h-t6"); err != nil {
		t.Errorf("its session ran out: %v", err)
	}
	if err := s.DeleteUserSessions(ctx, ana.ID, "s9-hash"); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"h-t2", "h-t6"} {
		_, err = s.GetRefreshToken(ctx, h)
		is(t, "signed out everywhere else: "+h, err, domain.ErrNotFound)
	}
	if err := s.CreateRefreshToken(ctx, token("t7", ana.ID, "photos", "s9")); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUserSessions(ctx, ana.ID, "s9-hash"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetRefreshToken(ctx, "h-t7"); err != nil {
		t.Errorf("the kept session's: %v", err)
	}
	if _, err := s.GetRefreshToken(ctx, "h-t4"); err != nil {
		t.Fatalf("another person's: %v", err)
	}

	if err := s.DeleteSession(ctx, "s3-hash"); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetRefreshToken(ctx, "h-t4")
	is(t, "its session signed out", err, domain.ErrNotFound)
	if err := s.CreateRefreshToken(ctx, token("t4b", bo.ID, "photos", "s4")); err != nil {
		t.Fatal(err)
	}

	expired := token("t5", bo.ID, "photos", "s4")
	expired.ExpiresAt = at.Add(-time.Second)
	if err := s.CreateRefreshToken(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteExpiredRefreshTokens(ctx, at); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetRefreshToken(ctx, "h-t5")
	is(t, "expired", err, domain.ErrNotFound)
	if err := s.DeleteUser(ctx, bo.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetRefreshToken(ctx, "h-t4b")
	is(t, "its user deleted", err, domain.ErrNotFound)
}
