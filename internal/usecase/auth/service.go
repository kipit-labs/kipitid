package auth

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// Repos is the storage the service runs on: the accounts module's, and kipitid's own beside it.
type Repos interface {
	accounts.Repo[domain.User]
	// UpdateProfile saves u's name, language, unit and visibility.
	UpdateProfile(ctx context.Context, u domain.User) error
	domain.ExternalRepository
	domain.BrandingRepository
	domain.PictureRepository
	// GetAuthRequest reads an app's sign-in request, for how recent a sign-in it wants (provider owns the rest).
	GetAuthRequest(ctx context.Context, id string) (domain.AuthRequest, error)
}

// Options are the hoster's settings.
type Options struct {
	// SetupToken replaces the random token the first admin needs, when set.
	SetupToken string
	// AppURL starts the links the service hands out.
	AppURL string
	// Registration lets anyone sign up once the admin exists, else only invites do.
	Registration bool
	// PasswordsOff makes the instance passkey-only: no password signs in, is set or is asked for.
	PasswordsOff bool
	// AdminMFAOptional lets admins without a second factor act as admins.
	AdminMFAOptional bool
	// AuditRetention is how long the audit log is kept (accounts.Options.AuditRetention).
	AuditRetention time.Duration
	// DeviceKey signs the device cookies (DeviceToken); a random one when empty, forgotten on restart.
	DeviceKey []byte
	// Passkeys runs the WebAuthn ceremonies; nil turns passkeys off (kipitid isn't at a domain name).
	Passkeys domain.WebAuthn
	// Now is the clock, time.Now when nil.
	Now func() time.Time
	// Secrets seals the TOTP secrets and the providers' client secrets as stored (KIPITID_SECRET_KEY); nil turns
	// authenticator apps off, and adding providers.
	Secrets domain.Encryption
	// Federation signs people in at external providers.
	Federation domain.Federation
	// Pictures keeps the people's pictures (KIPITID_S3_*); nil turns them off.
	Pictures domain.PictureStore
	// World is whether a kipit app is among the clients: only then do unit and default visibility mean something.
	// Asked each time, as a kipit app made in the panel or provisioned turns it on. Nil is never.
	World func() bool
	// Groups lists the groups an admin may put people in (provider.Service.Groups); domain.Groups when nil.
	Groups func(ctx context.Context) ([]string, error)
}

// Service is kipitid's accounts: the accounts module's rules (the first admin, invites, sessions, passwords, second
// factors), and what only kipitid has: outside providers, branding, the apps' groups, each user's kipit settings.
type Service struct {
	*accounts.Service[domain.User]
	repos Repos
	opts  Options
	log   *slog.Logger
	now   func() time.Time
}

// NewService builds the service; mailer is nil when no mail server is set.
func NewService(repos Repos, hasher domain.PasswordHasher, mailer domain.Mailer, opts Options, log *slog.Logger) *Service {
	opts.AppURL = strings.TrimRight(opts.AppURL, "/")
	s := &Service{repos: repos, opts: opts, log: log, now: time.Now}
	if opts.Now != nil {
		s.now = opts.Now
	}
	s.Service = accounts.New[domain.User](repos, accounts.Options[domain.User]{Account: domain.Account, Hasher: hasher,
		Mailer: mailer, Log: log, Now: s.now, NewID: ids.New, Name: DefaultBrandName, Brand: s.brandName,
		SetupToken: opts.SetupToken, SetupTokenName: "KIPITID_SETUP_TOKEN", KeyName: "KIPITID_SECRET_KEY",
		RecoveryCommand: "kipitid recovery-link", Pitch: pitch, AppURL: opts.AppURL, Registration: opts.Registration, PasswordsOff: opts.PasswordsOff,
		AdminMFAOptional: opts.AdminMFAOptional, AuditRetention: opts.AuditRetention,
		Usernames: true, ReservedUsernames: []string{"kipitid", "kipit"}, Groups: s.groups, DeviceKey: opts.DeviceKey, Passkeys: opts.Passkeys, Secrets: opts.Secrets,
		AuditKinds: domain.AuditKinds, Providers: repos, Federation: opts.Federation, ProviderCallback: ExternalCallbackPath, AccountPage: "/account",
		NeedsFresh: s.needsFresh})
	return s
}

// pitch is what kipitid is, in its invites.
var pitch = map[string]string{"en": ", one account for every kipit-labs app", "fr": ", un seul compte pour toutes les applis kipit-labs"}

type AuthState struct {
	accounts.State[domain.User]
	// World is whether kipit apps share this kipitid: the account page shows unit and visibility only then.
	World bool `json:"world"`
	// Branding is the instance's name and accents, kipitid's own where empty.
	Branding domain.Branding `json:"branding"`
	// Pictures is whether people can have a picture.
	Pictures bool `json:"pictures"`
	// Providers are the external providers to sign in with.
	Providers []ProviderButton `json:"providers,omitempty"`
}

func (s *Service) AuthState(ctx context.Context, sessionToken string) (AuthState, error) {
	st, err := s.State(ctx, sessionToken)
	if err != nil {
		return AuthState{}, err
	}
	return s.WithKipitid(ctx, st), nil
}

// WithKipitid is the module's state with what kipitid adds: whether apps share it, its branding, its providers.
func (s *Service) WithKipitid(ctx context.Context, st accounts.State[domain.User]) AuthState {
	out := AuthState{State: st, World: s.opts.World != nil && s.opts.World(), Branding: s.Branding(ctx), Pictures: s.opts.Pictures != nil}
	if !st.SetupRequired {
		out.Providers = s.buttons(ctx)
	}
	return out
}
