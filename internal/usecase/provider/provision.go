package provider

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Provisioning: a tool holding kipitid's environment (kipitiny) makes and deletes its apps' clients with
// KIPITID_PROVISION_SECRET, so linking an app to kipitid is one click there. Whoever has that secret could set
// KIPITID_CLIENTS already: it adds no trust. It may delete only the clients it made.

// maxFreeID is how far Provision looks for a free client ID: id, id-2… id-20.
const maxFreeID = 20

// The paths every kipit app serves, under its URL.
const (
	appRedirect = "/api/auth/oidc/callback"
	appPoke     = "/api/kipitid/poke"
)

var (
	ErrAppURL           = domain.Coded(domain.ErrInvalid, "invalid_app_url", "an app's URL is https://<host> (http on localhost only), without a path, query or fragment")
	ErrProvisionRefused = domain.Coded(domain.ErrUnauthorized, "provision_refused", "a provision call needs KIPITID_PROVISION_SECRET as its bearer token")
	ErrProvisionRequest = domain.Coded(domain.ErrInvalid, "invalid_provision_request", "a provisioned client needs a profile (kipit or oidc) and an id")
	ErrNotProvisioned   = domain.Coded(domain.ErrForbidden, "not_provisioned", "this app wasn't made by the provision API: delete it in the panel")
)

// ProvisionRequest is the client a tool asks for. A kipit app is described by its URL, every other path being the
// same in each; an oidc app by its redirect URIs. ClientID is a wish: taken, it gets ClientID-2 and on.
type ProvisionRequest struct {
	Profile                string   `json:"profile"`
	ClientID               string   `json:"clientId"`
	Name                   string   `json:"name"`
	AppURL                 string   `json:"appUrl"`
	RedirectURIs           []string `json:"redirectURIs"`
	PostLogoutRedirectURIs []string `json:"postLogoutRedirectURIs"`
	Access
}

// Access is who may sign in to an app: everyone, or restricted, admins and members of one of its groups or of the
// shared groups it lets in.
type Access struct {
	Restricted    bool     `json:"restricted"`
	AllowedGroups []string `json:"allowedGroups"`
}

// SetProvisionSecret turns the provision API on with secret (KIPITID_PROVISION_SECRET); "" leaves it off.
func (s *Service) SetProvisionSecret(secret string) { s.provisionSecret = secret }

// provisioner checks a call's secret, before anything else: off, the routes aren't there; wrong, it goes to the
// audit log.
func (s *Service) provisioner(ctx context.Context, secret string) error {
	if s.provisionSecret == "" {
		return domain.ErrNotFound
	}
	if subtle.ConstantTimeCompare([]byte(secret), []byte(s.provisionSecret)) != 1 {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditProvisionRefused, Actor: provisionActor})
		return ErrProvisionRefused
	}
	return nil
}

// provisionActor is who the audit log says made or deleted a provisioned client.
const provisionActor = "provisioner"

// Provision makes the client req asks for and returns its id and secret, shown this once.
func (s *Service) Provision(ctx context.Context, secret string, req ProvisionRequest) (string, string, error) {
	if err := s.provisioner(ctx, secret); err != nil {
		return "", "", err
	}
	c, err := provisionClient(req)
	if err != nil {
		return "", "", err
	}
	if c.ID, err = s.firstFreeID(ctx, req.ClientID); err != nil {
		return "", "", err
	}
	if err := CheckClient(c); err != nil {
		return "", "", err
	}
	if err := s.checkShared(ctx, c.AllowedGroups); err != nil {
		return "", "", err
	}
	key := newSecret()
	c.SecretHashes, c.CreatedAt, c.Provisioned = []string{hashSecret(key)}, s.now(), true
	if err := s.repos.CreateClient(ctx, c); domain.IsKind(err, domain.ErrConflict) {
		return "", "", ErrClientTaken
	} else if err != nil {
		return "", "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientCreated, Actor: provisionActor, Detail: c.ID + ": provisioned for " + hostOf(c)})
	s.reloadWorld(ctx)
	return c.ID, key, nil
}

// ProvisionedClient is the app id, as the panel shows it, for the tool to check its link still holds.
func (s *Service) ProvisionedClient(ctx context.Context, secret, id string) (AdminClient, error) {
	if err := s.provisioner(ctx, secret); err != nil {
		return AdminClient{}, err
	}
	if c, env := s.clients[id]; env {
		return adminClient(c, true), nil
	}
	c, err := s.repos.GetClient(ctx, id)
	if err != nil {
		return AdminClient{}, err
	}
	return adminClient(c, false), nil
}

// SetProvisionedAccess changes who may sign in to a client the provision API made.
func (s *Service) SetProvisionedAccess(ctx context.Context, secret, id string, access Access) (AdminClient, error) {
	if err := s.provisioner(ctx, secret); err != nil {
		return AdminClient{}, err
	}
	old, err := s.provisioned(ctx, id)
	if err != nil {
		return AdminClient{}, err
	}
	c := old
	c.Restricted, c.AllowedGroups = access.Restricted, access.AllowedGroups
	return s.update(ctx, provisionActor, old, c)
}

// ProvisionGroups are the names of the shared groups, for the tool to pick from; not who is in them.
func (s *Service) ProvisionGroups(ctx context.Context, secret string) ([]string, error) {
	if err := s.provisioner(ctx, secret); err != nil {
		return nil, err
	}
	groups, err := s.repos.ListSharedGroups(ctx)
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = g.Name
	}
	return names, err
}

