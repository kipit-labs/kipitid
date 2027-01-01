package clienttest

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/kipit-labs/kipitid/client"
)

const passTTL = 5 * time.Minute

// Allow is an admin letting the app call a: with ID its client id, and URL where the test serves it. Allowed again, a
// replaces the last one.
func (k *Kipitid) Allow(a client.CallableApp) {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	k.callable = append(slices.DeleteFunc(k.callable, func(old client.CallableApp) bool { return old.ID == a.ID }), a)
}

// PassFrom is a pass the app caller got to act in the app under test as subject, as VerifyPass takes it.
func (k *Kipitid) PassFrom(caller, subject string, write bool) string {
	return k.signPass(k.ClientID, subject, client.PassExtra{Caller: caller, Write: write}, time.Now().Add(passTTL))
}

// FullPassFrom is a full pass the app caller got to act in the app under test as u, as VerifyFullPass takes it. Of u, it
// says the Subject, Email, Name, Username and SID.
func (k *Kipitid) FullPassFrom(caller string, u *User) string {
	return k.signPass(k.ClientID, u.Subject, fullExtra(caller, u), time.Now().Add(passTTL))
}

func fullExtra(caller string, u *User) client.PassExtra {
	return client.PassExtra{Caller: caller, Write: true, Full: true, SID: u.SID, Email: u.Email, Name: u.Name, Username: u.Username}
}

func (k *Kipitid) signPass(app, subject string, extra client.PassExtra, until time.Time) string {
	claims := map[string]any{}
	raw, _ := json.Marshal(extra)
	_ = json.Unmarshal(raw, &claims)
	maps.Copy(claims, map[string]any{"iss": client.PassIssuer(k.URL), "aud": app, "sub": subject, "jti": random(),
		"iat": time.Now().Unix(), "exp": until.Unix()})
	raw, _ = json.Marshal(claims)
	head, _ := json.Marshal(map[string]string{"alg": oidc.RS256, "kid": keyID, "typ": client.PassType})
	signed := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(signed))
	sig, _ := rsa.SignPKCS1v15(nil, k.key, crypto.SHA256, sum[:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (k *Kipitid) apps(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, append([]client.CallableApp{}, k.callable...))
}

func (k *Kipitid) pass(w http.ResponseWriter, r *http.Request) {
	var b client.PassRequest
	_ = json.NewDecoder(r.Body).Decode(&b)
	refuse := func(code string) {
		k.fail(w, &client.APIError{Status: http.StatusForbidden, Code: code, Message: fmt.Sprintf("%s: %+v", code, b)})
	}
	i := slices.IndexFunc(k.callable, func(a client.CallableApp) bool {
		return a.ID == b.App && (a.Write || a.Full || !b.Write) && (a.Full || !b.Full)
	})
	switch {
	case i < 0:
		refuse("call_refused")
	case b.SID == "" || k.over[b.SID] || k.acting(b.Subject) != nil:
		refuse("session_over")
	default:
		until := time.Now().Add(passTTL)
		extra := client.PassExtra{Caller: k.ClientID, Write: b.Write}
		if b.Full {
			extra = fullExtra(k.ClientID, &User{Subject: b.Subject, SID: b.SID, Email: b.Subject + "@kipitid.test", Name: k.users[b.Subject].Name})
		}
		writeJSON(w, http.StatusOK, client.Pass{Token: k.signPass(b.App, b.Subject, extra, until),
			URL: k.callable[i].URL, ExpiresAt: until})
	}
}
