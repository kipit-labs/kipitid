package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const pw = "correct horse"

type env struct {
	svc    *Service
	repos  *fakeRepos
	clock  *clock
	mailer *fakeMailer
	fed    *fakeFederation
}

// newEnv builds the service on fakes; mail on or off.
func newEnv(t *testing.T, mail bool, opts Options) *env {
	t.Helper()
	c := newClock()
	repos := newFakeRepos(c.now)
	e := &env{repos: repos, clock: c, mailer: &fakeMailer{}}
	var m domain.Mailer
	if mail {
		m = e.mailer
	}
	if opts.SetupToken == "" {
		opts.SetupToken = "setup"
	}
	opts.AppURL = "https://id.example/"
	if opts.Secrets == nil {
		opts.Secrets = fakeSecrets{}
	}
	e.fed = &fakeFederation{}
	opts.Federation = e.fed
	e.svc = NewService(repos, fakeHasher{}, m, opts, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.svc.now = c.now
	if err := e.svc.InitAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e
}

var ctx = domain.WithClient(context.Background(), domain.Client{UserAgent: "Firefox", IP: "192.0.2.1"})

func (e *env) admin(t *testing.T) domain.User {
	t.Helper()
	u, _, err := e.svc.Setup(ctx, "setup", "Admin@Example.com ", "Admin", fresh(), pw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// member creates an account through an invite and returns it with its session token.
func (e *env) member(t *testing.T, admin domain.User, email, name string) (domain.User, string) {
	t.Helper()
	inv, err := e.svc.CreateInvite(ctx, admin, email, false)
	if err != nil {
		t.Fatal(err)
	}
	u, token, err := e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), name, fresh(), pw)
	if err != nil {
		t.Fatal(err)
	}
	return u, token
}

func is(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

func TestSetup(t *testing.T) {
	e := newEnv(t, false, Options{})
	st, _ := e.svc.AuthState(ctx, "")
	if !st.SetupRequired || st.RegistrationOpen || st.EmailEnabled {
		t.Fatalf("fresh state = %+v", st)
	}
	_, _, err := e.svc.Setup(ctx, "wrong", "a@b.c", "", fresh(), pw)
	is(t, "wrong token", err, ErrWrongSetupToken)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", "", fresh(), "short")
	is(t, "short password", err, errPasswordShort)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", "", fresh(), string(make([]byte, 73))+"aaaaaaaaaa")
	is(t, "long password", err, errPasswordLong)
	_, _, err = e.svc.Setup(ctx, "setup", "not an email", "", fresh(), pw)
	is(t, "bad email", err, ErrInvalidEmail)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", string(make([]rune, 81)), fresh(), pw)
	is(t, "long name", err, ErrNameTooLong)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", "", "", pw)
	is(t, "no username", err, ErrInvalidUsername)
	u := e.admin(t)
	if !u.IsAdmin() || u.Email != "admin@example.com" {
		t.Fatalf("admin = %+v", u)
	}
	_, _, err = e.svc.Setup(ctx, "setup", "b@b.c", "", fresh(), pw)
	is(t, "second setup", err, ErrSetupDone)
	if st, _ := e.svc.AuthState(ctx, ""); st.SetupRequired || st.User != nil {
		t.Fatalf("state after setup = %+v", st)
	}
	if !slices.Equal(e.repos.kinds(), []domain.AuditKind{domain.AuditSetup}) {
		t.Errorf("audit = %v", e.repos.kinds())
	}
}

// A configured token survives restarts and stays out of the logs, where whoever reads them could claim the instance;
// with none, a random one is made and logged, the logs being then the proof of access to the server.
func TestInitAuthToken(t *testing.T) {
	c := newClock()
	var logs strings.Builder
	svc := NewService(newFakeRepos(c.now), fakeHasher{}, nil, Options{}, slog.New(slog.NewTextHandler(&logs, nil)))
	if err := svc.InitAuth(ctx); err != nil {
		t.Fatal(err)
	}
	if len(svc.setupToken) < 20 || !strings.Contains(logs.String(), svc.setupToken) {
		t.Errorf("setup token %q, logs %q", svc.setupToken, logs.String())
	}
	logs.Reset()
	svc = NewService(newFakeRepos(c.now), fakeHasher{}, nil, Options{SetupToken: "from-the-env"}, slog.New(slog.NewTextHandler(&logs, nil)))
	if err := svc.InitAuth(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.setupToken != "from-the-env" || strings.Contains(logs.String(), "from-the-env") || !strings.Contains(logs.String(), "KIPITID_SETUP_TOKEN") {
		t.Errorf("setup token %q, logs %q", svc.setupToken, logs.String())
	}
}

func TestRegister(t *testing.T) {
	closed := newEnv(t, false, Options{})
	closed.admin(t)
	_, _, err := closed.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw)
	is(t, "closed", err, ErrRegistrationClosed)

	open := newEnv(t, false, Options{Registration: true})
	_, _, err = open.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw)
	is(t, "before setup", err, ErrRegistrationClosed)
	open.admin(t)
	if st, _ := open.svc.AuthState(ctx, ""); !st.RegistrationOpen {
		t.Error("registration closed with it on")
	}
	_, _, err = open.svc.Register(ctx, "bad", "Zoé", fresh(), pw)
	is(t, "bad email", err, ErrInvalidEmail)
	_, _, err = open.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), "short")
	is(t, "short", err, errPasswordShort)
	u, token, err := open.svc.Register(ctx, "Zoe@b.c", "Zoé", fresh(), pw)
	if err != nil || u.IsAdmin() || u.Email != "zoe@b.c" {
		t.Fatalf("register = %+v, %v", u, err)
	}
	if got, _, err := open.svc.Authenticate(ctx, token); err != nil || got.ID != u.ID {
		t.Fatalf("session = %+v, %v", got, err)
	}
	_, _, err = open.svc.Register(ctx, "zoe@b.c", "Eve", fresh(), pw)
	is(t, "twice", err, ErrEmailTaken)
	_, _, err = open.svc.Register(ctx, "eve@b.c", "Eve", u.Username, pw)
	is(t, "Zoé's username", err, domain.ErrUsernameTaken)
}

