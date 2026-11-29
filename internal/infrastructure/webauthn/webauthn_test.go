package webauthn

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
)

const origin = "https://id.example.com"

func register(t *testing.T, p *Passkeys, a *webauthntest.Authenticator, u domain.User, existing []domain.Passkey) domain.Passkey {
	t.Helper()
	opts, state, err := p.BeginRegistration(u, existing)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Create(opts)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := p.FinishRegistration(u, existing, state, res)
	if err != nil {
		t.Fatal(err)
	}
	pk.ID = "pk-" + pk.CredentialID[:4]
	return pk
}

// login runs a sign-in ceremony with a: by any passkey of the site for userID "", else by one of passkeys.
func login(t *testing.T, p *Passkeys, a *webauthntest.Authenticator, userID string, passkeys []domain.Passkey,
	find func(string, string) ([]domain.Passkey, error)) (domain.Passkey, error) {
	t.Helper()
	opts, state, err := p.BeginLogin(userID, passkeys)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Get(opts)
	if err != nil {
		t.Fatal(err)
	}
	return p.FinishLogin(state, res, find)
}

func TestCeremonies(t *testing.T) {
	p, err := New(origin + "/")
	if err != nil {
		t.Fatal(err)
	}
	ana := domain.User{ID: "01ANA", Email: "ana@example.com", Name: "Ana"}
	phone := &webauthntest.Authenticator{Origin: origin, Synced: true}
	key := &webauthntest.Authenticator{Origin: origin}

	first := register(t, p, phone, ana, nil)
	if first.UserID != ana.ID || first.CredentialID == "" || len(first.Credential) == 0 || !first.Synced || first.AMR() != "swk" {
		t.Fatalf("passkey = %+v", first)
	}
	second := register(t, p, key, ana, []domain.Passkey{first})
	if second.Synced || second.AMR() != "hwk" {
		t.Errorf("a hardware key = %+v", second)
	}
	// The options ask for a discoverable key the device verifies its holder for, and not one Ana has already.
	opts, _, _ := p.BeginRegistration(ana, []domain.Passkey{first})
	var o struct {
		PublicKey struct {
			RP                     struct{ ID string }
			AuthenticatorSelection struct{ ResidentKey, UserVerification string }
			ExcludeCredentials     []struct{ ID string }
		}
	}
	if err := json.Unmarshal(opts, &o); err != nil || o.PublicKey.RP.ID != "id.example.com" ||
		o.PublicKey.AuthenticatorSelection.ResidentKey != "required" || o.PublicKey.AuthenticatorSelection.UserVerification != "required" ||
		len(o.PublicKey.ExcludeCredentials) != 1 || o.PublicKey.ExcludeCredentials[0].ID != first.CredentialID {
		t.Errorf("registration options = %s", opts)
	}

	stored := map[string]domain.Passkey{first.CredentialID: first, second.CredentialID: second}
	find := func(credentialID, userID string) ([]domain.Passkey, error) {
		if p, ok := stored[credentialID]; !ok || p.UserID != userID {
			return nil, domain.ErrNotFound
		}
		return []domain.Passkey{first, second}, nil
	}
	used, err := login(t, p, phone, "", nil, find)
	if err != nil || used.ID != first.ID || string(used.Credential) == string(first.Credential) {
		t.Fatalf("discoverable sign-in: %+v, %v", used, err)
	}
	if used, err := login(t, p, key, ana.ID, []domain.Passkey{first, second}, find); err != nil || used.ID != second.ID {
		t.Fatalf("second factor: %+v, %v", used, err)
	}
	_, err = login(t, p, phone, "", nil, func(string, string) ([]domain.Passkey, error) { return nil, domain.ErrNotFound })
	if !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("an unknown passkey: %v", err)
	}

	// Another site's page can't use the challenge, nor can a state be replayed with another answer.
	evil := &webauthntest.Authenticator{Origin: "https://evil.example.com"}
	_, state, _ := p.BeginRegistration(ana, nil)
	opts, _, _ = p.BeginRegistration(ana, nil)
	if res, _ := evil.Create(opts); res != nil {
		if _, err := p.FinishRegistration(ana, nil, state, res); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("another origin's registration: %v", err)
		}
	}
	if _, err := p.FinishRegistration(ana, nil, state, []byte("{}")); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("a malformed response: %v", err)
	}
	if _, err := p.FinishLogin([]byte("{"), nil, find); err == nil {
		t.Error("a broken state passed")
	}
}

func TestNeedsADomain(t *testing.T) {
	for _, u := range []string{"http://localhost:8080", "https://id.example.com"} {
		if _, err := New(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	if _, err := New("http://192.168.1.10:8080"); err == nil || !strings.Contains(err.Error(), "domain name") {
		t.Errorf("an IP address: %v", err)
	}
}
