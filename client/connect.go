package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Connecting an app to kipitid from its admin pages (accounts.Connector, through the app's adapter): Start reads
// kipitid's discovery for where its admin approves the app, Exchange trades the code kipitid sent the browser back
// with for the app's client.

// ConnectedPath is where kipitid sends the admin's browser back, under the app's URL (accountshttp.ConnectedPath).
const ConnectedPath = "/api/kipitid/connected"

// ConnectRequest is the app asking to be connected: its URL, name, kind (the client ID it suggests), and the flow's
// state and PKCE challenge (S256). Its fields are accounts.ConnectRequest's: one converts to the other.
type ConnectRequest struct {
	AppURL, Name, Kind, State, Challenge string
}

// Connector reaches kipitid; its HTTPClient nil is a client with a timeout.
type Connector struct {
	HTTPClient *http.Client
}

func (c Connector) http() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: timeout}
}

// Start is kipitid's page where its admin approves r, from issuer's discovery; ErrNotKipitid when issuer answers
// without one.
func (c Connector) Start(ctx context.Context, issuer string, r ConnectRequest) (string, error) {
	issuer = strings.TrimSuffix(issuer, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return "", err
	}
	res, err := c.http().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 {
		return "", fmt.Errorf("client: %s's discovery: %s", issuer, res.Status)
	}
	var doc struct {
		Issuer  string `json:"issuer"`
		Connect string `json:"kipitid_connect_endpoint"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&doc) != nil || doc.Issuer != issuer {
		return "", fmt.Errorf("%w: no OpenID Connect discovery at %s", ErrNotKipitid, issuer)
	}
	// The approval page is kipitid's own: a discovery naming another site's is refused.
	if !strings.HasPrefix(doc.Connect, issuer+"/") {
		return "", fmt.Errorf("%w: %s has no connect endpoint of its own", ErrNotKipitid, issuer)
	}
	q := url.Values{"app_url": {r.AppURL}, "name": {r.Name}, "kind": {r.Kind}, "state": {r.State}, "code_challenge": {r.Challenge}}
	return doc.Connect + "?" + q.Encode(), nil
}

// Exchange trades code and the flow's PKCE verifier for the app's client at issuer.
func (c Connector) Exchange(ctx context.Context, issuer, code, verifier string) (clientID, secret string, err error) {
	body, _ := json.Marshal(map[string]string{"code": code, "codeVerifier": verifier})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(issuer, "/")+"/api/connect/token", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http().Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		e := &APIError{Status: res.StatusCode}
		_ = json.NewDecoder(res.Body).Decode(e)
		return "", "", e
	}
	var out struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return "", "", fmt.Errorf("client: %s's connect answer: %w", issuer, err)
	}
	if out.ClientID == "" || out.ClientSecret == "" {
		return "", "", fmt.Errorf("client: %s gave no client", issuer)
	}
	return out.ClientID, out.ClientSecret, nil
}
