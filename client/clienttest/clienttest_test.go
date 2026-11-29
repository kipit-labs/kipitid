package clienttest

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The fake refuses what a real provider would, so an app's bug doesn't pass its tests.
func TestProviderRefuses(t *testing.T) {
	p := New(t, "fit", "secret")
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	good := url.Values{"client_id": {"fit"}, "redirect_uri": {"http://app.test/cb"}, "response_type": {"code"},
		"code_challenge_method": {"S256"}, "code_challenge": {"c"}, "state": {"s"}}
	for _, drop := range []string{"client_id", "redirect_uri", "code_challenge", "state"} {
		q := url.Values{}
		for k, v := range good {
			if k != drop {
				q[k] = v
			}
		}
		res, err := noRedirect.Get(p.URL + "/authorize?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("authorize without %s: %d", drop, res.StatusCode)
		}
	}

	for name, form := range map[string]url.Values{
		"wrong secret": {"client_id": {"fit"}, "client_secret": {"guess"}},
		"unknown code": {"client_id": {"fit"}, "client_secret": {"secret"}, "grant_type": {"authorization_code"}, "code": {"x"}},
	} {
		res, err := http.PostForm(p.URL+"/token", form)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode < 400 {
			t.Errorf("token with %s: %d", name, res.StatusCode)
		}
	}

	res, err := http.Get(p.URL + "/end_session")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent || len(p.SignedOut()) != 1 || !strings.HasPrefix(p.URL, "http://") {
		t.Errorf("end session with nowhere to go back: %d, %v", res.StatusCode, p.SignedOut())
	}
}
