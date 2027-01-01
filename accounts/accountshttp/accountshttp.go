// Package accountshttp serves the account routes every app shares, on the rules of accounts: sign-up and sign-in,
// sessions, second factors, passkeys, resets, invites, the account page and the admin's user management, with the
// session cookie, the CSRF check, the per-network limiters and the client's IP they need. Protect puts the app's own
// routes behind the same session check. The error JSON and the /api/me body stay the app's (Options).
package accountshttp

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// Service is what Mount serves: a *accounts.Service[U], or an app's service embedding one and adding its own rules
// (kipitid's, whose FinishExternal lands back in the app that sent the browser).
type Service[U any] interface {
	Account(u *U) *accounts.Account
	State(ctx context.Context, sessionToken string) (accounts.State[U], error)
	Authenticate(ctx context.Context, token string) (U, accounts.Session, error)
	AuthenticatePass(ctx context.Context, id accounts.Identity) (U, accounts.Session, error)
	AdminAccess(me U, sess accounts.Session) error
	DeviceToken(userID string) string
	EmailEnabled() bool

	Setup(ctx context.Context, setupToken, email, name, username, password string) (U, string, error)
	SetupWithPasskey(ctx context.Context, setupToken, email, name, username string, p accounts.PasskeyAnswer) (U, string, []string, error)
	Login(ctx context.Context, email, password, device string) (U, string, error)
	Logout(ctx context.Context, token string) error
	Register(ctx context.Context, email, name, username, password string) (U, string, error)
	RegisterWithPasskey(ctx context.Context, email, name, username string, p accounts.PasskeyAnswer) (U, string, []string, error)
	SignUp(ctx context.Context, email, name, username, password, language string) error
	VerifySignUp(ctx context.Context, token string) (U, string, error)
	VerifySignUpWithPasskey(ctx context.Context, token string, p accounts.PasskeyAnswer) (U, string, []string, error)
	PreviewInvite(ctx context.Context, token string) (string, error)
	AcceptInvite(ctx context.Context, token, name, username, password string) (U, string, error)
	AcceptInviteWithPasskey(ctx context.Context, token, name, username string, p accounts.PasskeyAnswer) (U, string, []string, error)
	RequestPasswordReset(ctx context.Context, email string) error
	ResetPassword(ctx context.Context, token, password, email string) (U, string, error)
	RecoverOptions(ctx context.Context, token string) (accounts.RecoveryStart, error)
	RecoverWithPasskey(ctx context.Context, token, code, email, ceremonyID, name string, response []byte) (U, string, accounts.NewPasskey, error)

	PendingMethods(ctx context.Context, token string) []string
	ForgetSignIn(token string)
	SecondStepOptions(ctx context.Context, token string) (accounts.Ceremony, error)
	FinishSignIn(ctx context.Context, token string, p accounts.Proof) (U, string, error)
	SignInOptions() (accounts.Ceremony, error)
	PasskeySignIn(ctx context.Context, ceremonyID string, response []byte) (U, string, error)
	NewAccountOptions(label, name string) (accounts.Ceremony, error)

	SetUsername(ctx context.Context, me U, raw string) (U, error)
	DeleteMe(ctx context.Context, me U, sess accounts.Session, password string) error
	ChangeEmail(ctx context.Context, me U, sess accounts.Session, email, password string) (u U, verify bool, err error)
	ConfirmEmail(ctx context.Context, me U, token string) (U, error)
	ChangePassword(ctx context.Context, me U, current accounts.Session, old, password string) error
	Sessions(ctx context.Context, me U, current accounts.Session) ([]accounts.SessionView, error)
	RevokeSession(ctx context.Context, me U, current accounts.Session, id string) error
	RevokeOtherSessions(ctx context.Context, me U, current accounts.Session) error
	MFAState(ctx context.Context, me U) (accounts.MFAState, error)
	StepUp(ctx context.Context, me U, sess accounts.Session, p accounts.Proof) error
	StepUpOptions(ctx context.Context, me U) (accounts.Ceremony, error)
	BeginTOTP(ctx context.Context, me U, sess accounts.Session, password string) (accounts.TOTPSetup, error)
	EnableTOTP(ctx context.Context, me U, sess accounts.Session, code string) ([]string, error)
	DisableTOTP(ctx context.Context, me U, sess accounts.Session, password, code string) error
	PasskeyOptions(ctx context.Context, me U, sess accounts.Session, password string) (accounts.Ceremony, error)
	AddPasskey(ctx context.Context, me U, sess accounts.Session, ceremonyID, name string, response []byte) (accounts.NewPasskey, error)
	RenamePasskey(ctx context.Context, me U, sess accounts.Session, id, name string) error
	DeletePasskey(ctx context.Context, me U, sess accounts.Session, id, password string) error

	StartExternal(ctx context.Context, providerID, page, sessionToken string) (accounts.ExternalStart, error)
	StartExternalInvite(ctx context.Context, providerID, token, name, username string) (accounts.ExternalStart, error)
	StartLink(ctx context.Context, me U, sess accounts.Session, providerID, password string) (accounts.ExternalStart, error)
	StartConfirm(ctx context.Context, me U, sess accounts.Session, providerID string) (accounts.ExternalStart, error)
	FinishExternal(ctx context.Context, cookieState string, response url.Values) (accounts.ExternalDone[U], error)
	Identities(ctx context.Context, me U) (accounts.Identities, error)
	Unlink(ctx context.Context, me U, sess accounts.Session, id, password string) error
	SignInHome(ctx context.Context, id accounts.Identity) (U, string, error)
	LinkHome(ctx context.Context, id accounts.Identity, password, device string) (U, string, error)
	LinkHomeOptions() (accounts.Ceremony, error)
	LinkHomePasskeys(ctx context.Context, id accounts.Identity) (bool, error)
	LinkHomeWithPasskey(ctx context.Context, id accounts.Identity, ceremonyID string, response []byte) (U, string, error)

	Users(ctx context.Context, me U) ([]U, error)
	DeleteUser(ctx context.Context, me U, id string) error
	UserSessions(ctx context.Context, me U, id string) ([]accounts.SessionView, error)
	RevokeUserSession(ctx context.Context, me U, id, sid string) error
	RevokeUserSessions(ctx context.Context, me U, id string) error
	PasswordLink(ctx context.Context, me U, id string) (link string, emailed bool, err error)
	RecoveryLink(ctx context.Context, me U, id string) error
	Ban(ctx context.Context, me U, id, reason string) error
	Unban(ctx context.Context, me U, id string) error
	AdminGroups(ctx context.Context, me U) ([]string, error)
	SetGroup(ctx context.Context, me U, id, group string, member bool) error
	ListInvites(ctx context.Context, me U) ([]accounts.Invite, error)
	CreateInvite(ctx context.Context, me U, email string, send bool) (accounts.InviteLink, error)
	DeleteInvite(ctx context.Context, me U, id string) error
	Audit(ctx context.Context, me U, q accounts.AuditQuery) ([]accounts.AuditEvent, error)

	AgentIssuer() (issuer string, scopes []string)
	AgentConsent(ctx context.Context, r accounts.AgentRequest) (accounts.AgentConsent, error)
	AnswerAgent(ctx context.Context, me U, r accounts.AgentRequest, granted []string) (string, error)
	AgentToken(ctx context.Context, r accounts.AgentTokenRequest) (accounts.AgentTokens, error)
	AuthenticateAgent(ctx context.Context, token string) (U, accounts.Agent, error)
	Agents(ctx context.Context, me U) ([]accounts.Agent, error)
	DisconnectAgent(ctx context.Context, me U, id string) error
}

