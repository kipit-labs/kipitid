package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Repos is the storage the service runs on.
type Repos interface {
	domain.UserRepository
	domain.SessionRepository
	domain.InviteRepository
	domain.ResetRepository
	domain.SignUpRepository
	domain.AuditRepository
	domain.MFARepository
	domain.ExternalRepository
	domain.BrandingRepository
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
	// World is whether a kipit app is among the clients: only then do unit and default visibility mean something.
	World bool
	// Groups lists the groups an admin may put people in (provider.Service.Groups); domain.Groups when nil.
	Groups func(ctx context.Context) ([]string, error)
}

// Service signs people up and in: the first admin, invites, sessions, passwords, and each user's own settings.
type Service struct {
	repos  Repos
	hasher domain.PasswordHasher
	// mailer is nil without a mail server: admins hand the links over instead.
	mailer domain.Mailer
	opts   Options
	log    *slog.Logger
	now    func() time.Time
	// dummyHash keeps sign-in timing the same whether or not the user exists.
	dummyHash func() string

	setupMu    sync.Mutex
	setupToken string
	// ceremonies are the passkey ceremonies under way, by ID; pending the sign-ins waiting for a second factor, by
	// their token's hash; totpSetups the TOTP secrets waiting for a first code, by user; externals the sign-ins at a
	// provider, by their state's hash.
	ceremonies *expiring[ceremony]
	externals  *expiring[externalFlow]
	pending    *expiring[pendingSignIn]
	totpSetups *expiring[string]
	// verifying counts the second-factor checks under way, by user ID (verify).
	verifyMu  sync.Mutex
	verifying map[string]int
	// bg runs what a request starts but doesn't wait for: emails.
	bg sync.WaitGroup
}

// Wait returns once the work started in the background is done, for a clean shutdown.
func (s *Service) Wait() { s.bg.Wait() }

// NewService builds the service; mailer is nil when no mail server is set.
func NewService(repos Repos, hasher domain.PasswordHasher, mailer domain.Mailer, opts Options, log *slog.Logger) *Service {
	opts.AppURL = strings.TrimRight(opts.AppURL, "/")
	if len(opts.DeviceKey) == 0 {
		opts.DeviceKey = make([]byte, 32)
		_, _ = rand.Read(opts.DeviceKey)
	}
	s := &Service{repos: repos, hasher: hasher, mailer: mailer, opts: opts, log: log, now: time.Now,
		dummyHash: sync.OnceValue(func() string {
			hash, _ := hasher.Hash("kipitid-dummy-password")
			return hash
		})}
	if opts.Now != nil {
		s.now = opts.Now
	}
	clock := func() time.Time { return s.now() }
	s.ceremonies, s.pending, s.totpSetups = newExpiring[ceremony](clock), newExpiring[pendingSignIn](clock), newExpiring[string](clock)
	s.externals = newExpiring[externalFlow](clock)
	s.verifying = map[string]int{}
	return s
}

const (
	// SessionTTL is how long a session lasts at most; IdleTTL how long it lasts unused.
	SessionTTL = 30 * 24 * time.Hour
	IdleTTL    = 7 * 24 * time.Hour
	InviteTTL  = 7 * 24 * time.Hour
	// ResetTTL is how long an emailed reset link lasts; AdminResetTTL one an admin hands out.
	ResetTTL      = time.Hour
	AdminResetTTL = 24 * time.Hour
	// resetCooldown is the least time between two reset emails to one account, so the form can't flood an inbox.
	resetCooldown = time.Minute
	// maxFailures wrong passwords within lockWindow lock an email from one network (domain.NetOf), and the current
	// password checks of an account, until the window has passed.
	maxFailures = 5
	lockWindow  = 15 * time.Minute
	// emailFailures wrong passwords within emailWindow, from anywhere, lock an email for every browser but the known
	// devices of its account (DeviceToken): spraying from many networks slows down, and the owner still gets in.
	emailFailures = 20
	emailWindow   = time.Hour
	// DeviceTTL is how long a browser stays known after a sign-in.
	DeviceTTL = 180 * 24 * time.Hour
	// touchInterval is how stale a session's last use gets before a request records it again.
	touchInterval      = 5 * time.Minute
	minPasswordLength  = 10
	maxPasswordBytes   = 72 // bcrypt ignores the rest: refuse rather than truncate
	maxNameLength      = 80
	maxUserAgentLength = 512
	// maxEmailBytes is the longest address SMTP allows; maxDetailBytes holds the longest ban reason.
	maxEmailBytes  = 254
	maxDetailBytes = 4 * maxBanReason
)

