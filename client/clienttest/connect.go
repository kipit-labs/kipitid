package clienttest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/kipit-labs/kipitid/client"
)

// The fake kipitid connects apps as kipitid does, its admin approving at once: GET /connect sends the browser back
// to the app's client.ConnectedPath with a code, POST /api/connect/token trades it and the PKCE verifier for the
// Provider's ClientID and ClientSecret.

func (k *Kipitid) serveConnect() {
	k.mux.HandleFunc("GET /connect", k.approveConnect)
	k.mux.HandleFunc("POST /api/connect/token", k.connectToken)
}

func (k *Kipitid) approveConnect(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	app := strings.TrimSuffix(q.Get("app_url"), "/")
	if app == "" || q.Get("state") == "" || q.Get("code_challenge") == "" {
		http.Error(w, "invalid_connect_request", http.StatusBadRequest)
		return
	}
	code := random()
	k.mu.Lock()
	k.connects[code] = q.Get("code_challenge")
	k.mu.Unlock()
	back := url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {k.URL}}
	http.Redirect(w, r, app+client.ConnectedPath+"?"+back.Encode(), http.StatusFound)
}

func (k *Kipitid) connectToken(w http.ResponseWriter, r *http.Request) {
	var b struct{ Code, CodeVerifier string }
	_ = json.NewDecoder(r.Body).Decode(&b)
	k.mu.Lock()
	challenge, ok := k.connects[b.Code]
	delete(k.connects, b.Code)
	k.mu.Unlock()
	sum := sha256.Sum256([]byte(b.CodeVerifier))
	if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
		writeJSON(w, http.StatusBadRequest, invalid("connect_code_invalid", "this code is unknown, used or expired"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"clientId": k.ClientID, "clientSecret": k.ClientSecret})
}
