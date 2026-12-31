package clienttest

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	return k.signPass(k.ClientID, caller, subject, write, time.Now().Add(passTTL))
}

func (k *Kipitid) signPass(app, caller, subject string, write bool, until time.Time) string {
	claims, _ := json.Marshal(map[string]any{"iss": client.PassIssuer(k.URL), "aud": app, "sub": subject, "client_id": caller,
		"write": write, "jti": random(), "iat": time.Now().Unix(), "exp": until.Unix()})
	head, _ := json.Marshal(map[string]string{"alg": oidc.RS256, "kid": keyID, "typ": client.PassType})
	signed := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(claims)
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
	i := slices.IndexFunc(k.callable, func(a client.CallableApp) bool { return a.ID == b.App && (a.Write || !b.Write) })
	switch {
	case i < 0:
		refuse("call_refused")
	case b.SID == "" || k.over[b.SID] || k.acting(b.Subject) != nil:
		refuse("session_over")
	default:
		until := time.Now().Add(passTTL)
		writeJSON(w, http.StatusOK, client.Pass{Token: k.signPass(b.App, k.ClientID, b.Subject, b.Write, until),
			URL: k.callable[i].URL, ExpiresAt: until})
	}
}
