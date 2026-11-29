package http

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

// An invite's page asks which email it is for with the token in the body, never the URL; a wrong token counts
// against the network like a wrong password, so the preview is no way to guess tokens.
func TestPreviewInvite(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin, _, err := a.auth.Authenticate(context.Background(), setUp(t, a))
	if err != nil {
		t.Fatal(err)
	}
	inv, err := a.auth.CreateInvite(context.Background(), admin, "ana@b.c", false)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := url.QueryUnescape(strings.SplitN(inv.Link, "#token=", 2)[1])
	preview := func(body, remote string) *httptest.ResponseRecorder {
		return do(a, req{method: "POST", path: "/api/invites/preview", body: body, remote: remote})
	}
	ok := `{"token":"` + token + `"}`
	w := preview(ok, "")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"email":"ana@b.c"}` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview: %d %s %v", w.Code, w.Body, w.Header())
	}
	want(t, "no body", do(a, req{method: "POST", path: "/api/invites/preview?token=" + url.QueryEscape(token), remote: "198.51.100.1:1234"}), http.StatusBadRequest, "invalid_body")
	want(t, "cross-origin", do(a, req{method: "POST", path: "/api/invites/preview", body: ok, header: map[string]string{"Origin": "https://evil.example"}}),
		http.StatusForbidden, "cross_origin")
	for i := range 10 {
		want(t, fmt.Sprint("guess ", i), preview(fmt.Sprintf(`{"token":"guess%d"}`, i), ""), http.StatusBadRequest, "invalid_invite")
	}
	want(t, "after 10 guesses, even the right token", preview(ok, ""), http.StatusTooManyRequests, "too_many_attempts")
	if w := preview(ok, "203.0.113.9:1234"); w.Code != http.StatusOK {
		t.Errorf("another network: %d %s", w.Code, w.Body)
	}
}
