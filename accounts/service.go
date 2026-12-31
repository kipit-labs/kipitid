package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Options are the app's: its ports and the hoster's settings. Account, Hasher and Name are required: New panics
// without them.
type Options[U any] struct {
	// Account returns the Account a user of the app embeds.
	Account func(*U) *Account
	Hasher  Hasher
	// Mailer sends the links; nil without a mail server: admins hand them over instead, and sign-ups aren't verified.
	Mailer Mailer
	// Log gets the setup token and what fails in the background; discarded when nil.
	Log *slog.Logger
	// Now is the clock, time.Now when nil.
	Now func() time.Time
	// NewID names sessions and the accounts made with a passkey; random when nil.
	NewID func() string
	// Name is the app's, in the emails and authenticator apps; Brand, when set and not "", replaces it in the emails.
	Name  string
	Brand func(ctx context.Context) string
	// Pitch follows the app's name in the invite email, by language ("en" for the others): ", one account for every
	// app" reads "You have been invited to Name, one account for every app.". None when empty.
	Pitch map[string]string
	// KeyName names, in error messages and logs, the setting holding the key Secrets seals with; "a secret key" when
	// empty.
	KeyName string
	// RecoveryCommand is how the hoster prints a recovery link on the server (CommandRecoveryLink), named to admins of
	// a server sending no email; none when empty.
	RecoveryCommand string
	// SetupToken replaces the random token the first admin needs, when set; SetupTokenName names, in the log, the
	// setting it comes from ("the settings" when empty).
	SetupToken     string
	SetupTokenName string
	// AppURL starts the links the service hands out.
	AppURL string
	// Registration lets anyone sign up once the admin exists, else only invites do.
	Registration bool
	// PasswordsOff makes the app passkey-only: no password signs in, is set or is asked for.
	PasswordsOff bool
	// AdminMFAOptional lets an admin without a second factor act as admin; one with a second factor still passes it
	// (AdminAccess). A setting of the server's alone, never of the admin pages: a stolen admin session would turn it on.
	AdminMFAOptional bool
	// Usernames has every account pick a username (Username) when it is made; else accounts have none.
	// ReservedUsernames adds the app's own names to those no one may take (admin, root, support…).
	Usernames         bool
	ReservedUsernames []string
	// Groups lists the groups an admin may put people in; only GroupAdmin when nil.
	Groups func(ctx context.Context) ([]string, error)
	// DeviceKey signs the device cookies (DeviceToken); a random one when empty, forgotten on restart.
	DeviceKey []byte
	// Passkeys runs the WebAuthn ceremonies; nil turns passkeys off.
	Passkeys WebAuthn
	// Secrets seals the TOTP secrets as stored; nil turns authenticator apps off.
	Secrets Secrets
	// AuditKinds are the kinds an admin may filter the audit log by: the module's and the app's. AuditKinds when nil.
	AuditKinds []AuditKind
	// AuditRetention is how long the audit log is kept, at least a day: DefaultAuditRetention when 0, for ever when
	// negative (KeepAudit). Older events are deleted for good, once a day.
	AuditRetention time.Duration
	// Providers keeps the outside providers an admin adds, Federation runs the protocol at them (the app's go-oidc),
	// and ProviderCallback is the path on AppURL they send the browser back to. Their flows need the three, and
	// Secrets to open the providers' client secrets.
	Providers        ProviderRepo
	Federation       Federation
	ProviderCallback string
	// AccountPage is where linking a provider, or confirming at one, ends: the account page's path, "/" when empty.
	AccountPage string
	// NeedsFresh says whether a sign-in at an outside provider from page, in the browser of sessionToken ("" for
	// none), must be a fresh one there: an app's request asking for a recent sign-in, in kipitid. Never when nil.
	NeedsFresh func(ctx context.Context, page, sessionToken string) (bool, error)
	// Home is the app's own provider (kipitid for its apps), whose sign-ins SignInHome takes; nil for none.
	Home *Provider
	// LocalOff makes the home provider the only way in: no password, passkey, setup token, sign-up, invite or reset,
	// and only the sessions it signed in hold.
	LocalOff bool
	// Kipitid is the app's kipitid world when the home provider is kipitid: its people, bans and sign-outs, and what
	// an account linked to it owes it. Nil otherwise.
	Kipitid Kipitid[U]
	// Agents keeps the AI agents connected to the app's MCP server (MCPPath); nil for an app without one, else
	// AgentScopes and AgentDocument are required. AgentScopes are the app's, what each lets an agent do ("read",
	// "write"), all asked when a client names none. AgentDocument fetches a client's metadata document
	// (accountshttp.AgentDocument): from the public internet only, as anyone signed in names its URL.
	Agents        AgentRepo
	AgentScopes   []string
	AgentDocument func(ctx context.Context, url string) ([]byte, error)
	// OnSessionsEnded is called once sessions of account userID ended here (signed out, by them or an admin, their
	// password or ways in changed, banned, deleted), maybe not all of them: an app holding something open for a session,
	// such as a WebSocket, asks CheckSession of each. It runs in the request, so it must not wait. A session that ran out
	// isn't told, nor what kipitid ended, which the app's sync writes.
	OnSessionsEnded func(ctx context.Context, userID string)
}