func TestLogin(t *testing.T) {
	e := newEnv(t, false, Options{})
	e.admin(t)
	_, _, err := e.svc.Login(ctx, "admin@example.com", "wrong password", "")
	is(t, "bad password", err, ErrWrongCredentials)
	_, _, err = e.svc.Login(ctx, "nobody@example.com", pw, "")
	is(t, "unknown user", err, ErrWrongCredentials)
	u, token, err := e.svc.Login(ctx, " ADMIN@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	got, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil || got.ID != u.ID {
		t.Fatalf("Authenticate = %+v, %v", got, err)
	}
	if sess.UserAgent != "Firefox" || sess.IP != "192.0.2.1" || sess.ID == "" {
		t.Errorf("session = %+v, want the client's", sess)
	}
	if err := e.svc.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.Authenticate(ctx, token)
	is(t, "after logout", err, ErrSignedOut)
	_, _, err = e.svc.Authenticate(ctx, "")
	is(t, "no token", err, ErrSignedOut)
	if err := e.svc.Logout(ctx, ""); err != nil {
		t.Error(err)
	}
	want := []domain.AuditKind{domain.AuditSetup, domain.AuditSignInFailed, domain.AuditSignInFailed, domain.AuditSignIn}
	if !slices.Equal(e.repos.kinds(), want) {
		t.Errorf("audit = %v, want %v", e.repos.kinds(), want)
	}
	if ev := e.repos.audit[2]; ev.Email != "nobody@example.com" || ev.IP != "192.0.2.1" || ev.UserAgent != "Firefox" {
		t.Errorf("failed sign-in event = %+v", ev)
	}
}