// Options are the app's. Cookie is required: Mount panics without it. The app's U is sent whole, to its owner (the
// sign-ins, GET /api/me, the auth state) and to admins (GET /api/admin/users): every private field of U needs
// `json:"-"`, which accountstest.NoSecrets checks in the app's tests.
type Options[U any] struct {
	// Cookie starts the cookies' names: <Cookie>_session, _device (a browser its user signed in on), _mfa (a sign-in
	// waiting for its second step), _external (a sign-in at an outside provider).
	Cookie string
	// Secure marks the cookies Secure, their names __Host-: set it when the app is served over HTTPS (its URL).
	Secure bool
	// Log gets the failures no one can act on; discarded when nil.
	Log *slog.Logger
	// WriteError answers with the app's error JSON; WriteError (this package's) when nil. Errors are the module's
	// (*accounts.Error and its kinds), this package's (Codes), or the app's own from its hooks.
	WriteError func(w http.ResponseWriter, r *http.Request, err error)
	// State is GET /api/auth/state's body, from the module's (the app adds its own fields); the module's when nil.
	State func(ctx context.Context, st accounts.State[U]) any
	// UpdateMe serves PATCH /api/me: decode reads the body into the app's own type (JSON only, unknown fields
	// refused), and the user it returns is the answer. Nil serves no PATCH /api/me. GET /api/me answers U whole.
	UpdateMe func(ctx context.Context, me U, decode func(v any) error) (U, error)
	// Public are the app's own routes ("METHOD /path" patterns) reachable signed out, beside this package's
	// (Public).
	Public []string
	// The routes Mount leaves out, as the app's accounts.Options are set: LocalOff (the home provider is the only way
	// in), PasswordsOff, MailOff (no Mailer), PasskeysOff (no WebAuthn), ProvidersOff (no outside providers). Left
	// false, a route the service has turned off answers its error (passwords_off, passkeys_off…).
	LocalOff, PasswordsOff, MailOff, PasskeysOff, ProvidersOff bool
	// Home holds the sign-ins of the app's home provider waiting for the link step (the client module's); nil
	// serves no link step.
	Home Home
	// Pass reads a full pass of the home provider's (the client module's VerifyFullPass), for an app whose screens are in
	// another one: a request with no session cookie and such a token as its bearer is then its person's, on the routes
	// TakesPass says. It answers accounts.ErrSignedOut for anything else, and accounts.ErrProviderUnavailable when it
	// can't tell. Nil takes none.
	Pass func(ctx context.Context, token string) (accounts.Identity, error)
	// NoPass are the routes ("METHOD /path" patterns, as registered on the mux Protect serves: a mux inside it is one
	// route) that a pass doesn't open, beside this package's own.
	NoPass []string
	// Agents serves MCP, for an app that has it (accounts.Options.Agents), on accounts.MCPPath behind an agent's
	// token (AgentUser says whose), with the OAuth routes agents connect by. They are outside /api/: the app sends
	// AgentPaths to the same mux. Nil serves none of it.
	Agents http.Handler
}