// Service signs people up and in: the first admin, invites, sessions, passwords, second factors. U is the app's user
// type.
type Service[U any] struct {
	repo Repo[U]
	opts Options[U]
	log  *slog.Logger
	now  func() time.Time
	// dummyHash keeps sign-in timing the same whether or not the account exists.
	dummyHash  func() string
	auditKinds []AuditKind

	setupMu    sync.Mutex
	setupToken string
	// ceremonies are the passkey ceremonies under way, by ID; pending the sign-ins waiting for a second factor, by
	// their token's hash; totpSetups the TOTP secrets waiting for a first code, by account.
	ceremonies *expiring[ceremony]
	pending    *expiring[pendingSignIn]
	totpSetups *expiring[string]
	// externals are the sign-ins at an outside provider, by their state's hash.
	externals *expiring[externalFlow]
	// emailChanges are the changes of address waiting for their link, by its token's hash; one per account.
	emailChanges *expiring[emailChange]
	// agentCodes are the codes given to agents' clients, by their hash.
	agentCodes *expiring[agentCode]
	// verifying counts the second-factor checks under way, by account ID (verify).
	verifyMu  sync.Mutex
	verifying map[string]int
	// pruned is when the audit log was last pruned, under pruneMu.
	pruneMu sync.Mutex
	pruned  time.Time
	// bg runs what a request starts but doesn't wait for: emails.
	bg sync.WaitGroup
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
	// maxFailures wrong passwords within lockWindow lock an email from one network (NetOf), and the current password
	// checks of an account, until the window has passed.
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
	maxUserAgentLength = 512
	// maxEmailBytes is the longest address SMTP allows; maxDetailBytes holds the longest ban reason.
	maxEmailBytes  = 254
	maxDetailBytes = 4 * MaxBanReason
)

// New builds the service on repo; it panics on a missing required option, a programmer error caught at startup.
func New[U any](repo Repo[U], opts Options[U]) *Service[U] {
	switch {
	case repo == nil:
		panic("accounts.New: no Repo")
	case opts.Account == nil:
		panic("accounts.New: Options.Account is required: it returns the Account the app's user type embeds")
	case opts.Hasher == nil:
		panic("accounts.New: Options.Hasher is required: the app's password hashing")
	case strings.TrimSpace(opts.Name) == "":
		panic("accounts.New: Options.Name is required: the app's name, in the emails and authenticator apps")
	case opts.Agents != nil && (len(opts.AgentScopes) == 0 || opts.AgentDocument == nil):
		panic("accounts.New: Options.Agents needs AgentScopes and AgentDocument")
	case opts.AuditRetention > 0 && opts.AuditRetention < pruneInterval: // days given as a plain number, say
		panic("accounts.New: Options.AuditRetention is under a day: it deletes the audit log, give it in time.Hour")
	}
	opts.AppURL = strings.TrimRight(opts.AppURL, "/")
	if len(opts.DeviceKey) == 0 {
		opts.DeviceKey = make([]byte, 32)
		_, _ = rand.Read(opts.DeviceKey)
	}
	if opts.AuditRetention == 0 {
		opts.AuditRetention = DefaultAuditRetention
	}
	if opts.NewID == nil {
		opts.NewID = func() string { return randomToken(16) }
	}
	s := &Service[U]{repo: repo, opts: opts, log: opts.Log, now: opts.Now, auditKinds: opts.AuditKinds,
		dummyHash: sync.OnceValue(func() string {
			hash, _ := opts.Hasher.Hash("dummy-password")
			return hash
		})}
	if s.log == nil {
		s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.auditKinds == nil {
		s.auditKinds = AuditKinds
	}
	clock := func() time.Time { return s.now() }
	s.ceremonies, s.pending, s.totpSetups = newExpiring[ceremony](clock), newExpiring[pendingSignIn](clock), newExpiring[string](clock)
	s.externals, s.agentCodes = newExpiring[externalFlow](clock), newExpiring[agentCode](clock)
	s.emailChanges = newExpiring[emailChange](clock)
	s.verifying = map[string]int{}
	return s
}

func (s *Service[U]) acct(u *U) *Account { return s.opts.Account(u) }

// Account is the Account u embeds (Options.Account), for code generic over U.
func (s *Service[U]) Account(u *U) *Account { return s.acct(u) }

// Wait returns once the work started in the background is done, for a clean shutdown.
func (s *Service[U]) Wait() { s.bg.Wait() }

// background runs f after the request, logging its failure.
func (s *Service[U]) background(what string, f func() error) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		if err := f(); err != nil {
			s.log.Error(what, "err", err)
		}
	}()
}