// Five wrong passwords lock an email from that network only: anyone can type someone's email, so a lock for everyone
// would let anyone lock anyone out. Unknown emails lock the same, so the lock tells nothing; refusals are logged.
func TestLockout(t *testing.T) {
	e := newEnv(t, false, Options{})
	e.admin(t)
	attacker := domain.WithClient(context.Background(), domain.Client{IP: "2001:db8:1:2::9"})
	nextDoor := domain.WithClient(context.Background(), domain.Client{IP: "2001:db8:1:2::77"}) // the same /64
	for _, email := range []string{"admin@example.com", "nobody@example.com"} {
		for range maxFailures {
			_, _, err := e.svc.Login(attacker, email, "wrong password", "")
			is(t, "failure", err, ErrWrongCredentials)
			e.clock.advance(time.Minute)
		}
		_, _, err := e.svc.Login(nextDoor, email, pw, "")
		is(t, email+" locked from that network", err, ErrLocked)
	}
	if n := slices.Index(e.repos.kinds(), domain.AuditLocked); n < 0 {
		t.Errorf("refusal not logged: %v", e.repos.kinds())
	}
	// nobody's failures were at minutes 5 to 9; it is minute 10.
	e.clock.advance(9 * time.Minute)
	_, _, err := e.svc.Login(attacker, "nobody@example.com", pw, "")
	is(t, "still locked: five failures in the last 15 minutes", err, ErrLocked)
	e.clock.advance(2 * time.Minute)
	_, _, err = e.svc.Login(attacker, "nobody@example.com", pw, "")
	is(t, "after the window", err, ErrWrongCredentials)

	// The owner, elsewhere, still signs in; then the count starts again.
	if _, _, err := e.svc.Login(ctx, "admin@example.com", pw, ""); err != nil {
		t.Fatalf("locked out from another network: %v", err)
	}
	if _, _, err := e.svc.Login(attacker, "admin@example.com", pw, ""); err != nil {
		t.Fatalf("a sign-in starts the count again: %v", err)
	}
}

// Wrong passwords from many networks lock an email for browsers it never signed in on; the owner's own browser, known
// by the device cookie a sign-in gave it, still gets in with the right password.
func TestLockoutKnownDevice(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	device := e.svc.DeviceToken(admin.ID)
	for i := range emailFailures {
		from := domain.WithClient(context.Background(), domain.Client{IP: fmt.Sprintf("203.0.113.%d", i+1)})
		_, _, err := e.svc.Login(from, "admin@example.com", "wrong password", "")
		is(t, "failure", err, ErrWrongCredentials)
	}
	for name, d := range map[string]string{"no device": "", "someone else's": e.svc.DeviceToken(ana.ID),
		"forged": device[:len(device)-2] + "xx", "garbage": "x.y"} {
		_, _, err := e.svc.Login(ctx, "admin@example.com", pw, d)
		is(t, name, err, ErrLocked)
	}
	if _, _, err := e.svc.Login(ctx, "admin@example.com", pw, device); err != nil {
		t.Fatalf("known device: %v", err)
	}
	e.clock.advance(DeviceTTL)
	if e.svc.knownDevice(device, admin.ID) {
		t.Error("device known past DeviceTTL")
	}
}

// An email is checked before it is counted or logged: a 1 MiB one is a wrong one, never stored.
func TestLoginEmailCapped(t *testing.T) {
	e := newEnv(t, false, Options{})
	e.admin(t)
	for _, email := range []string{strings.Repeat("a", 1<<20) + "@b.c", strings.Repeat("a", 251) + "@b.c", "not an email"} {
		_, _, err := e.svc.Login(ctx, email, pw, "")
		is(t, "invalid email", err, ErrWrongCredentials)
	}
	_, err := normalizeEmail(strings.Repeat("a", 250) + "@b.c")
	if err != nil {
		t.Errorf("254 bytes refused: %v", err)
	}
	huge := strings.Repeat("é", 1<<16)
	e.svc.record(ctx, domain.AuditEvent{Kind: domain.AuditBanned, Email: huge, Actor: huge, Detail: huge})
	for _, ev := range e.repos.audit {
		if len(ev.Email) > maxEmailBytes || len(ev.Actor) > maxEmailBytes || len(ev.Detail) > maxDetailBytes || !utf8.ValidString(ev.Detail) {
			t.Errorf("stored %d/%d/%d bytes", len(ev.Email), len(ev.Actor), len(ev.Detail))
		}
	}
}