type AuthState struct {
	SetupRequired bool `json:"setupRequired"`
	// RegistrationOpen is whether the sign-up form takes new accounts.
	RegistrationOpen bool `json:"registrationOpen"`
	// EmailEnabled is whether the server sends email: without, people ask an admin for reset links.
	EmailEnabled bool `json:"emailEnabled"`
	// Passkeys is whether passkeys work here (kipitid is at a domain name); PasswordsOff whether only they do.
	Passkeys     bool `json:"passkeys"`
	PasswordsOff bool `json:"passwordsOff,omitempty"`
	// World is whether kipit apps share this kipitid: the account page shows unit and visibility only then.
	World bool `json:"world"`
	// Branding is the instance's name and accents, kipitid's own where empty.
	Branding domain.Branding `json:"branding"`
	User     *domain.User    `json:"user,omitempty"`
	// MFA lists how the sign-in waiting for its second step can finish ("totp", "passkey"), when one is.
	MFA []string `json:"mfa,omitempty"`
	// Providers are the external providers to sign in with.
	Providers []ProviderButton `json:"providers,omitempty"`
}

// EmailEnabled reports whether a mail server is set.
func (s *Service) EmailEnabled() bool { return s.mailer != nil }

// InitAuth creates the one-time token required to create the first admin, so whoever reaches a fresh instance
// first can't claim it without access to the server logs.
func (s *Service) InitAuth(ctx context.Context) error {
	n, err := s.repos.CountUsers(ctx)
	if err != nil || n > 0 {
		return err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	// One given in the environment stays out of the logs, which more people may read than the server's settings.
	if s.setupToken = s.opts.SetupToken; s.setupToken != "" {
		s.log.Warn("no admin account yet: open the app and use the setup token in KIPITID_SETUP_TOKEN")
		return nil
	}
	s.setupToken = randomToken(16)
	s.log.Warn("no admin account yet: open the app and use this setup token", "setup_token", s.setupToken)
	return nil
}

func (s *Service) AuthState(ctx context.Context, sessionToken string) (AuthState, error) {
	n, err := s.repos.CountUsers(ctx)
	if err != nil {
		return AuthState{}, err
	}
	st := AuthState{SetupRequired: n == 0, RegistrationOpen: s.opts.Registration && n > 0, EmailEnabled: s.EmailEnabled(),
		Passkeys: s.opts.Passkeys != nil, PasswordsOff: s.opts.PasswordsOff, World: s.opts.World, Branding: s.Branding(ctx)}
	if n == 0 {
		return st, nil
	}
	st.Providers = s.buttons(ctx)
	u, _, err := s.Authenticate(ctx, sessionToken)
	if errors.Is(err, domain.ErrUnauthorized) {
		return st, nil
	}
	if err != nil {
		return AuthState{}, err
	}
	st.User = &u
	return st, nil
}

// Setup creates the first admin account with a password and returns it with a session token.
func (s *Service) Setup(ctx context.Context, setupToken, email, name, username, password string) (domain.User, string, error) {
	u, token, _, err := s.setup(ctx, setupToken, email, name, username, &newAccount{password: password})
	return u, token, err
}

// SetupWithPasskey creates the first admin account with a passkey, and returns it with a session token and the
// recovery codes the passkey brought.
func (s *Service) SetupWithPasskey(ctx context.Context, setupToken, email, name, username string, p PasskeyAnswer) (domain.User, string, []string, error) {
	return s.setup(ctx, setupToken, email, name, username, &newAccount{passkey: &p})
}

func (s *Service) setup(ctx context.Context, setupToken, email, name, username string, c *newAccount) (domain.User, string, []string, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()

	if n, err := s.repos.CountUsers(ctx); err != nil {
		return domain.User{}, "", nil, err
	} else if n > 0 {
		return domain.User{}, "", nil, ErrSetupDone
	}
	if s.setupToken == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(setupToken)), []byte(s.setupToken)) != 1 {
		return domain.User{}, "", nil, ErrWrongSetupToken
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return domain.User{}, "", nil, err
	}
	u, err := s.newUser(email, name, username, c)
	if err != nil {
		return domain.User{}, "", nil, err
	}
	u.Groups = []string{domain.GroupAdmin}
	if u, err = s.repos.CreateUser(ctx, u); err != nil {
		return domain.User{}, "", nil, err
	}
	s.setupToken = ""
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSetup, Email: u.Email})
	token, codes, err := s.signedUp(ctx, &u, c)
	return u, token, codes, err
}

