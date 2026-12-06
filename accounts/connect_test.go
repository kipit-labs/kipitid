package accounts_test

import (
	"errors"
	"net/url"
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

type connectEnv struct {
	*env
	conn      *accountstest.Connector
	store     *accountstest.Connections
	connected []accounts.Connection
	admin     user
	sess      accounts.Session
}

// newConnectEnv is an app its admin can connect to kipitid (past the admin pages' second factor), with opts.
func newConnectEnv(t *testing.T, opts accounts.Options[user]) *connectEnv {
	t.Helper()
	c := &connectEnv{conn: &accountstest.Connector{ClientID: "kipitid-2", Secret: "s3cret"}, store: &accountstest.Connections{}}
	opts.Connector, opts.OnConnected = c.conn, func(x accounts.Connection) { c.connected = append(c.connected, x) }
	if opts.Connection == nil {
		opts.Connection = c.store
	}
	c.env = newEnv(t, false, opts)
	c.env.admin(t)
	_, token, err := c.svc.Login(ctx, "admin@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, c.sess = c.enroll(t, token)
	c.admin, _, _ = c.svc.Authenticate(ctx, token)
	return c
}

// approve starts connecting to issuer and comes back as kipitid would, with the code.
func (c *connectEnv) approve(t *testing.T, issuer string) url.Values {
	t.Helper()
	to, err := c.svc.StartConnect(ctx, c.admin, c.sess, issuer, "/admin/kipitid")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	return url.Values{"code": {accountstest.Code}, "state": {u.Query().Get("state")}, "iss": {c.conn.Issuers[len(c.conn.Issuers)-1]}}
}

// An admin names kipitid by its host: kipitid gets the app's URL, its name as kind, a state and an S256 challenge.
// Coming back, the code and the verifier become the app's client, its secret sealed; the audit log and OnConnected
// hear of it, and the link shows it waiting for a restart.
func TestConnect(t *testing.T) {
	c := newConnectEnv(t, accounts.Options[user]{})
	if l, err := c.svc.KipitidLink(ctx, c.admin); err != nil || l != (accounts.KipitidLink{}) {
		t.Fatalf("link before = %+v, %v", l, err)
	}
	back := c.approve(t, " id.example.com/ ")
	r := c.conn.Last()
	if c.conn.Issuers[0] != "https://id.example.com" || r.AppURL != "https://id.example" || r.Name != "kipitid" || r.Kind != "kipitid" ||
		len(r.State) < 32 || len(r.Challenge) != 43 {
		t.Fatalf("asked %q %+v", c.conn.Issuers[0], r)
	}
	if page, err := c.svc.FinishConnect(ctx, c.admin, c.sess, back); err != nil || page != "/admin/kipitid" {
		t.Fatalf("finish = %q, %v", page, err)
	}
	got, err := c.store.Connection(ctx)
	if err != nil || got.Issuer != "https://id.example.com" || got.ClientID != "kipitid-2" || string(got.Secret) != "sealed:s3cret" ||
		!got.At.Equal(c.clock.Now()) {
		t.Fatalf("stored %+v, %v", got, err)
	}
	if len(c.connected) != 1 || c.connected[0].ClientID != "kipitid-2" {
		t.Errorf("OnConnected got %+v", c.connected)
	}
	if !hasKind(c.repos.Events(), accounts.AuditKipitidConnected, "https://id.example.com as kipitid-2") {
		t.Errorf("audit %v", c.repos.Kinds())
	}
	l, err := c.svc.KipitidLink(ctx, c.admin)
	if err != nil || l.Issuer != "https://id.example.com" || l.ClientID != "kipitid-2" || !l.Pending || l.Env || l.At == nil {
		t.Errorf("link after = %+v, %v", l, err)
	}
	iss, cid, secret, ok, err := accounts.StoredHome(ctx, c.store, accountstest.Secrets{})
	if err != nil || !ok || iss != "https://id.example.com" || cid != "kipitid-2" || secret != "s3cret" {
		t.Errorf("StoredHome = %q %q %q %v %v", iss, cid, secret, ok, err)
	}
	page, err := c.svc.FinishConnect(ctx, c.admin, c.sess, back)
	if page != "/" {
		t.Errorf("an unknown flow goes back to %q", page)
	}
	is(t, "the same answer twice", err, accounts.ErrConnectExpired)
}

// Started with the app running on that connection (Options.Home is it): not pending. Disconnecting deletes it,
// logged; with none, nothing happens.
func TestConnectedAndDisconnect(t *testing.T) {
	home := accounts.Provider{Name: "kipitid", Issuer: "https://id.example.com"}
	c := newConnectEnv(t, accounts.Options[user]{Home: &home})
	if err := c.store.SaveConnection(ctx, accounts.Connection{Issuer: home.Issuer, ClientID: "app", Secret: []byte("sealed:x")}); err != nil {
		t.Fatal(err)
	}
	if l, err := c.svc.KipitidLink(ctx, c.admin); err != nil || l.Pending || l.Env || l.Issuer != home.Issuer {
		t.Fatalf("link = %+v, %v", l, err)
	}
	// Connecting again elsewhere is allowed: the stored connection isn't the environment's.
	if _, err := c.svc.StartConnect(ctx, c.admin, c.sess, "https://id2.example.com", ""); err != nil {
		t.Errorf("connect again: %v", err)
	}
	if err := c.svc.Disconnect(ctx, c.admin, c.sess); err != nil {
		t.Fatal(err)
	}
	if _, err := c.store.Connection(ctx); !errors.Is(err, accounts.ErrNotFound) || !hasKind(c.repos.Events(), accounts.AuditKipitidDisconnected, home.Issuer) {
		t.Errorf("after disconnect: %v, %v", err, c.repos.Kinds())
	}
	// Home is now the environment's: shown, and not changed here.
	if l, err := c.svc.KipitidLink(ctx, c.admin); err != nil || !l.Env || l.Issuer != home.Issuer || l.Pending {
		t.Errorf("env link = %+v, %v", l, err)
	}
	is(t, "disconnect the env's", c.svc.Disconnect(ctx, c.admin, c.sess), accounts.ErrConnectEnv)
	_, err := c.svc.StartConnect(ctx, c.admin, c.sess, "id2.example.com", "")
	is(t, "connect over the env's", err, accounts.ErrConnectEnv)

	plain := newConnectEnv(t, accounts.Options[user]{})
	if err := plain.svc.Disconnect(ctx, plain.admin, plain.sess); err != nil || slices.Contains(plain.repos.Kinds(), accounts.AuditKipitidDisconnected) {
		t.Errorf("disconnect none: %v", err)
	}
}

// Once kipitid's people are in the app (Options.Kipitid), it can't be disconnected.
func TestDisconnectSynced(t *testing.T) {
	home := accounts.Provider{Name: "kipitid", Issuer: "https://id.example.com"}
	store := &accountstest.Connections{}
	if err := store.SaveConnection(ctx, accounts.Connection{Issuer: home.Issuer, ClientID: "app", Secret: []byte("sealed:x")}); err != nil {
		t.Fatal(err)
	}
	var k accounts.Kipitid[user] = accountstest.NewKipitid(accountstest.NewFake(account, accountstest.NewClock().Now))
	c := newConnectEnv(t, accounts.Options[user]{Home: &home, Kipitid: k, Connection: store})
	is(t, "synced", c.svc.Disconnect(ctx, c.admin, c.sess), accounts.ErrDisconnectSynced)
	if l, err := c.svc.KipitidLink(ctx, c.admin); err != nil || !l.Synced {
		t.Errorf("link = %+v, %v", l, err)
	}
}

// Every way the flow is refused, before or after kipitid.
func TestConnectRefusals(t *testing.T) {
	c := newConnectEnv(t, accounts.Options[user]{})
	ana, token := c.member(t, c.admin, "ana@b.c", "Ana")
	_, anaSess, _ := c.svc.Authenticate(ctx, token)
	_, err := c.svc.KipitidLink(ctx, ana)
	is(t, "a member's link", err, accounts.ErrNotAdmin)
	_, err = c.svc.StartConnect(ctx, ana, anaSess, "id.example.com", "")
	is(t, "a member", err, accounts.ErrNotAdmin)
	_, err = c.svc.StartConnect(ctx, c.admin, accounts.Session{}, "id.example.com", "")
	is(t, "no second factor", err, accounts.ErrStepUpRequired)
	_, err = c.svc.FinishConnect(ctx, ana, anaSess, nil)
	is(t, "a member finishes", err, accounts.ErrNotAdmin)
	is(t, "a member disconnects", c.svc.Disconnect(ctx, ana, anaSess), accounts.ErrNotAdmin)

	for _, bad := range []string{"", "http://id.example.com", "ftp://id.example.com", "https://id.example.com/path", "https://u@id.example.com",
		"https://id.example.com?x=1", "https://id.example.com#f", "https://", "%zz"} {
		_, err := c.svc.StartConnect(ctx, c.admin, c.sess, bad, "")
		is(t, "issuer "+bad, err, accounts.ErrInvalidIssuer)
	}
	if _, err := c.svc.StartConnect(ctx, c.admin, c.sess, "http://localhost:8081", ""); err != nil {
		t.Errorf("localhost over http: %v", err)
	}

	c.conn.NotKipitid = true
	_, err = c.svc.StartConnect(ctx, c.admin, c.sess, "example.com", "")
	is(t, "not a kipitid", err, accounts.ErrNotKipitid)
	c.conn.NotKipitid, c.conn.Down = false, true
	_, err = c.svc.StartConnect(ctx, c.admin, c.sess, "id.example.com", "")
	is(t, "kipitid down", err, accounts.ErrKipitidUnavailable)
	c.conn.Down = false

	edit := map[string]func(url.Values){
		"no state":        func(v url.Values) { v.Set("state", "") },
		"another state":   func(v url.Values) { v.Set("state", "x") },
		"another issuer":  func(v url.Values) { v.Set("iss", "https://evil.example.com") },
		"no issuer":       func(v url.Values) { v.Del("iss") },
		"denied":          func(v url.Values) { v.Set("error", "access_denied") },
		"a wrong code":    func(v url.Values) { v.Set("code", "nope") },
		"another session": nil,
		"expired":         nil,
		"storage down":    nil,
		"exchange fails":  nil,
	}
	want := map[string]error{"denied": accounts.ErrConnectDenied, "a wrong code": accounts.ErrKipitidUnavailable,
		"exchange fails": accounts.ErrKipitidUnavailable, "storage down": accountstest.ErrStorage}
	for name, f := range edit {
		back := c.approve(t, "id.example.com")
		sess := c.sess
		switch name {
		case "another session":
			sess.TokenHash = "other"
		case "expired":
			c.clock.Advance(accounts.ConnectTTL)
		case "storage down":
			c.store.Fail = accountstest.ErrStorage
		case "exchange fails":
			c.conn.ExchangeErr = errors.New("500")
		default:
			f(back)
		}
		if name == "expired" { // past the flow, not the admin pages' second factor
			now := c.clock.Now()
			sess.MFAAt = &now
		}
		w, ok := want[name]
		if !ok {
			w = accounts.ErrConnectExpired
		}
		page, err := c.svc.FinishConnect(ctx, c.admin, sess, back)
		if name != "no state" && name != "another state" && name != "expired" && page != "/admin/kipitid" {
			t.Errorf("%s: back to %q", name, page)
		}
		is(t, name, err, w)
		c.store.Fail, c.conn.ExchangeErr = nil, nil
	}
	if _, err := c.store.Connection(ctx); !errors.Is(err, accounts.ErrNotFound) || len(c.connected) != 0 {
		t.Errorf("stored after refusals: %v, %+v", err, c.connected)
	}
}

// Off without a store, a connector or a secret key; the store failing fails the link and disconnect.
func TestConnectOff(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, _, sess := e.enroll(t, token)
	admin, _, _ := e.svc.Authenticate(ctx, token)
	_, err := e.svc.StartConnect(ctx, admin, sess, "id.example.com", "")
	is(t, "no store", err, accounts.ErrConnectOff)
	is(t, "disconnect with no store", e.svc.Disconnect(ctx, admin, sess), accounts.ErrConnectOff)
	if l, err := e.svc.KipitidLink(ctx, admin); err != nil || l != (accounts.KipitidLink{}) {
		t.Errorf("link with no store = %+v, %v", l, err)
	}

	c := newConnectEnv(t, accounts.Options[user]{})
	c.store.Fail = accountstest.ErrStorage
	_, err = c.svc.KipitidLink(ctx, c.admin)
	is(t, "link, storage down", err, accountstest.ErrStorage)
	is(t, "disconnect, storage down", c.svc.Disconnect(ctx, c.admin, c.sess), accountstest.ErrStorage)
}

// StoredHome: none, the store down, no key to open it, a secret sealed by another key.
func TestStoredHome(t *testing.T) {
	store := &accountstest.Connections{}
	if _, _, _, ok, err := accounts.StoredHome(ctx, store, nil); ok || err != nil {
		t.Errorf("none: %v %v", ok, err)
	}
	_ = store.SaveConnection(ctx, accounts.Connection{Issuer: "https://id.example.com", ClientID: "app", Secret: []byte("plain")})
	if _, _, _, ok, err := accounts.StoredHome(ctx, store, nil); ok || err == nil {
		t.Errorf("no key: %v %v", ok, err)
	}
	if _, _, _, ok, err := accounts.StoredHome(ctx, store, accountstest.Secrets{}); ok || err == nil {
		t.Errorf("another key: %v %v", ok, err)
	}
	store.Fail = accountstest.ErrStorage
	if _, _, _, _, err := accounts.StoredHome(ctx, store, accountstest.Secrets{}); !errors.Is(err, accountstest.ErrStorage) {
		t.Errorf("store down: %v", err)
	}
}

func TestConnectionsContract(t *testing.T) {
	accountstest.RunConnection(t, &accountstest.Connections{})
}