func TestAuthenticateTouches(t *testing.T) {
	e := newEnv(t, false, Options{})
	e.admin(t)
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, before, _ := e.svc.Authenticate(ctx, token)
	e.clock.advance(time.Minute)
	moved := domain.WithClient(context.Background(), domain.Client{IP: "198.51.100.7"})
	if _, s, _ := e.svc.Authenticate(moved, token); !s.LastUsedAt.Equal(before.LastUsedAt) {
		t.Error("touched within the interval")
	}
	e.clock.advance(touchInterval)
	_, s, _ := e.svc.Authenticate(moved, token)
	if !s.LastUsedAt.Equal(e.clock.now()) || s.IP != "198.51.100.7" {
		t.Errorf("not touched: %+v", s)
	}
	e.clock.advance(SessionTTL)
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "expired", err, ErrSignedOut)
}

// A session unused for IdleTTL is over, before its SessionTTL: a forgotten browser doesn't stay signed in a month.
func TestIdleSession(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, kept, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, forgotten, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	for e.clock.advance(IdleTTL - time.Hour); ; e.clock.advance(time.Hour) {
		if _, _, err := e.svc.Authenticate(ctx, kept); err != nil {
			t.Fatal(err)
		}
		if e.clock.now().Sub(newClock().now()) > IdleTTL {
			break
		}
	}
	_, _, err := e.svc.Authenticate(ctx, forgotten)
	is(t, "idle", err, ErrSignedOut)
	_, here, _ := e.svc.Authenticate(ctx, kept)
	if list, _ := e.svc.Sessions(ctx, admin, here); len(list) != 1 {
		t.Errorf("sessions = %+v", list)
	}
}

func TestSessions(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, phone, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	e.clock.advance(time.Minute)
	_, laptop, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, laptop)
	list, err := e.svc.Sessions(ctx, admin, here)
	if err != nil || len(list) != 3 || !list[0].Current || list[1].Current {
		t.Fatalf("sessions = %+v, %v", list, err)
	}
	is(t, "revoke current", e.svc.RevokeSession(ctx, admin, here, here.ID), ErrCurrentSession)
	_, phoneSess, _ := e.svc.Authenticate(ctx, phone)
	if err := e.svc.RevokeSession(ctx, admin, here, phoneSess.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.Authenticate(ctx, phone)
	is(t, "revoked", err, ErrSignedOut)
	is(t, "revoke twice", e.svc.RevokeSession(ctx, admin, here, phoneSess.ID), domain.ErrNotFound)
	if err := e.svc.RevokeOtherSessions(ctx, admin, here); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.svc.Sessions(ctx, admin, here); len(list) != 1 || !list[0].Current {
		t.Errorf("after revoking the others: %+v", list)
	}
}

func TestStorageErrors(t *testing.T) {
	e := newEnv(t, false, Options{})
	e.admin(t)
	e.repos.fail["Failures"] = true
	_, _, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "lock count", err, errStorage)
	e.repos.fail = map[string]bool{"GetUserByEmail": true}
	_, _, err = e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "user", err, errStorage)
	e.repos.fail = map[string]bool{"CountUsers": true}
	_, err = e.svc.AuthState(ctx, "")
	is(t, "state", err, errStorage)
	e.repos.fail = map[string]bool{"Record": true, "TouchSession": true}
	_, token, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err != nil {
		t.Fatalf("a failed audit write fails the sign-in: %v", err)
	}
	e.clock.advance(touchInterval)
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Fatalf("a failed touch fails the request: %v", err)
	}
	e.repos.fail = map[string]bool{"GetSession": true}
	_, err = e.svc.AuthState(ctx, token)
	is(t, "session", err, errStorage)
}