// localOff refuses the app's own ways in when the home provider is the only one.
func (s *Service[U]) localOff() error {
	if s.opts.LocalOff {
		return ErrLocalLoginOff
	}
	return nil
}

// EmailEnabled reports whether a mail server is set.
func (s *Service[U]) EmailEnabled() bool { return s.opts.Mailer != nil }

func (s *Service[U]) State(ctx context.Context, sessionToken string) (State[U], error) {
	n, err := s.repo.CountUsers(ctx)
	if err != nil {
		return State[U]{}, err
	}
	local := !s.opts.LocalOff
	st := State[U]{SetupRequired: n == 0 && local, RegistrationOpen: s.opts.Registration && n > 0 && local, EmailEnabled: s.EmailEnabled(),
		Passkeys: s.opts.Passkeys != nil && local, PasswordsOff: s.opts.PasswordsOff, LocalOff: !local}
	if st.SetupRequired {
		return st, nil
	}
	u, sess, err := s.Authenticate(ctx, sessionToken)
	if errors.Is(err, ErrUnauthorized) {
		return st, nil
	}
	if err != nil {
		return State[U]{}, err
	}
	st.User = &u
	if st.AtProvider, err = s.homeOnly(ctx, s.acct(&u).ID); err != nil {
		return State[U]{}, err
	}
	st.AtKipitid = st.AtProvider && s.opts.Kipitid != nil
	var denied *Error
	if err := s.AdminAccess(u, sess); !errors.Is(err, ErrNotAdmin) && errors.As(err, &denied) {
		st.AdminAccess = denied.Code
	}
	st.AdminMFAOptional = s.opts.AdminMFAOptional && s.acct(&u).IsAdmin()
	return st, nil
}

