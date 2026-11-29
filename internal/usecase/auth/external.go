package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// External providers: an admin adds OpenID Connect providers (Google, Authentik, Pocket ID…) people sign in to
// kipitid through. Identities are matched by (issuer, subject); an email is trusted only when the provider says it
// is verified, and never links an existing account: that takes being signed in to it.

const (
	maxProviderName = 40
	maxIssuer       = 512
	maxClientID     = 256
	maxClientSecret = 1024
	maxDomains      = 20
)

var (
	ErrProviderName      = domain.Coded(domain.ErrInvalid, "provider_name", fmt.Sprintf("name the provider, in at most %d characters", maxProviderName))
	ErrProviderIssuer    = domain.Coded(domain.ErrInvalid, "provider_issuer", "the issuer is an https URL, like https://auth.example.com/application/o/kipitid/")
	ErrProviderClient    = domain.Coded(domain.ErrInvalid, "provider_client", "enter the client ID and secret the provider gave")
	ErrProviderPolicy    = domain.Coded(domain.ErrInvalid, "provider_policy", "the policy is link or create")
	ErrProviderDomains   = domain.Coded(domain.ErrInvalid, "provider_domains", fmt.Sprintf("domains are names like example.com, at most %d", maxDomains))
	ErrProviderTaken     = domain.Coded(domain.ErrConflict, "provider_taken", "a provider with this issuer exists")
	ErrProviderSignInOff = domain.Coded(domain.ErrForbidden, "provider_sign_in_off", "sign-in through this provider is turned off")
	ErrProviderInUse     = domain.Coded(domain.ErrConflict, "provider_in_use", "some accounts sign in only through this provider: give them a password link first")
	ErrProvidersNeedKey  = domain.Coded(domain.ErrInvalid, "providers_need_key", "providers need KIPITID_SECRET_KEY on the server, to seal their secrets")
	// ErrProviderUnavailable is a provider that doesn't answer, or whose secret no longer opens.
	ErrProviderUnavailable = domain.Coded(domain.ErrInvalid, "provider_unavailable", "the provider can't be reached: try again later")
)

func init() {
	ErrProviderName.Params = map[string]any{"max": maxProviderName}
	ErrProviderDomains.Params = map[string]any{"max": maxDomains}
}

// ProviderInput is a provider as an admin adds it.
type ProviderInput struct {
	Name         string                `json:"name"`
	Issuer       string                `json:"issuer"`
	ClientID     string                `json:"clientId"`
	ClientSecret string                `json:"clientSecret"`
	Policy       domain.ExternalPolicy `json:"policy"`
	Domains      []string              `json:"domains"`
}

// ProviderButton is a provider as the sign-in page shows it.
type ProviderButton struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Service) Providers(ctx context.Context, me domain.User) ([]domain.ExternalProvider, error) {
	if !me.IsAdmin() {
		return nil, ErrNotAdmin
	}
	return s.repos.ListProviders(ctx)
}

// buttons are the providers to sign in with, for anyone; a failure only hides them.
func (s *Service) buttons(ctx context.Context) []ProviderButton {
	if s.opts.Secrets == nil { // no key to open their secrets: none works
		return nil
	}
	ps, err := s.repos.ListProviders(ctx)
	if err != nil {
		s.log.Error("list providers", "err", err)
		return nil
	}
	out := []ProviderButton{}
	for _, p := range ps {
		if !p.SignInOff {
			out = append(out, ProviderButton{ID: p.ID, Name: p.Name})
		}
	}
	return out
}

