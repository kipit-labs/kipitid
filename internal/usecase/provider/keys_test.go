package provider

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// The first start makes a key, sealed as stored; later starts only check it opens.
func TestEnsureKey(t *testing.T) {
	s, repos, _ := newService(t)
	if err := s.EnsureKey(ctx); err != nil {
		t.Fatal(err)
	}
	if len(repos.keys) != 1 || repos.keys[0].Algorithm != "RS256" || !contains(string(repos.keys[0].PrivateKey[:2]), "k:") {
		t.Fatalf("keys = %+v", repos.keys)
	}
	if err := s.EnsureKey(ctx); err != nil || len(repos.keys) != 1 {
		t.Errorf("second start: %d keys, %v", len(repos.keys), err)
	}
	id, key, err := s.SigningKey(ctx)
	if err != nil || id != repos.keys[0].ID || key == nil {
		t.Fatalf("signing key = %s, %v", id, err)
	}

	// Another KIPITID_SECRET_KEY can't open it: refuse to start, saying what to do.
	other := NewService(repos, fakeCrypt{"other"}, nil, s.log)
	if err := other.EnsureKey(ctx); err == nil || !contains(err.Error(), "kipitid keys rotate") {
		t.Errorf("wrong secret key: %v", err)
	}
	repos.fail["ListSigningKeys"] = true
	if err := s.EnsureKey(ctx); err == nil {
		t.Error("storage failure ignored")
	}
	if _, _, err := s.SigningKey(ctx); err == nil {
		t.Error("storage failure ignored")
	}
	if _, err := s.PublicKeys(ctx); err == nil {
		t.Error("storage failure ignored")
	}
}

// A rotated key signs at once; the old one stays published until its tokens have expired, and always verifies
// sign-out hints.
func TestRotateKey(t *testing.T) {
	s, repos, c := newService(t)
	if _, _, err := s.SigningKey(ctx); err == nil {
		t.Error("signing without a key")
	}
	if err := s.EnsureKey(ctx); err != nil {
		t.Fatal(err)
	}
	old := repos.keys[0].ID
	c.t = c.t.Add(time.Hour)
	id, err := s.RotateKey(ctx)
	if err != nil || id == old {
		t.Fatal(id, err)
	}
	if signing, _, _ := s.SigningKey(ctx); signing != id {
		t.Errorf("signing with %s, want the new %s", signing, id)
	}
	if k := repos.audit; len(k) != 1 || k[0].Kind != domain.AuditKeyRotated || k[0].Detail != id {
		t.Errorf("audit = %+v", k)
	}
	ids := func(keys []PublicKey, err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, k := range keys {
			out = append(out, k.ID)
		}
		return out
	}
	if got := ids(s.PublicKeys(ctx)); len(got) != 2 || got[0] != id || got[1] != old {
		t.Errorf("published right after = %v", got)
	}
	c.t = c.t.Add(KeyGrace)
	if got := ids(s.PublicKeys(ctx)); len(got) != 1 || got[0] != id {
		t.Errorf("published after the grace = %v", got)
	}
	if got := ids(s.AllPublicKeys(ctx)); len(got) != 2 {
		t.Errorf("all keys = %v", got)
	}

	repos.fail["CreateSigningKey"] = true
	if _, err := s.RotateKey(ctx); err == nil {
		t.Error("storage failure ignored")
	}
	repos.keys[0].PublicKey = []byte("junk")
	if _, err := s.PublicKeys(ctx); err == nil {
		t.Error("a broken public key published")
	}
	repos.keys = append([]domain.SigningKey{{ID: "bad", PrivateKey: []byte("k:junk")}}, repos.keys...)
	if _, _, err := s.SigningKey(ctx); err == nil {
		t.Error("a broken private key signs")
	}
}