// InitAuth creates the one-time token required to create the first admin, so whoever reaches a fresh app first
// can't claim it without access to the server logs. An app that left kipitid and is set up with it again connects here:
// call it before the first sync, and not from a command.
func (s *Service[U]) InitAuth(ctx context.Context) error {
	if s.opts.AdminMFAOptional {
		s.log.Warn("admins need no second factor here: the password of one without is all it takes to act as admin")
	}
	if err := s.rejoin(ctx); err != nil {
		return err
	}
	if s.opts.LocalOff { // admins come from the home provider's groups
		return nil
	}
	n, err := s.repo.CountUsers(ctx)
	if err != nil || n > 0 {
		return err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	// One given in the settings stays out of the logs, which more people may read than the server's settings.
	if s.setupToken = s.opts.SetupToken; s.setupToken != "" {
		from := s.opts.SetupTokenName
		if from == "" {
			from = "the settings"
		}
		s.log.Warn("no admin account yet: open the app and use the setup token in " + from)
		return nil
	}
	s.setupToken = randomToken(16)
	s.log.Warn("no admin account yet: open the app and use this setup token", "setup_token", s.setupToken)
	return nil
}

// Setup creates the first admin account with a password and returns it with a session token.
func (s *Service[U]) Setup(ctx context.Context, setupToken, email, name, username, password string) (U, string, error) {
	u, token, _, err := s.setup(ctx, setupToken, email, name, username, &newAccount{password: password})
	return u, token, err
}

// SetupWithPasskey creates the first admin account with a passkey, and returns it with a session token and the
// recovery codes the passkey brought.
func (s *Service[U]) SetupWithPasskey(ctx context.Context, setupToken, email, name, username string, p PasskeyAnswer) (U, string, []string, error) {
	return s.setup(ctx, setupToken, email, name, username, &newAccount{passkey: &p})
}

func (s *Service[U]) setup(ctx context.Context, setupToken, email, name, username string, c *newAccount) (U, string, []string, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", nil, err
	}
	var none U
	s.setupMu.Lock()
	defer s.setupMu.Unlock()

	if n, err := s.repo.CountUsers(ctx); err != nil {
		return none, "", nil, err
	} else if n > 0 {
		return none, "", nil, ErrSetupDone
	}
	if s.setupToken == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(setupToken)), []byte(s.setupToken)) != 1 {
		return none, "", nil, ErrWrongSetupToken
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return none, "", nil, err
	}
	u, err := s.newUser(email, name, username, c)
	if err != nil {
		return none, "", nil, err
	}
	s.acct(&u).Groups = []string{GroupAdmin}
	if u, err = s.repo.CreateUser(ctx, u); err != nil {
		return none, "", nil, err
	}
	s.setupToken = ""
	s.Record(ctx, AuditEvent{Kind: AuditSetup, Email: s.acct(&u).Email})
	token, codes, err := s.signedUp(ctx, &u, c)
	return u, token, codes, err
}

// Register creates an account with a password for anyone when registration is on, once the admin exists, and returns
// it with a session token; its email is unverified. A server sending email verifies it first: SignUp.
func (s *Service[U]) Register(ctx context.Context, email, name, username, password string) (U, string, error) {
	u, token, _, err := s.register(ctx, email, name, username, &newAccount{password: password})
	return u, token, err
}

// RegisterWithPasskey is Register with a passkey; the recovery codes it brought come back too.
func (s *Service[U]) RegisterWithPasskey(ctx context.Context, email, name, username string, p PasskeyAnswer) (U, string, []string, error) {
	return s.register(ctx, email, name, username, &newAccount{passkey: &p})
}

func (s *Service[U]) register(ctx context.Context, email, name, username string, c *newAccount) (U, string, []string, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", nil, err
	}
	var none U
	if s.opts.Mailer != nil {
		return none, "", nil, errVerifyFirst
	}
	if err := s.registrationOpen(ctx); err != nil {
		return none, "", nil, err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return none, "", nil, err
	}
	if _, err := s.repo.GetUserByEmail(ctx, email); err == nil {
		return none, "", nil, ErrEmailTaken
	} else if !errors.Is(err, ErrNotFound) {
		return none, "", nil, err
	}
	u, err := s.newUser(email, name, username, c)
	if err != nil {
		return none, "", nil, err
	}
	u, err = s.repo.CreateUser(ctx, u)
	if errors.Is(err, ErrConflict) && !errors.Is(err, ErrUsernameTaken) { // signed up twice at once
		return none, "", nil, ErrEmailTaken
	}
	if err != nil {
		return none, "", nil, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRegistered, Email: s.acct(&u).Email})
	token, codes, err := s.signedUp(ctx, &u, c)
	return u, token, codes, err
}

// hash checks a new password and hashes it.
func (s *Service[U]) hash(password string) (string, error) {
	if err := checkPassword(password); err != nil {
		return "", err
	}
	return s.opts.Hasher.Hash(password)
}

func checkPassword(p string) error {
	if utf8.RuneCountInString(p) < MinPassword {
		return errPasswordShort
	}
	if len(p) > MaxPasswordBytes {
		return errPasswordLong
	}
	return nil
}

// NormalizeEmail lowercases a bare address ("a@b.c"), refusing anything else (ErrInvalidEmail).
func NormalizeEmail(email string) (string, error) {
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

// HashToken is how a token (session, invite, reset, sign-up) is stored: its SHA-256, in hex.
func HashToken(token string) string {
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
