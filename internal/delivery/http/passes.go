package http

import (
	"context"
	"crypto/rsa"
	"net/http"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// Calls is what kipit apps may do in each other (provider.Service).
type Calls interface {
	Callable(ctx context.Context, caller string) ([]provider.CallableApp, error)
	NewPass(ctx context.Context, r provider.PassRequest) (provider.Pass, error)
	// SigningKey is the newest key, which signs the ID tokens too: a pass is told apart by its issuer and type.
	SigningKey(ctx context.Context) (string, *rsa.PrivateKey, error)
}

type passes struct {
	issuer string
	calls  Calls
}

func newPasses(issuer string, calls Calls) *passes {
	return &passes{issuer: kipitid.PassIssuer(issuer), calls: calls}
}

func (h *apps) callable(w http.ResponseWriter, r *http.Request) {
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	list, err := h.passes.calls.Callable(r.Context(), client)
	out := make([]kipitid.CallableApp, len(list))
	for i, a := range list {
		out[i] = kipitid.CallableApp{ID: a.ID, Name: a.Name, URL: a.URL, Write: a.Write, Full: a.Full}
	}
	reply(h.api, w, http.StatusOK, out, err)
}

func (h *apps) pass(w http.ResponseWriter, r *http.Request) {
	var b kipitid.PassRequest
	if !decode(w, r, &b) {
		return
	}
	client, _, _ := r.BasicAuth() // checked by ServeHTTP
	p, err := h.passes.calls.NewPass(r.Context(), provider.PassRequest{Caller: client, Subject: b.Subject, SessionID: b.SID,
		App: b.App, Write: b.Write, Full: b.Full})
	if err != nil {
		h.fail(w, err)
		return
	}
	token, err := h.passes.sign(r.Context(), p)
	reply(h.api, w, http.StatusOK, kipitid.Pass{Token: token, URL: p.URL, ExpiresAt: p.ExpiresAt}, err)
}

// sign makes p's token. Its issuer isn't kipitid's: whoever reads ID or access tokens, kipitid's own userinfo included,
// checks that before anything else, so a pass is neither, nor is either a pass.
func (s *passes) sign(ctx context.Context, p provider.Pass) (string, error) {
	id, key, err := s.calls.SigningKey(ctx)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: provider.Algorithm, Key: jose.JSONWebKey{Key: key, KeyID: id}},
		(&jose.SignerOptions{}).WithType(kipitid.PassType))
	if err != nil {
		return "", err
	}
	return jwt.Signed(signer).Claims(jwt.Claims{Issuer: s.issuer, Subject: p.Subject, Audience: jwt.Audience{p.App}, ID: p.ID,
		IssuedAt: jwt.NewNumericDate(p.IssuedAt), Expiry: jwt.NewNumericDate(p.ExpiresAt)}).
		Claims(kipitid.PassExtra{Caller: p.Caller, Write: p.Write, Full: p.Full, SID: p.SessionID, Email: p.Email,
			Name: p.Name, Username: p.Username}).Serialize()
}