// provisioned loads client id, made by the provision API, for that API to change.
func (s *Service) provisioned(ctx context.Context, id string) (domain.OIDCClient, error) {
	if _, env := s.clients[id]; env {
		return domain.OIDCClient{}, ErrNotProvisioned
	}
	c, err := s.repos.GetClient(ctx, id)
	if err == nil && !c.Provisioned {
		return domain.OIDCClient{}, ErrNotProvisioned
	}
	return c, err
}

// Unprovision deletes a client the provision API made; one already gone is no error, so the tool can retry.
func (s *Service) Unprovision(ctx context.Context, secret, id string) error {
	if err := s.provisioner(ctx, secret); err != nil {
		return err
	}
	c, err := s.provisioned(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if err := s.repos.DeleteClient(ctx, id); err != nil && !domain.IsKind(err, domain.ErrNotFound) {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientDeleted, Actor: provisionActor, Detail: id + ": provisioned for " + hostOf(c)})
	s.reloadWorld(ctx)
	return nil
}

// provisionClient is the client req describes, but its id.
func provisionClient(req ProvisionRequest) (domain.OIDCClient, error) {
	if !clientName.MatchString(req.ClientID) {
		return domain.OIDCClient{}, ErrProvisionRequest
	}
	c := domain.OIDCClient{Name: strings.TrimSpace(req.Name), Profile: req.Profile, Restricted: req.Restricted, AllowedGroups: req.AllowedGroups}
	if utf8.RuneCountInString(c.Name) > MaxClientName {
		return domain.OIDCClient{}, ErrClientNameLong
	}
	switch req.Profile {
	case "kipit":
		appURL, err := appOrigin(req.AppURL)
		if err != nil {
			return domain.OIDCClient{}, err
		}
		c.RedirectURIs, c.PostLogoutRedirectURIs, c.Poke = []string{appURL + appRedirect}, []string{appURL + "/"}, appURL+appPoke
	case "oidc":
		c.RedirectURIs, c.PostLogoutRedirectURIs = req.RedirectURIs, req.PostLogoutRedirectURIs
		if len(c.RedirectURIs) == 0 {
			return domain.OIDCClient{}, ErrProvisionRequest
		}
	default:
		return domain.OIDCClient{}, ErrProvisionRequest
	}
	return c, nil
}

// firstFreeID is id if no app has it, else id-2 and on.
func (s *Service) firstFreeID(ctx context.Context, id string) (string, error) {
	for n := 1; n <= maxFreeID; n++ {
		try := id
		if n > 1 {
			try = fmt.Sprintf("%s-%d", id, n)
		}
		if free, err := s.freeID(ctx, try); err != nil || free {
			return try, err
		}
	}
	return "", ErrClientTaken
}

// appOrigin is raw as scheme://host[:port]: https, or http on this machine, with no user, path, query or fragment.
func appOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", ErrAppURL
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLocal(u.Hostname())) {
		return "", ErrAppURL
	}
	return u.Scheme + "://" + u.Host, nil
}

// hostOf is the host the app's codes go to, as the audit log names it.
func hostOf(c domain.OIDCClient) string {
	u, _ := url.Parse(c.RedirectURIs[0])
	return u.Host
}

// freeID is whether no app has id, in KIPITID_CLIENTS or the panel.
func (s *Service) freeID(ctx context.Context, id string) (bool, error) {
	if _, env := s.clients[id]; env {
		return false, nil
	}
	_, err := s.repos.GetClient(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) {
		return true, nil
	}
	return false, err
}
