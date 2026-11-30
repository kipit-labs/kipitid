package provider

import (
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// An mfa app gets a code only from a session that passed kipitid's second factor, a provider's sign-in alone not
// counting; it asks before the consent screen does. Other apps take any session.
func TestMFAClient(t *testing.T) {
	vault := domain.OIDCClient{ID: "vault", Profile: "oidc", MFA: true, Secrets: []string{secret}, RedirectURIs: []string{"https://vault.example.com/cb"}}
	plain := vault
	plain.ID, plain.MFA = "plain", false
	for name, c := range map[string]struct {
		client domain.OIDCClient
		amr    []string
		want   error
	}{
		"a password":                    {vault, []string{"pwd"}, ErrMFARequired},
		"a session from before amr":     {vault, nil, ErrMFARequired},
		"a provider":                    {vault, []string{"ext"}, ErrMFARequired},
		"a password and a code":         {vault, []string{"pwd", "otp", "mfa"}, ErrConsentRequired},
		"a passkey":                     {vault, []string{"hwk", "mfa"}, ErrConsentRequired},
		"a provider, then a code":       {vault, []string{"ext", "otp", "mfa"}, ErrConsentRequired},
		"a password, to an app without": {plain, []string{"pwd"}, ErrConsentRequired},
	} {
		s, repos, clk := newService(t)
		s = NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{c.client}, s.log)
		s.now = clk.now
		r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: c.client.ID, RedirectURI: c.client.RedirectURIs[0], Scopes: []string{"openid"},
			CodeChallenge: challenge}, "S256", browser)
		if err != nil {
			t.Fatal(err)
		}
		clk.t = clk.t.Add(time.Second)
		_, err = s.Complete(ctx, r.ID, browser, repos.users["u1"], domain.Session{CreatedAt: clk.t, AMR: c.amr})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
