// Package clienttest is a fake OpenID Connect provider for the tests of an app signing in with kipitid: the code
// flow with PKCE, RS256 ID tokens and sign-out, served by httptest, with no kipitid to run.
package clienttest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
)

const keyID = "clienttest"

// User is a person of the provider.
type User struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	// Username is their preferred_username; empty leaves it out.
	Username string
	Groups   []string
	// AuthTime is when they last signed in at the provider, as SignIn reads it: zero is then. An authorization with
	// prompt=login signs them in again, now.
	AuthTime time.Time
	// SID is their session at the provider, the ID token's sid (Identity.SID); empty leaves it out.
	SID string
	// AMR is how they signed in there, the ID token's amr (Identity.AMR); nil leaves it out.
	AMR []string
}

// Provider is the fake. Its one browser session is whoever SignIn last signed in: an authorization then answers
// at once, as kipitid does for someone signed in already, or login_required when no one is.
type Provider struct {
	// URL is the issuer.
	URL                    string
	ClientID, ClientSecret string

	key  *rsa.PrivateKey
	keys *oidctest.Server
	mux  *http.ServeMux

	mu        sync.Mutex
	user      *User
	authTime  time.Time
	codes     map[string]grant
	signedOut []string
	tamper    func(claims map[string]any)
	// changes is kipitid_changes_endpoint, set by NewKipitid: without it the app only signs people in.
	changes string
	// connects are the codes of apps connected, by their PKCE challenge (NewKipitid's).
	connects map[string]string
}

type grant struct {
	user                       User
	redirect, challenge, nonce string
	authTime                   time.Time
}

// New serves a provider with one confidential client until the test ends.
func New(t testing.TB, clientID, clientSecret string) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{ClientID: clientID, ClientSecret: clientSecret, key: key, codes: map[string]grant{},
		keys: &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: keyID, Algorithm: oidc.RS256}}}}
	mux := http.NewServeMux()
	p.mux = mux
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.Handle("GET /keys", p.keys)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("GET /end_session", p.endSession)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p.URL = srv.URL
	p.keys.SetIssuer(srv.URL)
	return p
}

// SignIn signs u in at the provider; nil signs everyone out.
func (p *Provider) SignIn(u *User) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.user, p.authTime = u, time.Now()
	if u != nil && !u.AuthTime.IsZero() {
		p.authTime = u.AuthTime
	}
}

// SignedIn is who is signed in at the provider, nil for no one.
func (p *Provider) SignedIn() *User {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.user
}

// SignedOut are the ID tokens apps signed out with (id_token_hint), oldest first.
func (p *Provider) SignedOut() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.signedOut...)
}

// Tamper changes the claims of the ID tokens issued from now on (nil stops), to check an app refuses bad ones.
func (p *Provider) Tamper(f func(claims map[string]any)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tamper = f
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	changes := p.changes
	p.mu.Unlock()
	doc := map[string]any{
		"issuer":                                         p.URL,
		"authorization_endpoint":                         p.URL + "/authorize",
		"token_endpoint":                                 p.URL + "/token",
		"jwks_uri":                                       p.URL + "/keys",
		"end_session_endpoint":                           p.URL + "/end_session",
		"response_types_supported":                       []string{"code"},
		"subject_types_supported":                        []string{"public"},
		"id_token_signing_alg_values_supported":          []string{oidc.RS256},
		"code_challenge_methods_supported":               []string{"S256"},
		"authorization_response_iss_parameter_supported": true,
	}
	if changes != "" {
		doc["kipitid_changes_endpoint"] = changes
		doc["kipitid_connect_endpoint"] = p.URL + "/connect"
	}
	writeJSON(w, http.StatusOK, doc)
}

func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if q.Get("client_id") != p.ClientID || err != nil || !back.IsAbs() || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	res := url.Values{"state": {q.Get("state")}, "iss": {p.URL}}
	p.mu.Lock()
	if p.user == nil {
		res.Set("error", "login_required")
	} else {
		code := random()
		if q.Get("prompt") == "login" {
			p.authTime = time.Now()
		}
		p.codes[code] = grant{user: *p.user, redirect: back.String(), challenge: q.Get("code_challenge"), nonce: q.Get("nonce"),
			authTime: p.authTime}
		res.Set("code", code)
	}
	p.mu.Unlock()
	back.RawQuery = res.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostFormValue("client_id"), r.PostFormValue("client_secret")
	}
	if id != p.ClientID || secret != p.ClientSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	p.mu.Lock()
	g, found := p.codes[r.PostFormValue("code")]
	delete(p.codes, r.PostFormValue("code"))
	tamper := p.tamper
	p.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !found || r.PostFormValue("grant_type") != "authorization_code" || r.PostFormValue("redirect_uri") != g.redirect ||
		base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	now := time.Now()
	claims := map[string]any{"iss": p.URL, "sub": g.user.Subject, "aud": p.ClientID, "iat": now.Unix(),
		"exp": now.Add(10 * time.Minute).Unix(), "nonce": g.nonce, "auth_time": g.authTime.Unix(), "email": g.user.Email,
		"email_verified": g.user.EmailVerified, "name": g.user.Name, "groups": g.user.Groups}
	if g.user.Username != "" {
		claims["preferred_username"] = g.user.Username
	}
	if g.user.SID != "" {
		claims["sid"] = g.user.SID
	}
	if g.user.AMR != nil {
		claims["amr"] = g.user.AMR
	}
	if tamper != nil {
		tamper(claims)
	}
	raw, _ := json.Marshal(claims)
	writeJSON(w, http.StatusOK, map[string]any{"access_token": random(), "token_type": "Bearer", "expires_in": 600,
		"id_token": oidctest.SignIDToken(p.key, keyID, oidc.RS256, string(raw))})
}

// endSession signs the browser out and sends it back where the app asked.
func (p *Provider) endSession(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.user = nil
	p.signedOut = append(p.signedOut, r.URL.Query().Get("id_token_hint"))
	p.mu.Unlock()
	if back := r.URL.Query().Get("post_logout_redirect_uri"); back != "" {
		http.Redirect(w, r, back, http.StatusFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func random() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
