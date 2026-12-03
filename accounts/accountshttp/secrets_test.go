package accountshttp_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// does.
func TestNoSecretsSent(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	a.enroll(t, admin)
	u, err := a.repo.GetUser(ctx, a.user(t, admin).ID)
	if err != nil || u.PasswordHash == "" || u.TOTPSecret == "" {
		t.Fatalf("%+v, %v", u, err)
	}
	accountstest.NoSecrets(t, u)
	for _, r := range []req{
		{method: "GET", path: "/api/me", cookie: admin},
		{method: "GET", path: "/api/auth/state", cookie: admin},
		{method: "GET", path: "/api/admin/users", cookie: admin},
	} {
		w := a.do(r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", r.path, w.Code, w.Body)
		}
		accountstest.NoSecrets(t, json.RawMessage(w.Body.Bytes()))
		for _, secret := range []string{u.PasswordHash, u.TOTPSecret} {
			if strings.Contains(w.Body.String(), secret) {
				t.Errorf("%s sends a secret", r.path)
			}
		}
	}
}
