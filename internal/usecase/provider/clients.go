package provider

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	ErrClientTaken  = domain.Coded(domain.ErrConflict, "client_taken", "an app already has this id")
	ErrEnvClient    = domain.Coded(domain.ErrForbidden, "env_client", "this app is set in KIPITID_CLIENTS: change it there")
	ErrPublicClient = domain.Coded(domain.ErrInvalid, "public_client", "a public app has no secret")
)

// AdminClient is an app as the admin panel shows it: never a secret.
type AdminClient struct {
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	Profile                string   `json:"profile"`
	URL                    string   `json:"url"`
	RedirectURIs           []string `json:"redirectURIs"`
	PostLogoutRedirectURIs []string `json:"postLogoutRedirectURIs"`
	Groups                 []string `json:"groups"`
	SkipConsent            bool     `json:"skipConsent"`
	MFA                    bool     `json:"mfa"`
	Restricted             bool     `json:"restricted"`
	// AllowedGroups are the shared groups a restricted app lets in.
	AllowedGroups []string `json:"allowedGroups"`
	Public        bool     `json:"public"`
	Poke          string   `json:"poke"`
	// Env is an app set in KIPITID_CLIENTS: the panel shows it, never changes it.
	Env bool `json:"env"`
	// Provisioned is an app made by the provision API (kipitiny), which may delete it.
	Provisioned bool `json:"provisioned"`
	// NoBlocks is a kipit app whose version doesn't know blocks (people.Service.Unaware).
	NoBlocks bool `json:"noBlocks"`
	// Theme is a kipit app wearing this server's theme (SetTheme). Like NoBlocks, only the list says.
	Theme bool `json:"theme"`
	// Calls are the kipit apps this one may call as the people signed in to it (SetCall); only the list says.
	Calls []AppCall `json:"calls"`
	// Logo is the hash of the logo an admin gave it, "" without one; only the list says.
	Logo string `json:"logo,omitempty"`
	// Secrets is how many secrets work: two during a rotation.
	Secrets   int        `json:"secrets"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
}

// ClientSettings is what an admin sets of an app made in the panel; its id is set once, when made.
type ClientSettings struct {
	Name string `json:"name"`
	// URL is the page the app opens on; "" is its first post-logout web page.
	URL                    string   `json:"url"`
	RedirectURIs           []string `json:"redirectURIs"`
	PostLogoutRedirectURIs []string `json:"postLogoutRedirectURIs"`
	Groups                 []string `json:"groups"`
	SkipConsent            bool     `json:"skipConsent"`
	MFA                    bool     `json:"mfa"`
	Restricted             bool     `json:"restricted"`
	// AllowedGroups are the shared groups a restricted app lets in.
	AllowedGroups []string `json:"allowedGroups"`
	// Public is set when the app is made, for good: a secret can't be added or taken away later.
	Public bool `json:"public"`
	// Poke is a kipit app's poke URL; an oidc app has none.
	Poke string `json:"poke"`
}

func (set ClientSettings) apply(c domain.OIDCClient) domain.OIDCClient {
	c.Name, c.RedirectURIs, c.PostLogoutRedirectURIs, c.Groups = strings.TrimSpace(set.Name), set.RedirectURIs, set.PostLogoutRedirectURIs, set.Groups
	c.SkipConsent, c.MFA, c.Restricted, c.Poke = set.SkipConsent, set.MFA, set.Restricted, strings.TrimSpace(set.Poke)
	c.AllowedGroups, c.URL = set.AllowedGroups, strings.TrimSpace(set.URL)
	return c
}

func adminClient(c domain.OIDCClient, env bool) AdminClient {
	a := AdminClient{Calls: []AppCall{}, ID: c.ID, Name: c.DisplayName(), URL: c.URL, Profile: cmp.Or(c.Profile, "kipit"), RedirectURIs: orEmpty(c.RedirectURIs),
		PostLogoutRedirectURIs: orEmpty(c.PostLogoutRedirectURIs), Groups: orEmpty(c.Groups), SkipConsent: c.SkipConsent, MFA: c.MFA,
		Restricted: c.Restricted, AllowedGroups: orEmpty(c.AllowedGroups), Public: c.Public, Poke: c.Poke, Env: env, Provisioned: c.Provisioned, Secrets: len(c.Secrets) + len(c.SecretHashes)}
	if !c.CreatedAt.IsZero() {
		a.CreatedAt = &c.CreatedAt
	}
	return a
}

// AdminClients lists every app for an admin: those of KIPITID_CLIENTS, then those made in the panel, by id.
func (s *Service) AdminClients(ctx context.Context, me domain.User) ([]AdminClient, error) {
	if !me.IsAdmin() {
		return nil, domain.ErrNotAdmin
	}
	panel, err := s.repos.ListClients(ctx)
	if err != nil {
		return nil, err
	}
	themed, err := s.repos.ListThemed(ctx)
	if err != nil {
		return nil, err
	}
	logos, err := s.repos.ListClientLogos(ctx)
	if err != nil {
		return nil, err
	}
	calls, err := s.repos.ListAppCalls(ctx)
	if err != nil {
		return nil, err
	}
	out := []AdminClient{}
	for _, id := range slices.Sorted(maps.Keys(s.clients)) {
		out = append(out, adminClient(s.clients[id], true))
	}
	for _, c := range panel {
		out = append(out, adminClient(c, false))
	}
	for i := range out {
		for _, c := range calls {
			if c.Caller == out[i].ID {
				out[i].Calls = append(out[i].Calls, AppCall{App: c.Callee, Write: c.Write, Full: c.Full})
			}
		}
		out[i].Theme, out[i].Logo = slices.Contains(themed, out[i].ID), logos[out[i].ID]
	}
	return out, nil
}

// Groups are the groups an admin may put people in: admin, the shared ones, then those the apps declare, wherever they are set.
func (s *Service) Groups(ctx context.Context) ([]string, error) {
	clients, err := s.AllClients(ctx)
	if err != nil {
		return nil, err
	}
	shared, err := s.repos.ListSharedGroups(ctx)
	return Groups(shared, clients), err
}

// CreateClient makes an oidc app with id and returns it with its secret, shown this once: kipitid keeps its hash. A
// public app has none.
func (s *Service) CreateClient(ctx context.Context, me domain.User, id string, set ClientSettings) (AdminClient, string, error) {
	if !me.IsAdmin() {
		return AdminClient{}, "", domain.ErrNotAdmin
	}
	c := set.apply(domain.OIDCClient{ID: id, Profile: "oidc", Public: set.Public, CreatedAt: s.now()})
	if err := CheckClient(c); err != nil {
		return AdminClient{}, "", err
	}
	if err := s.checkShared(ctx, c.AllowedGroups); err != nil {
		return AdminClient{}, "", err
	}
	if _, env := s.clients[id]; env {
		return AdminClient{}, "", ErrClientTaken
	}
	var secret string
	if !c.Public {
		secret = newSecret()
		c.SecretHashes = []string{hashSecret(secret)}
	}
	if err := s.repos.CreateClient(ctx, c); domain.IsKind(err, domain.ErrConflict) {
		return AdminClient{}, "", ErrClientTaken
	} else if err != nil {
		return AdminClient{}, "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientCreated, Actor: me.Email, Detail: id})
	return adminClient(c, false), secret, nil
}

// UpdateClient sets an app made in the panel.
func (s *Service) UpdateClient(ctx context.Context, me domain.User, id string, set ClientSettings) (AdminClient, error) {
	old, err := s.panelClient(ctx, me, id)
	if err != nil {
		return AdminClient{}, err
	}
	return s.update(ctx, me.Email, old, set.apply(old))
}

// update checks and stores c, old changed by actor; the audit log says what changed.
func (s *Service) update(ctx context.Context, actor string, old, c domain.OIDCClient) (AdminClient, error) {
	if err := CheckClient(c); err != nil {
		return AdminClient{}, err
	}
	if err := s.checkShared(ctx, c.AllowedGroups); err != nil {
		return AdminClient{}, err
	}
	if err := s.repos.UpdateClient(ctx, c); err != nil {
		return AdminClient{}, err
	}
	if changed := changes(old, c); changed != "" {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientUpdated, Actor: actor, Detail: c.ID + ": " + changed})
	}
	return adminClient(c, false), nil
}

// RotateClientSecret gives an app made in the panel a new secret, shown this once; its last one keeps working until
// EndClientRotation, so the app can switch without a gap.
func (s *Service) RotateClientSecret(ctx context.Context, me domain.User, id string) (string, error) {
	c, err := s.panelClient(ctx, me, id)
	if err != nil {
		return "", err
	}
	if c.Public {
		return "", ErrPublicClient
	}
	secret := newSecret()
	c.SecretHashes = []string{hashSecret(secret), c.SecretHashes[0]}
	if err := s.repos.UpdateClient(ctx, c); err != nil {
		return "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientSecretRotated, Actor: me.Email, Detail: id})
	return secret, nil
}

// EndClientRotation stops the app's old secret once it uses the new one.
func (s *Service) EndClientRotation(ctx context.Context, me domain.User, id string) error {
	c, err := s.panelClient(ctx, me, id)
	if err != nil || len(c.SecretHashes) < 2 {
		return err
	}
	c.SecretHashes = c.SecretHashes[:1]
	if err := s.repos.UpdateClient(ctx, c); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientUpdated, Actor: me.Email, Detail: id + ": old secret off"})
	return nil
}

// DeleteClient deletes an app made in the panel, with every grant people gave it and its sign-ins in progress.
func (s *Service) DeleteClient(ctx context.Context, me domain.User, id string) error {
	if _, err := s.panelClient(ctx, me, id); err != nil {
		return err
	}
	if err := s.repos.DeleteClient(ctx, id); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientDeleted, Actor: me.Email, Detail: id})
	s.reloadWorld(ctx)
	return nil
}

// reloadWorld follows a change of the panel's apps: the deleted one may have been its last kipit app. A failure only
// logs, the change being made: World keeps its last value until the next change or restart.
func (s *Service) reloadWorld(ctx context.Context) {
	if err := s.LoadWorld(ctx); err != nil && s.log != nil {
		s.log.Error("read the panel's apps: World may be stale", "err", err)
	}
}

// panelClient loads app id, made in the panel, for an admin to change.
func (s *Service) panelClient(ctx context.Context, me domain.User, id string) (domain.OIDCClient, error) {
	if !me.IsAdmin() {
		return domain.OIDCClient{}, domain.ErrNotAdmin
	}
	if _, env := s.clients[id]; env {
		return domain.OIDCClient{}, ErrEnvClient
	}
	return s.repos.GetClient(ctx, id)
}

// changes names what differs from old to c, for the audit log.
func changes(old, c domain.OIDCClient) string {
	var out []string
	for name, same := range map[string]bool{
		"name":                   old.Name == c.Name,
		"redirectURIs":           slices.Equal(old.RedirectURIs, c.RedirectURIs),
		"postLogoutRedirectURIs": slices.Equal(old.PostLogoutRedirectURIs, c.PostLogoutRedirectURIs),
		"groups":                 slices.Equal(old.Groups, c.Groups),
		"allowedGroups":          slices.Equal(old.AllowedGroups, c.AllowedGroups),
		"poke":                   old.Poke == c.Poke,
		"url":                    old.URL == c.URL,
	} {
		if !same {
			out = append(out, name)
		}
	}
	for name, on := range map[string][2]bool{"skipConsent": {old.SkipConsent, c.SkipConsent}, "mfa": {old.MFA, c.MFA}, "restricted": {old.Restricted, c.Restricted}} {
		if on[0] != on[1] {
			out = append(out, name+" "+onOff(on[1]))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// orEmpty is l, [] rather than null in JSON.
func orEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// newSecret is a client secret: 32 random bytes, 43 characters.
func newSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}
