// Package poke tells apps that people changed: an empty POST to the poke URL of their client.
package poke

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Poker POSTs nothing to an app. The URLs come from KIPITID_CLIENTS, the admin's config, never from a request: on
// the project network, server to server. A redirect isn't followed, so a poke goes nowhere else than configured.
type Poker struct{ http *http.Client }

var _ domain.Poker = Poker{}

func New() Poker {
	return Poker{http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Poke answers once the app took it, or ctx (its deadline) ends.
func (p Poker) Poke(ctx context.Context, to string) error {
	if u, err := url.Parse(to); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("poke %q: not an http(s) URL", to)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, http.NoBody)
	if err != nil {
		return err
	}
	res, err := p.http.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("poke %s: %s", to, res.Status)
	}
	return nil
}
