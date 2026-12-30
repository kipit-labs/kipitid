package client

import (
	"context"
	"errors"
	"net/http"

	"github.com/kipit-labs/kipitid/social"
)

// Theme is the look an admin has the app take from kipitid, as of the last sync: the zero Theme for none, and until
// the first sync. An app with a theme of its own ignores it.
func (p *Puller) Theme() Theme {
	if t := p.theme.Load(); t != nil {
		return *t
	}
	return Theme{}
}

// pullTheme keeps the last theme when kipitid doesn't answer, and only logs: people's sync is done, a look can wait.
func (p *Puller) pullTheme(ctx context.Context) {
	var t Theme
	err := p.c.call(ctx, http.MethodGet, "/theme", nil, &t)
	if err != nil && !errors.Is(err, social.ErrNotFound) { // a kipitid older than themes has none
		if ctx.Err() == nil {
			p.Log.Warn("kipitid's theme: keeping the last one", "err", err)
		}
		return
	}
	p.theme.Store(&t)
}