// Register creates an account with a password for anyone when registration is on, once the admin exists, and returns
// it with a session token; its email is unverified. A server sending email verifies it first: SignUp.
func (s *Service) Register(ctx context.Context, email, name, username, password string) (domain.User, string, error) {
	u, token, _, err := s.register(ctx, email, name, username, &newAccount{password: password})
	return u, token, err
}

// RegisterWithPasskey is Register with a passkey; the recovery codes it brought come back too.
func (s *Service) RegisterWithPasskey(ctx context.Context, email, name, username string, p PasskeyAnswer) (domain.User, string, []string, error) {
	return s.register(ctx, email, name, username, &newAccount{passkey: &p})
}

func (s *Service) register(ctx context.Context, email, name, username string, c *newAccount) (domain.User, string, []string, error) {
	if s.mailer != nil {
		return domain.User{}, "", nil, errVerifyFirst
	}
	if err := s.registrationOpen(ctx); err != nil {
		return domain.User{}, "", nil, err
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return domain.User{}, "", nil, err
	}
	if _, err := s.repos.GetUserByEmail(ctx, email); err == nil {
		return domain.User{}, "", nil, ErrEmailTaken
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", nil, err
	}
	u, err := s.newUser(email, name, username, c)
	if err != nil {
		return domain.User{}, "", nil, err
	}
	u, err = s.repos.CreateUser(ctx, u)
	if errors.Is(err, domain.ErrConflict) && !errors.Is(err, domain.ErrUsernameTaken) { // signed up twice at once
		return domain.User{}, "", nil, ErrEmailTaken
	}
	if err != nil {
		return domain.User{}, "", nil, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRegistered, Email: u.Email})
	token, codes, err := s.signedUp(ctx, &u, c)
	return u, token, codes, err
}

// hash checks a new password and hashes it.
func (s *Service) hash(password string) (string, error) {
	if err := checkPassword(password); err != nil {
		return "", err
	}
	return s.hasher.Hash(password)
}

func checkPassword(p string) error {
	if utf8.RuneCountInString(p) < minPasswordLength {
		return errPasswordShort
	}
	if len(p) > maxPasswordBytes {
		return errPasswordLong
	}
	return nil
}

// record writes a security event with the requesting client. A failure is logged, never the caller's: the
// action already happened.
func (s *Service) record(ctx context.Context, e domain.AuditEvent) {
	c := domain.ClientFrom(ctx)
	e.At, e.IP, e.Net, e.UserAgent = s.now(), truncate(c.IP, 64), truncate(domain.NetOf(c.IP), 64), truncate(c.UserAgent, maxUserAgentLength)
	// The log is kept: nothing in it grows with what a request sends.
	e.Email, e.Actor, e.Detail = truncate(e.Email, maxEmailBytes), truncate(e.Actor, maxEmailBytes), truncate(e.Detail, maxDetailBytes)
	if err := s.repos.Record(context.WithoutCancel(ctx), e); err != nil {
		s.log.Error("audit", "kind", e.Kind, "err", err)
	}
}

// normalizeEmail lowercases a bare address ("a@b.c"), refusing anything else.
func normalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > maxEmailBytes {
		return "", ErrInvalidEmail
	}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return "", ErrInvalidEmail
	}
	return email, nil
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails (crypto/rand panics on failure since Go 1.24)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
