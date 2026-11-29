package client_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
)

var someone = client.Identity{Subject: "ana-sub", Email: "ana@example.com", Name: "Ana", IDToken: "eyJ"}

// linkClient is a client on a clock the test moves.
func linkClient(secure bool) (*client.Client, *time.Time) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	c := client.New(client.Config{Issuer: "https://id.example.com", ClientID: clientID, ClientSecret: secret,
		AppURL: "https://app.example.com", SecureCookies: secure}, &fakeApp{})
	client.SetNow(c, func() time.Time { return now })
	return c, &now
}

// hold holds id in a new browser and returns the browser's cookie.
func hold(t *testing.T, c *client.Client, id client.Identity, earlier ...*http.Cookie) *http.Cookie {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", client.CallbackPath, nil)
	for _, ck := range earlier {
		r.AddCookie(ck)
	}
	c.HoldLink(w, r, id)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %+v", cookies)
	}
	return cookies[0]
}

func linkRequest(ck *http.Cookie) *http.Request {
	r := httptest.NewRequest("POST", client.LinkPath, nil)
	if ck != nil {
		r.AddCookie(ck)
	}
	return r
}

// A held sign-in is the browser's: its cookie finds it, for 5 minutes; another browser, a forged cookie, or a later
// one finds nothing.
func TestPendingLink(t *testing.T) {
	for _, tc := range []struct {
		name   string
		after  time.Duration
		cookie func(held *http.Cookie) *http.Cookie
		want   bool
	}{
		{name: "right away", want: true},
		{name: "four minutes later", after: 4*time.Minute + 59*time.Second, want: true},
		{name: "five minutes later", after: 5 * time.Minute},
		{name: "another browser", cookie: func(*http.Cookie) *http.Cookie { return nil }},
		{name: "a forged cookie", cookie: func(h *http.Cookie) *http.Cookie {
			return &http.Cookie{Name: h.Name, Value: "forged"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, now := linkClient(false)
			ck := hold(t, c, someone)
			if tc.cookie != nil {
				ck = tc.cookie(ck)
			}
			*now = now.Add(tc.after)
			id, ok := c.PendingLink(linkRequest(ck))
			if ok != tc.want || ok && id != someone {
				t.Errorf("pending = %+v, %v; want %v", id, ok, tc.want)
			}
			_, release, ok := c.ClaimLink(linkRequest(ck))
			if ok != tc.want {
				t.Errorf("claimed = %v, want %v", ok, tc.want)
			}
			if ok {
				release(true)
			}
		})
	}
}

// A held sign-in is used once, by one request at a time: a second request while the first checks the password
// gets nothing, a wrong password gives it back for another try, and a link (or a cancel) ends it.
func TestClaimLink(t *testing.T) {
	c, _ := linkClient(false)
	ck := hold(t, c, someone)
	id, release, ok := c.ClaimLink(linkRequest(ck))
	if !ok || id != someone {
		t.Fatalf("claim = %+v, %v", id, ok)
	}
	if _, _, ok := c.ClaimLink(linkRequest(ck)); ok {
		t.Error("claimed twice at once")
	}
	if _, ok := c.PendingLink(linkRequest(ck)); !ok {
		t.Error("not pending while claimed")
	}
	release(false)
	_, release, ok = c.ClaimLink(linkRequest(ck))
	if !ok {
		t.Fatal("not given back")
	}
	release(true)
	release(true) // a second release changes nothing
	if _, _, ok := c.ClaimLink(linkRequest(ck)); ok {
		t.Error("claimed after it ended")
	}
	if _, ok := c.PendingLink(linkRequest(ck)); ok {
		t.Error("pending after it ended")
	}
}

// A claim given back after it expired is gone, not held anew.
func TestClaimLinkExpires(t *testing.T) {
	c, now := linkClient(false)
	ck := hold(t, c, someone)
	_, release, _ := c.ClaimLink(linkRequest(ck))
	*now = now.Add(6 * time.Minute)
	release(false)
	if _, _, ok := c.ClaimLink(linkRequest(ck)); ok {
		t.Error("claimed after it expired")
	}
}

// A new sign-in in the same browser replaces its held one; other browsers keep theirs.
func TestHoldLinkReplaces(t *testing.T) {
	c, _ := linkClient(false)
	first := hold(t, c, someone)
	other := hold(t, c, client.Identity{Subject: "bo-sub"})
	bo := someone
	bo.Subject = "ana-again"
	second := hold(t, c, bo, first)
	if _, ok := c.PendingLink(linkRequest(first)); ok {
		t.Error("the replaced one is still pending")
	}
	if id, ok := c.PendingLink(linkRequest(second)); !ok || id.Subject != "ana-again" {
		t.Errorf("the new one = %+v, %v", id, ok)
	}
	if id, ok := c.PendingLink(linkRequest(other)); !ok || id.Subject != "bo-sub" {
		t.Errorf("another browser's = %+v, %v", id, ok)
	}
}

// Expired held sign-ins are forgotten when the next one is held, so they don't pile up.
func TestHoldLinkForgetsExpired(t *testing.T) {
	c, now := linkClient(false)
	for range 3 {
		hold(t, c, someone)
	}
	*now = now.Add(5 * time.Minute)
	hold(t, c, someone)
	if n := client.HeldLinks(c); n != 1 {
		t.Errorf("%d held", n)
	}
}

// The store holds a bounded number of sign-ins: past it, the oldest is dropped, so a flood of sign-ins can't grow
// it without end. The others, the newest included, stay.
func TestHoldLinkCapped(t *testing.T) {
	c, now := linkClient(false)
	client.SetMaxLinks(c, 3)
	var held []*http.Cookie
	for range 5 {
		held = append(held, hold(t, c, someone))
		*now = now.Add(time.Second)
	}
	if n := client.HeldLinks(c); n != 3 {
		t.Errorf("%d held, want 3", n)
	}
	for i, ck := range held {
		if _, ok := c.PendingLink(linkRequest(ck)); ok != (i >= 2) {
			t.Errorf("sign-in %d pending: %v", i, ok)
		}
	}
	// One dropped makes room: none of the others goes.
	c.DropLink(httptest.NewRecorder(), linkRequest(held[3]))
	newest := hold(t, c, someone)
	for _, ck := range []*http.Cookie{held[2], held[4], newest} {
		if _, ok := c.PendingLink(linkRequest(ck)); !ok {
			t.Errorf("%s dropped", ck.Value)
		}
	}
}

// DropLink ends the browser's held sign-in and clears its cookie, held or not.
func TestDropLink(t *testing.T) {
	c, _ := linkClient(false)
	ck := hold(t, c, someone)
	for range 2 {
		w := httptest.NewRecorder()
		c.DropLink(w, linkRequest(ck))
		if cookies := w.Result().Cookies(); len(cookies) != 1 || cookies[0].Name != ck.Name || cookies[0].MaxAge != -1 {
			t.Errorf("cookies = %+v", cookies)
		}
	}
	if _, ok := c.PendingLink(linkRequest(ck)); ok {
		t.Error("pending after dropping it")
	}
}

// The cookie is HttpOnly and Lax; with secure cookies it is __Host- (a sibling subdomain can't plant one) on /, and
// the plain name is ignored. Otherwise it is sent to LinkPath only.
func TestLinkCookie(t *testing.T) {
	for _, tc := range []struct {
		secure     bool
		name, path string
	}{
		{secure: true, name: "__Host-kipitid_link", path: "/"},
		{secure: false, name: "kipitid_link", path: client.LinkPath},
	} {
		c, _ := linkClient(tc.secure)
		ck := hold(t, c, someone)
		if ck.Name != tc.name || ck.Path != tc.path || ck.Secure != tc.secure || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode ||
			ck.Domain != "" || ck.MaxAge != 300 {
			t.Errorf("secure %v: cookie = %+v", tc.secure, ck)
		}
		if !tc.secure {
			continue
		}
		plain := &http.Cookie{Name: "kipitid_link", Value: ck.Value}
		if _, ok := c.PendingLink(linkRequest(plain)); ok {
			t.Error("found by the plain name")
		}
		if _, ok := c.PendingLink(linkRequest(ck)); !ok {
			t.Error("not found by its own name")
		}
	}
}
