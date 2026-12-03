package accounts_test

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

func TestSetup(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	st, _ := e.svc.State(ctx, "")
	if !st.SetupRequired || st.RegistrationOpen || st.EmailEnabled {
		t.Fatalf("fresh state = %+v", st)
	}
	_, _, err := e.svc.Setup(ctx, "wrong", "a@b.c", "", fresh(), pw)
	is(t, "wrong token", err, accounts.ErrWrongSetupToken)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", "", fresh(), "short")
	is(t, "short password", err, accounts.ErrPasswordShort)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", "", fresh(), string(make([]byte, 73))+"aaaaaaaaaa")
	is(t, "long password", err, accounts.ErrPasswordLong)
	_, _, err = e.svc.Setup(ctx, "setup", "not an email", "", fresh(), pw)
	is(t, "bad email", err, accounts.ErrInvalidEmail)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", string(make([]rune, 81)), fresh(), pw)
	is(t, "long name", err, accounts.ErrNameTooLong)
	_, _, err = e.svc.Setup(ctx, "setup", "a@b.c", "", "", pw)
	is(t, "no username", err, accounts.ErrInvalidUsername)
	u := e.admin(t)
	if !u.IsAdmin() || u.Email != "admin@example.com" {
		t.Fatalf("admin = %+v", u)
	}
	_, _, err = e.svc.Setup(ctx, "setup", "b@b.c", "", fresh(), pw)
	is(t, "second setup", err, accounts.ErrSetupDone)
	if st, _ := e.svc.State(ctx, ""); st.SetupRequired || st.User != nil {
		t.Fatalf("state after setup = %+v", st)
	}
	if !slices.Equal(e.repos.Kinds(), []accounts.AuditKind{accounts.AuditSetup}) {
		t.Errorf("audit = %v", e.repos.Kinds())
	}
}

// A configured token survives restarts and stays out of the logs, where whoever reads them could claim the instance;
// with none, a random one is made and logged, the logs being then the proof of access to the server.
func TestInitAuthToken(t *testing.T) {
	c := accountstest.NewClock()
	var logs strings.Builder
	newSvc := func(token string) *accounts.Service[user] {
		return accounts.New[user](accountstest.NewFake(account, c.Now), accounts.Options[user]{Account: account,
			Hasher: accountstest.Hasher{}, Name: "app", SetupToken: token, Log: slog.New(slog.NewTextHandler(&logs, nil))})
	}
	svc := newSvc("")
	if err := svc.InitAuth(ctx); err != nil {
		t.Fatal(err)
	}
	if len(svc.SetupToken()) < 20 || !strings.Contains(logs.String(), svc.SetupToken()) {
		t.Errorf("setup token %q, logs %q", svc.SetupToken(), logs.String())
	}
	logs.Reset()
	svc = newSvc("from-the-env")
	if err := svc.InitAuth(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.SetupToken() != "from-the-env" || strings.Contains(logs.String(), "from-the-env") || !strings.Contains(logs.String(), "setup token in the settings") {
		t.Errorf("setup token %q, logs %q", svc.SetupToken(), logs.String())
	}
	logs.Reset()
	svc = newSvc("from-the-env")
	svc.SetOptions(func(o *accounts.Options[user]) { o.SetupTokenName = "APP_SETUP_TOKEN" })
	if err := svc.InitAuth(ctx); err != nil || !strings.Contains(logs.String(), "setup token in APP_SETUP_TOKEN") {
		t.Errorf("logs %q, %v", logs.String(), err)
	}
	// With local login off the home provider's groups make the admins: no token to claim the first one.
	logs.Reset()
	svc = newSvc("")
	svc.SetOptions(func(o *accounts.Options[user]) {
		o.Home, o.LocalOff = &accounts.Provider{Name: "kipitid", Issuer: homeIssuer}, true
	})
	if err := svc.InitAuth(ctx); err != nil || svc.SetupToken() != "" || logs.Len() != 0 {
		t.Errorf("local login off: setup token %q, logs %q, %v", svc.SetupToken(), logs.String(), err)
	}
}

func TestRegister(t *testing.T) {
	closed := newEnv(t, false, accounts.Options[user]{})
	closed.admin(t)
	_, _, err := closed.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw)
	is(t, "closed", err, accounts.ErrRegistrationClosed)

	open := newEnv(t, false, accounts.Options[user]{Registration: true})
	_, _, err = open.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw)
	is(t, "before setup", err, accounts.ErrRegistrationClosed)
	open.admin(t)
	if st, _ := open.svc.State(ctx, ""); !st.RegistrationOpen {
		t.Error("registration closed with it on")
	}
	_, _, err = open.svc.Register(ctx, "bad", "Zoé", fresh(), pw)
	is(t, "bad email", err, accounts.ErrInvalidEmail)
	_, _, err = open.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), "short")
	is(t, "short", err, accounts.ErrPasswordShort)
	u, token, err := open.svc.Register(ctx, "Zoe@b.c", "Zoé", fresh(), pw)
	if err != nil || u.IsAdmin() || u.Email != "zoe@b.c" {
		t.Fatalf("register = %+v, %v", u, err)
	}
	if got, _, err := open.svc.Authenticate(ctx, token); err != nil || got.ID != u.ID {
		t.Fatalf("session = %+v, %v", got, err)
	}
	_, _, err = open.svc.Register(ctx, "zoe@b.c", "Eve", fresh(), pw)
	is(t, "twice", err, accounts.ErrEmailTaken)
	_, _, err = open.svc.Register(ctx, "eve@b.c", "Eve", u.Username, pw)
	is(t, "Zoé's username", err, accounts.ErrUsernameTaken)
}

