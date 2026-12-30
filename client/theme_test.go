package client_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/client"
)

// The theme follows each sync. kipitid failing to give it keeps the last one and fails no sync; one too old to have
// themes is no theme, without a word.
func TestTheme(t *testing.T) {
	e := newSyncEnv(t)
	var log bytes.Buffer
	e.p.Log = slog.New(slog.NewTextHandler(&log, nil))
	nord := client.Theme{Accent: "#4c6a92", AccentDark: "#88c0d0", Tint: "#4c566a", Radius: "large", Font: "serif", Density: "compact"}
	if got := e.p.Theme(); got != (client.Theme{}) {
		t.Errorf("before a sync: %+v", got)
	}
	for _, c := range []struct {
		what   string
		theme  *client.Theme
		status int
		want   client.Theme
		logs   bool
	}{
		{"an older kipitid", nil, 0, client.Theme{}, false},
		{"switched on", &nord, 0, nord, false},
		{"kipitid failing", &client.Theme{}, http.StatusInternalServerError, nord, true},
		{"switched off", &client.Theme{}, 0, client.Theme{}, false},
	} {
		log.Reset()
		e.k.theme, e.k.themeStatus = c.theme, c.status
		e.sync(t)
		if got := e.p.Theme(); got != c.want || strings.Contains(log.String(), "theme") != c.logs {
			t.Errorf("%s: %+v, logged %q", c.what, got, log.String())
		}
	}

	// People's sync failing leaves the theme alone too.
	e.k.theme = &nord
	e.sync(t)
	e.k.status = http.StatusInternalServerError
	if err := e.p.Sync(context.Background()); err == nil || e.p.Theme() != nord {
		t.Errorf("kipitid down: %v, %+v", err, e.p.Theme())
	}
}
