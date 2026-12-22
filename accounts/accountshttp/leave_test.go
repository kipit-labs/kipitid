package accountshttp_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// After the app left kipitid: someone who never signed in is pending on the people page, and gives their email with the
// link the admin hands them, for a password or a passkey.
func TestLinkGivesEmail(t *testing.T) {
	a := newApp(t, config{mail: true})
	admin := a.setUp(t)
	a.enroll(t, admin)
	const issuer = "https://id.example.com"
	a.repo.AddProvider(accounts.Provider{Name: "kipitid", Issuer: issuer})
	k := accountstest.NewKipitid(a.repo)
	eve, zoe := k.Sync(issuer, "s-eve", "Eve"), k.Sync(issuer, "s-zoe", "Zoé")
	if err := k.Leave(ctx, issuer, a.user(t, admin).ID); err != nil {
		t.Fatal(err)
	}
	var people []accounts.Account
	w := a.do(req{method: "GET", path: "/api/admin/users", cookie: admin})
	if err := json.Unmarshal(w.Body.Bytes(), &people); err != nil || len(people) != 3 {
		t.Fatalf("people: %d %s", w.Code, w.Body)
	}
	for _, p := range people {
		if p.Pending != (p.Email == "") {
			t.Errorf("%s: pending %v", p.Name, p.Pending)
		}
	}
	link := func(id string) string {
		t.Helper()
		var l struct {
			Link      string
			EmailSent bool
		}
		w := a.do(req{method: "POST", path: "/api/admin/users/" + id + "/password-link", body: "{}", cookie: admin})
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || l.Link == "" || l.EmailSent {
			t.Fatalf("link: %d %s", w.Code, w.Body)
		}
		return tokenOf(l.Link)
	}
	reset := func(token, email string) (int, string) {
		b, _ := json.Marshal(map[string]string{"token": token, "password": pw, "email": email})
		w := a.do(req{method: "POST", path: "/api/auth/password/reset", body: string(b)})
		return w.Code, code(w)
	}
	token := link(eve.ID)
	if status, c := reset(token, ""); status != http.StatusBadRequest || c != "email_required" {
		t.Errorf("no email: %d %s", status, c)
	}
	if status, c := reset(token, "admin@b.c"); status != http.StatusConflict || c != "email_taken" {
		t.Errorf("a taken email: %d %s", status, c)
	}
	if status, c := reset(token, "eve@b.c"); status != http.StatusOK {
		t.Errorf("an email: %d %s", status, c)
	}

	token = link(zoe.ID)
	w = a.do(req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"` + token + `"}`})
	var st accounts.RecoveryStart
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || !st.Email {
		t.Fatalf("options: %d %s", w.Code, w.Body)
	}
	b, _ := json.Marshal(map[string]any{"token": token, "ceremony": st.ID, "name": "Phone", "email": "zoe@b.c",
		"credential": json.RawMessage(accountstest.Answer(st.Options, "k1", zoe.ID))})
	if w := a.do(req{method: "POST", path: "/api/auth/recover", body: string(b)}); w.Code != http.StatusOK {
		t.Errorf("recover: %d %s", w.Code, w.Body)
	}
}