// Home is the app's home provider: its link step, where a sign-in whose email is an account's made here waits for the
// account's own password or passkey, and its sign-out. The protocol and the holding are the app's (the client module's HoldLink,
// PendingLink, ClaimLink, DropLink); it hands over who the provider vouched for.
type Home interface {
	// Pending is the browser's held sign-in, without using it.
	Pending(r *http.Request) (accounts.Identity, bool)
	// Claim takes the browser's held sign-in for one request at a time: release(true) ends it, release(false) gives
	// it back for another try.
	Claim(r *http.Request) (id accounts.Identity, release func(done bool), ok bool)
	// Drop ends the browser's held sign-in.
	Drop(w http.ResponseWriter, r *http.Request)
	// SignOutURL is where to send the browser to sign out at the provider too, for a session it signed in with
	// idToken (the client module's SignOutURL).
	SignOutURL(ctx context.Context, idToken string) (string, error)
}

// Server is what Mount serves the routes with: the session check for the app's own routes (Protect), and the
// signed-in user on a request (User).
type Server[U any] struct {
	svc Service[U]
	o   Options[U]
	log *slog.Logger
	// limiter counts failed credential checks per network; resets every email asked for (a reset, a change of address); signups every sign-up
	// made; ceremonies every passkey ceremony and external sign-in started, which the service keeps in memory
	// until it ends.
	limiter, resets, signups, ceremonies *failLimiter
	// agents counts the agents' token requests refused, and consents every client description fetched.
	agents, consents *failLimiter
	public           map[string]bool
	// noPass are the routes a pass doesn't open (TakesPass).
	noPass map[string]bool
}

// Mount serves o.Routes() on mux. Serve mux through Protect.
func Mount[U any](mux *http.ServeMux, svc Service[U], o Options[U]) *Server[U] {
	if o.Cookie == "" {
		panic("accountshttp.Mount: Options.Cookie is required: it starts the cookies' names")
	}
	s := &Server[U]{svc: svc, o: o, log: o.Log, limiter: newFailLimiter(10, 15*time.Minute),
		resets: newFailLimiter(5, 15*time.Minute), signups: newFailLimiter(10, time.Hour), ceremonies: newFailLimiter(30, 15*time.Minute),
		agents: newFailLimiter(30, 15*time.Minute), consents: newFailLimiter(30, 15*time.Minute), public: map[string]bool{}, noPass: map[string]bool{}}
	if s.log == nil {
		s.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	for _, p := range o.Public {
		s.public[p] = true
	}
	for _, p := range o.NoPass {
		s.noPass[p] = true
	}
	handlers := s.handlers()
	for _, p := range o.Routes() {
		mux.HandleFunc(p, handlers[p])
		if !passRoutes[p] {
			s.noPass[p] = true
		}
		if Public(p) { // only what is served: an app's own route on a pattern left out needs a session
			s.public[p] = true
		}
	}
	return s
}

type signedInKey struct{}

// signedIn is who Protect found on the request, and the session they came with.
type signedIn[U any] struct {
	user    U
	session accounts.Session
}

// User is the signed-in user Protect found on r, and their session; ok is false on a public route.
func (s *Server[U]) User(r *http.Request) (u U, sess accounts.Session, ok bool) {
	c, ok := r.Context().Value(signedInKey{}).(signedIn[U])
	return c.user, c.session, ok
}

func (s *Server[U]) current(r *http.Request) signedIn[U] {
	c, _ := r.Context().Value(signedInKey{}).(signedIn[U])
	return c
}
