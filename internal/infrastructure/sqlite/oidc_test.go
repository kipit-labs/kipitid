package sqlite

import (
	"bytes"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func authRequest(id string, at time.Time) domain.AuthRequest {
	return domain.AuthRequest{ID: id, ClientID: "trek", RedirectURI: "https://trek.example.com/cb", State: "st", Nonce: "n",
		Scopes: []string{"openid", "email"}, CodeChallenge: "ch", CreatedAt: at}
}

// A request is completed once, gets one code, and its code works once.
func TestAuthRequests(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	at := time.Now().UTC().Truncate(time.Microsecond)
	if err := s.CreateAuthRequest(ctx, authRequest("r1", at)); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAuthRequest(ctx, "r1")
	if err != nil || got.ClientID != "trek" || !slices.Equal(got.Scopes, []string{"openid", "email"}) || got.UserID != "" ||
		!got.AuthTime.IsZero() || got.CodeHash != "" || !got.CreatedAt.Equal(at) || got.Nonce != "n" || got.State != "st" {
		t.Fatalf("request = %+v, %v", got, err)
	}
	_, err = s.GetAuthRequest(ctx, "nope")
	is(t, "unknown", err, domain.ErrNotFound)
	hour := time.Hour
	fresh := authRequest("r2", at)
	fresh.PromptNone, fresh.PromptConsent, fresh.MaxAge = true, true, &hour
	if err := s.CreateAuthRequest(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetAuthRequest(ctx, "r2"); err != nil || !got.PromptNone || !got.PromptConsent || got.MaxAge == nil || *got.MaxAge != hour {
		t.Errorf("prompt and max_age = %+v, %v", got, err)
	}
	if got.PromptNone || got.PromptConsent || got.MaxAge != nil {
		t.Errorf("no prompt nor max_age = %+v", got)
	}

	is(t, "code before sign-in", s.SaveAuthCode(ctx, "r1", "h", at), domain.ErrNotFound)
	is(t, "complete unknown", s.CompleteAuthRequest(ctx, "nope", u.ID, "s1", at, nil), domain.ErrNotFound)
	if err := s.CompleteAuthRequest(ctx, "r1", u.ID, "s1", at, []string{"pwd", "otp"}); err != nil {
		t.Fatal(err)
	}
	is(t, "complete twice", s.CompleteAuthRequest(ctx, "r1", u.ID, "s1", at, nil), domain.ErrNotFound)
	if err := s.SaveAuthCode(ctx, "r1", "hash", at); err != nil {
		t.Fatal(err)
	}
	is(t, "second code", s.SaveAuthCode(ctx, "r1", "other", at), domain.ErrNotFound)

	got, err = s.ConsumeAuthCode(ctx, "hash")
	if err != nil || got.ID != "r1" || got.UserID != u.ID || !slices.Equal(got.AMR, []string{"pwd", "otp"}) || !got.AuthTime.Equal(at) ||
		!got.CodeAt.Equal(at) || got.CodeChallenge != "ch" || got.SessionID != "s1" {
		t.Fatalf("consumed = %+v, %v", got, err)
	}
	_, err = s.ConsumeAuthCode(ctx, "hash")
	is(t, "replayed code", err, domain.ErrNotFound)
	_, err = s.GetAuthRequest(ctx, "r1")
	is(t, "after the exchange", err, domain.ErrNotFound)
}

// Two exchanges of one code at once: exactly one gets the request.
func TestConsumeAuthCodeOnce(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	now := time.Now()
	if err := s.CreateAuthRequest(ctx, authRequest("r1", now)); err != nil {
		t.Fatal(err)
	}
	_ = s.CompleteAuthRequest(ctx, "r1", u.ID, "s1", now, nil)
	_ = s.SaveAuthCode(ctx, "r1", "hash", now)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 8 {
		wg.Go(func() {
			if _, err := s.ConsumeAuthCode(ctx, "hash"); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d exchanges won", won)
	}
}

func TestAuthRequestsCleanUp(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	now := time.Now()
	for id, at := range map[string]time.Time{"old": now.Add(-time.Hour), "new": now, "gone": now} {
		if err := s.CreateAuthRequest(ctx, authRequest(id, at)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteAuthRequestsBefore(ctx, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, err := s.GetAuthRequest(ctx, "old")
	is(t, "old request", err, domain.ErrNotFound)
	if n, err := s.CountAuthRequests(ctx); err != nil || n != 2 {
		t.Errorf("left after the clean-up: %d, %v", n, err)
	}
	if err := s.DeleteAuthRequest(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetAuthRequest(ctx, "gone")
	is(t, "deleted request", err, domain.ErrNotFound)

	// A deleted account takes its requests along.
	if err := s.CompleteAuthRequest(ctx, "new", u.ID, "s1", now, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetAuthRequest(ctx, "new")
	is(t, "request of a deleted user", err, domain.ErrNotFound)
}

func TestSigningKeys(t *testing.T) {
	s := newStore(t)
	if keys, err := s.ListSigningKeys(ctx); err != nil || len(keys) != 0 {
		t.Fatalf("no keys = %v, %v", keys, err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	for i, id := range []string{"k1", "k2"} {
		k := domain.SigningKey{ID: id, Algorithm: "RS256", PublicKey: []byte("pub" + id), PrivateKey: []byte{0, 1, byte(i)},
			CreatedAt: now.Add(time.Duration(i) * time.Hour)}
		if err := s.CreateSigningKey(ctx, k); err != nil {
			t.Fatal(err)
		}
	}
	is(t, "same id", s.CreateSigningKey(ctx, domain.SigningKey{ID: "k1", Algorithm: "RS256", PublicKey: []byte{1},
		PrivateKey: []byte{1}, CreatedAt: now}), domain.ErrConflict)
	keys, err := s.ListSigningKeys(ctx)
	if err != nil || len(keys) != 2 || keys[0].ID != "k2" || keys[1].ID != "k1" || !bytes.Equal(keys[0].PrivateKey, []byte{0, 1, 1}) ||
		string(keys[1].PublicKey) != "pubk1" || keys[0].Algorithm != "RS256" || !keys[1].CreatedAt.Equal(now) {
		t.Errorf("keys = %+v, %v", keys, err)
	}
}
