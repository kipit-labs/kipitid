package http

import (
	"context"
	"net/http"
	"time"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// Connecting a kipit app from the app itself: the approval page (/connect, the web app's) reads and answers the app's
// request on the admin routes, behind the admin's second factor; the app's server then trades its code on a public
// route, its code and PKCE verifier being the credential.

// Connects are the provider's connect flow, nil while OpenID Connect is off.
type Connects interface {
	PreviewConnect(ctx context.Context, me domain.User, req provider.ConnectRequest) (provider.ConnectPreview, error)
	ApproveConnect(ctx context.Context, me domain.User, req provider.ConnectRequest, deny bool, issuer string) (string, error)
	ExchangeConnect(ctx context.Context, code, verifier string) (string, string, error)
}

// connectLimiter counts wrong codes per address: 30 in 10 minutes, as the token endpoint's wrong secrets.
var connectLimiter = accountshttp.NewLimiter(30, 10*time.Minute)

// SetConnects serves the connect flow from c; called before serving.
func (a *API) SetConnects(c Connects) { a.connects = c }

// previewConnect takes the app's request as the browser brought it to /connect.
func (a *API) previewConnect(w http.ResponseWriter, r *http.Request) {
	if a.connects == nil {
		a.fail(w, errOIDCOff)
		return
	}
	q := r.URL.Query()
	p, err := a.connects.PreviewConnect(r.Context(), a.user(r), provider.ConnectRequest{AppURL: q.Get("app_url"), Name: q.Get("name"),
		Kind: q.Get("kind"), State: q.Get("state"), CodeChallenge: q.Get("code_challenge")})
	reply(a, w, http.StatusOK, p, err)
}

func (a *API) approveConnect(w http.ResponseWriter, r *http.Request) {
	var b struct {
		provider.ConnectRequest
		Deny bool `json:"deny"`
	}
	if !decode(w, r, &b) {
		return
	}
	if a.connects == nil {
		a.fail(w, errOIDCOff)
		return
	}
	back, err := a.connects.ApproveConnect(r.Context(), a.user(r), b.ConnectRequest, b.Deny, a.cfg.AppURL)
	reply(a, w, http.StatusOK, struct {
		Redirect string `json:"redirect"`
	}{back}, err)
}

// connectToken is the app's server trading its code: public, server to server.
func (a *API) connectToken(w http.ResponseWriter, r *http.Request) {
	if connectLimiter.Failed(r) {
		tooMany(w)
		return
	}
	var b struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"codeVerifier"`
	}
	if !decode(w, r, &b) {
		return
	}
	if a.connects == nil {
		a.fail(w, errOIDCOff)
		return
	}
	id, secret, err := a.connects.ExchangeConnect(r.Context(), b.Code, b.CodeVerifier)
	if domain.IsKind(err, domain.ErrInvalid) {
		connectLimiter.Fail(r)
	}
	reply(a, w, http.StatusOK, struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}{id, secret}, err)
}