func TestLogin(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	_, _, err := e.svc.Login(ctx, "admin@example.com", "wrong password", "")
	is(t, "bad password", err, accounts.ErrWrongCredentials)
	_, _, err = e.svc.Login(ctx, "nobody@example.com", pw, "")
	is(t, "unknown user", err, accounts.ErrWrongCredentials)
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
	is(t, "after logout", err, accounts.ErrSignedOut)
	_, _, err = e.svc.Authenticate(ctx, "")
	is(t, "no token", err, accounts.ErrSignedOut)
	if err := e.svc.Logout(ctx, ""); err != nil {
		t.Error(err)
	}
	want := []accounts.AuditKind{accounts.AuditSetup, accounts.AuditSignInFailed, accounts.AuditSignInFailed, accounts.AuditSignIn}
	if !slices.Equal(e.repos.Kinds(), want) {
		t.Errorf("audit = %v, want %v", e.repos.Kinds(), want)
	}
	if ev := e.repos.Events()[2]; ev.Email != "nobody@example.com" || ev.IP != "192.0.2.1" || ev.UserAgent != "Firefox" {
		t.Errorf("failed sign-in event = %+v", ev)
	}
}

// Five wrong passwords lock an email from that network only: anyone can type someone's email, so a lock for everyone
// would let anyone lock anyone out. Unknown emails lock the same, so the lock tells nothing; refusals are logged.
func TestLockout(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	attacker := accounts.WithClient(context.Background(), accounts.Client{IP: "2001:db8:1:2::9"})
	nextDoor := accounts.WithClient(context.Background(), accounts.Client{IP: "2001:db8:1:2::77"}) // the same /64
	for _, email := range []string{"admin@example.com", "nobody@example.com"} {
		for range accounts.MaxFailures {
			_, _, err := e.svc.Login(attacker, email, "wrong password", "")
			is(t, "failure", err, accounts.ErrWrongCredentials)
			e.clock.Advance(time.Minute)
		}
		_, _, err := e.svc.Login(nextDoor, email, pw, "")
		is(t, email+" locked from that network", err, accounts.ErrLocked)
	}
	if n := slices.Index(e.repos.Kinds(), accounts.AuditLocked); n < 0 {
		t.Errorf("refusal not logged: %v", e.repos.Kinds())
	}
	// nobody's failures were at minutes 5 to 9; it is minute 10.
	e.clock.Advance(9 * time.Minute)
	_, _, err := e.svc.Login(attacker, "nobody@example.com", pw, "")
	is(t, "still locked: five failures in the last 15 minutes", err, accounts.ErrLocked)
	e.clock.Advance(2 * time.Minute)
	_, _, err = e.svc.Login(attacker, "nobody@example.com", pw, "")
	is(t, "after the window", err, accounts.ErrWrongCredentials)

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
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	device := e.svc.DeviceToken(admin.ID)
	for i := range accounts.EmailFailures {
		from := accounts.WithClient(context.Background(), accounts.Client{IP: fmt.Sprintf("203.0.113.%d", i+1)})
		_, _, err := e.svc.Login(from, "admin@example.com", "wrong password", "")
		is(t, "failure", err, accounts.ErrWrongCredentials)
	}
	for name, d := range map[string]string{"no device": "", "someone else's": e.svc.DeviceToken(ana.ID),
		"forged": device[:len(device)-2] + "xx", "garbage": "x.y"} {
		_, _, err := e.svc.Login(ctx, "admin@example.com", pw, d)
		is(t, name, err, accounts.ErrLocked)
	}
	if _, _, err := e.svc.Login(ctx, "admin@example.com", pw, device); err != nil {
		t.Fatalf("known device: %v", err)
	}
	e.clock.Advance(accounts.DeviceTTL)
	if e.svc.KnownDevice(device, admin.ID) {
		t.Error("device known past DeviceTTL")
	}
}

