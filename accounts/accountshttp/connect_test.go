package accountshttp_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// An admin past the second factor connects the app: POST answers kipitid's page, kipitid's answer on ConnectedPath
// stores the client and lands on the admin page with ?kipitid=connected; GET shows it, DELETE removes it. A member
// gets admin_only, a refused flow lands on the page with its code.
func TestConnectRoutes(t *testing.T) {
	conn, store := &accountstest.Connector{ClientID: "kipitfit", Secret: "s"}, &accountstest.Connections{}
	a := newApp(t, config{opts: accounts.Options[user]{Connector: conn, Connection: store}})
	admin := a.setUp(t)
	a.enroll(t, admin)

	w := a.do(req{method: "GET", path: "/api/admin/kipitid", cookie: admin})
	if w.Code != http.StatusOK || w.Body.String() != "{\"issuer\":\"\",\"clientId\":\"\",\"env\":false,\"pending\":false,\"synced\":false}\n" {
		t.Fatalf("link before: %d %s", w.Code, w.Body)
	}
	w = a.do(req{method: "POST", path: "/api/admin/kipitid", body: `{"issuer":"x/y"}`, cookie: admin})
	want(t, "a bad issuer", w, http.StatusBadRequest, "invalid_issuer")

	w = a.do(req{method: "POST", path: "/api/admin/kipitid", body: `{"issuer":"id.example.com","page":"/settings"}`, cookie: admin})
	var start struct{ Redirect string }
	if err := json.Unmarshal(w.Body.Bytes(), &start); err != nil || w.Code != http.StatusOK {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	to, _ := url.Parse(start.Redirect)
	back := url.Values{"code": {accountstest.Code}, "state": {to.Query().Get("state")}, "iss": {"https://id.example.com"}}

	member := invite(t, a, admin, "member@b.c")
	w = a.do(req{method: "GET", path: accountshttp.ConnectedPath + "?" + back.Encode(), cookie: member})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?kipitid_error=admin_only" {
		t.Fatalf("a member's answer: %d %s", w.Code, w.Header())
	}
	w = a.do(req{method: "GET", path: accountshttp.ConnectedPath + "?" + back.Encode(), cookie: admin})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/settings?kipitid=connected" {
		t.Fatalf("answer: %d %s", w.Code, w.Header())
	}
	if c, err := store.Connection(ctx); err != nil || c.ClientID != "kipitfit" {
		t.Fatalf("stored %+v, %v", c, err)
	}
	w = a.do(req{method: "GET", path: accountshttp.ConnectedPath + "?" + back.Encode(), cookie: admin})
	if w.Header().Get("Location") != "/?kipitid_error=connect_expired" {
		t.Errorf("again: %s", w.Header())
	}
	var l accounts.KipitidLink
	w = a.do(req{method: "GET", path: "/api/admin/kipitid", cookie: admin})
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || l.ClientID != "kipitfit" || !l.Pending {
		t.Errorf("link: %d %s", w.Code, w.Body)
	}
	w = a.do(req{method: "DELETE", path: "/api/admin/kipitid", cookie: admin})
	if w.Code != http.StatusNoContent {
		t.Errorf("disconnect: %d %s", w.Code, w.Body)
	}
	w = a.do(req{method: "GET", path: accountshttp.ConnectedPath, body: ""})
	want(t, "signed out", w, http.StatusUnauthorized, "signed_out")
}