// AddProvider checks the issuer answers with an OpenID configuration, so a typo shows now rather than at the first
// sign-in, and stores the provider with its secret sealed.
func (s *Service) AddProvider(ctx context.Context, me domain.User, in ProviderInput) (domain.ExternalProvider, error) {
	if !me.IsAdmin() {
		return domain.ExternalProvider{}, ErrNotAdmin
	}
	if s.opts.Secrets == nil {
		return domain.ExternalProvider{}, ErrProvidersNeedKey
	}
	p, secret, err := checkProvider(in)
	if err != nil {
		return domain.ExternalProvider{}, err
	}
	if err := s.opts.Federation.Discover(ctx, p.Issuer); err != nil {
		s.log.Warn("provider discovery", "issuer", p.Issuer, "err", err)
		return domain.ExternalProvider{}, ErrProviderUnavailable
	}
	if p.ClientSecret, err = s.opts.Secrets.Seal([]byte(secret)); err != nil {
		return domain.ExternalProvider{}, err
	}
	p, err = s.repos.CreateProvider(ctx, p)
	if errors.Is(err, domain.ErrConflict) {
		return domain.ExternalProvider{}, ErrProviderTaken
	}
	if err != nil {
		return domain.ExternalProvider{}, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditProviderAdded, Actor: me.Email, Detail: p.Name})
	return p, nil
}

// checkProvider validates in and returns the provider, its secret apart.
func checkProvider(in ProviderInput) (domain.ExternalProvider, string, error) {
	p := domain.ExternalProvider{Name: strings.TrimSpace(in.Name), Issuer: strings.TrimSpace(in.Issuer),
		ClientID: strings.TrimSpace(in.ClientID), Policy: in.Policy}
	secret := strings.TrimSpace(in.ClientSecret)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > maxProviderName {
		return p, "", ErrProviderName
	}
	if !validIssuer(p.Issuer) {
		return p, "", ErrProviderIssuer
	}
	if p.ClientID == "" || secret == "" || len(p.ClientID) > maxClientID || len(secret) > maxClientSecret {
		return p, "", ErrProviderClient
	}
	switch p.Policy {
	case "", domain.ExternalLinkOnly:
		p.Policy = domain.ExternalLinkOnly
	case domain.ExternalCreate:
		for _, d := range in.Domains {
			d = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "@")
			if d == "" || slices.Contains(p.Domains, d) {
				continue
			}
			if !validDomain(d) {
				return p, "", ErrProviderDomains
			}
			p.Domains = append(p.Domains, d)
		}
		if len(p.Domains) > maxDomains {
			return p, "", ErrProviderDomains
		}
	default:
		return p, "", ErrProviderPolicy
	}
	return p, secret, nil
}

// validIssuer allows an https URL, or http on this machine only (tests, a provider beside kipitid).
func validIssuer(issuer string) bool {
	u, err := url.Parse(issuer)
	if err != nil || len(issuer) > maxIssuer || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback())
}

func validDomain(d string) bool {
	if len(d) > 253 || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") || !strings.Contains(d, ".") {
		return false
	}
	return !strings.ContainsFunc(d, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.' && r <= 0x7f
	})
}

// RemoveProvider removes a provider; the identities linked through it stay, dormant, and wake if its issuer is
// added again. Refused while an account would be left with no way to sign in.
func (s *Service) RemoveProvider(ctx context.Context, me domain.User, id string) error {
	if !me.IsAdmin() {
		return ErrNotAdmin
	}
	p, err := s.repos.DeleteProvider(ctx, id)
	if errors.Is(err, domain.ErrConflict) {
		return ErrProviderInUse
	}
	if err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditProviderRemoved, Actor: me.Email, Detail: p.Name})
	return nil
}

// SetProviderSignIn turns sign-in through a provider off (on false) or back on: off, no flow there starts or ends,
// for signing in, linking, accepting an invite or confirming, and its identities stay linked.
func (s *Service) SetProviderSignIn(ctx context.Context, me domain.User, id string, on bool) error {
	if !me.IsAdmin() {
		return ErrNotAdmin
	}
	p, err := s.repos.SetProviderSignIn(ctx, id, !on)
	if err != nil {
		return err
	}
	kind := domain.AuditProviderSignInOn
	if !on {
		kind = domain.AuditProviderSignInOff
	}
	s.record(ctx, domain.AuditEvent{Kind: kind, Actor: me.Email, Detail: p.Name})
	return nil
}