// An email is checked before it is counted or logged: a 1 MiB one is a wrong one, never stored.
func TestLoginEmailCapped(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	for _, email := range []string{strings.Repeat("a", 1<<20) + "@b.c", strings.Repeat("a", 251) + "@b.c", "not an email"} {
		_, _, err := e.svc.Login(ctx, email, pw, "")
		is(t, "invalid email", err, accounts.ErrWrongCredentials)
	}
	_, err := accounts.NormalizeEmail(strings.Repeat("a", 250) + "@b.c")
	if err != nil {
		t.Errorf("254 bytes refused: %v", err)
	}
	huge := strings.Repeat("é", 1<<16)
	e.svc.Record(ctx, accounts.AuditEvent{Kind: accounts.AuditBanned, Email: huge, Actor: huge, Detail: huge})
	for _, ev := range e.repos.Events() {
		if len(ev.Email) > accounts.MaxEmailBytes || len(ev.Actor) > accounts.MaxEmailBytes || len(ev.Detail) > accounts.MaxDetailBytes || !utf8.ValidString(ev.Detail) {
			t.Errorf("stored %d/%d/%d bytes", len(ev.Email), len(ev.Actor), len(ev.Detail))
		}
	}
}

func TestAuthenticateTouches(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, before, _ := e.svc.Authenticate(ctx, token)
	e.clock.Advance(time.Minute)
	moved := accounts.WithClient(context.Background(), accounts.Client{IP: "198.51.100.7"})
	if _, s, _ := e.svc.Authenticate(moved, token); !s.LastUsedAt.Equal(before.LastUsedAt) {
		t.Error("touched within the interval")
	}
	e.clock.Advance(accounts.TouchInterval)
	_, s, _ := e.svc.Authenticate(moved, token)
	if !s.LastUsedAt.Equal(e.clock.Now()) || s.IP != "198.51.100.7" {
		t.Errorf("not touched: %+v", s)
	}
	e.clock.Advance(accounts.SessionTTL)
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "expired", err, accounts.ErrSignedOut)
}

