package accountstest_test

import (
	"fmt"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// recorder is a test whose failures are kept, to check NoSecrets fails.
type recorder struct {
	testing.TB
	failed []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.failed = append(r.failed, fmt.Sprintf(format, args...))
}

func TestNoSecrets(t *testing.T) {
	type clean struct {
		accounts.Account
		Unit   string `json:"unit"`
		APIKey string `json:"-"`
	}
	type keyed struct {
		accounts.Account
		Hash string `json:"password_hash"`
	}
	type valued struct {
		accounts.Account
		APIKey string `json:"key"`
	}
	type nested struct {
		accounts.Account
		Extra struct {
			TOTPSecret string `json:"totpSecret"`
		} `json:"extra"`
	}
	a := accounts.Account{ID: "u1", Email: "a@b.c", PasswordHash: "hashed:secret", TOTPSecret: "sealed-totp"}
	for name, c := range map[string]struct {
		u      any
		secret []string
		fails  bool
	}{
		"clean":                {clean{Account: a, Unit: "kg", APIKey: "k-123"}, []string{"APIKey"}, false},
		"clean pointer":        {&clean{Account: a, APIKey: "k-123"}, []string{"APIKey"}, false},
		"hash under a new key": {keyed{Account: a, Hash: "x"}, nil, true},
		"secret's value":       {valued{Account: a, APIKey: "k-123"}, []string{"APIKey"}, true},
		"nested key":           {nested{Account: a}, nil, true},
		"not marshalable":      {func() {}, nil, true},
	} {
		r := &recorder{TB: t}
		accountstest.NoSecrets(r, c.u, c.secret...)
		if failed := len(r.failed) > 0; failed != c.fails {
			t.Errorf("%s: failed %v: %v", name, failed, r.failed)
		}
	}
}