// A session unused for IdleTTL is over, before its SessionTTL: a forgotten browser doesn't stay signed in a month.
func TestIdleSession(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, kept, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, forgotten, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	for e.clock.Advance(accounts.IdleTTL - time.Hour); ; e.clock.Advance(time.Hour) {
		if _, _, err := e.svc.Authenticate(ctx, kept); err != nil {
			t.Fatal(err)
		}
		if e.clock.Now().Sub(accountstest.NewClock().Now()) > accounts.IdleTTL {
			break
		}
	}
	_, _, err := e.svc.Authenticate(ctx, forgotten)
	is(t, "idle", err, accounts.ErrSignedOut)
	_, here, _ := e.svc.Authenticate(ctx, kept)
	if list, _ := e.svc.Sessions(ctx, admin, here); len(list) != 1 {
		t.Errorf("sessions = %+v", list)
	}
}

func TestSessions(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, phone, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	e.clock.Advance(time.Minute)
	_, laptop, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, laptop)
	list, err := e.svc.Sessions(ctx, admin, here)
	if err != nil || len(list) != 3 || !list[0].Current || list[1].Current {
		t.Fatalf("sessions = %+v, %v", list, err)
	}
	is(t, "revoke current", e.svc.RevokeSession(ctx, admin, here, here.ID), accounts.ErrCurrentSession)
	_, phoneSess, _ := e.svc.Authenticate(ctx, phone)
	if err := e.svc.RevokeSession(ctx, admin, here, phoneSess.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.Authenticate(ctx, phone)
	is(t, "revoked", err, accounts.ErrSignedOut)
	is(t, "revoke twice", e.svc.RevokeSession(ctx, admin, here, phoneSess.ID), accounts.ErrNotFound)
	if err := e.svc.RevokeOtherSessions(ctx, admin, here); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.svc.Sessions(ctx, admin, here); len(list) != 1 || !list[0].Current {
		t.Errorf("after revoking the others: %+v", list)
	}
}

func TestStorageErrors(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	fail := func(methods ...string) {
		clear(e.repos.Fail)
		for _, m := range methods {
			e.repos.Fail[m] = true
		}
	}
	fail("Failures")
	_, _, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "lock count", err, accountstest.ErrStorage)
	fail("GetUserByEmail")
	_, _, err = e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "user", err, accountstest.ErrStorage)
	fail("CountUsers")
	_, err = e.svc.State(ctx, "")
	is(t, "state", err, accountstest.ErrStorage)
	fail("Record", "TouchSession")
	_, token, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err != nil {
		t.Fatalf("a failed audit write fails the sign-in: %v", err)
	}
	e.clock.Advance(accounts.TouchInterval)
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Fatalf("a failed touch fails the request: %v", err)
	}
	fail("GetSession")
	_, err = e.svc.State(ctx, token)
	is(t, "session", err, accountstest.ErrStorage)
	fail("CountUsers")
	is(t, "init", e.svc.InitAuth(ctx), accountstest.ErrStorage)
}

// A missing required option is a programmer error: New says which, at startup.
func TestNewRequires(t *testing.T) {
	ok := accounts.Options[user]{Account: account, Hasher: accountstest.Hasher{}, Name: "app"}
	for name, c := range map[string]struct {
		repo   accounts.Repo[user]
		change func(*accounts.Options[user])
		want   string
	}{
		"repo":    {nil, func(*accounts.Options[user]) {}, "no Repo"},
		"account": {accountstest.NewFake(account, time.Now), func(o *accounts.Options[user]) { o.Account = nil }, "Options.Account"},
		"hasher":  {accountstest.NewFake(account, time.Now), func(o *accounts.Options[user]) { o.Hasher = nil }, "Options.Hasher"},
		"name":    {accountstest.NewFake(account, time.Now), func(o *accounts.Options[user]) { o.Name = " " }, "Options.Name"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), c.want) {
					t.Errorf("recovered %v, want %q", r, c.want)
				}
			}()
			opts := ok
			c.change(&opts)
			accounts.New[user](c.repo, opts)
		})
	}
	accounts.New[user](accountstest.NewFake(account, time.Now), ok)
}
