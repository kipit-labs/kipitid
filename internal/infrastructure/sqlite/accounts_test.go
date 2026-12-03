package sqlite

import (
	"context"
	"testing"

	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// The store passes the accounts module's contract, as every app's store does.
func TestAccountsContract(t *testing.T) {
	accountstest.Run(t, func(t *testing.T) accountstest.Fixture[domain.User] {
		st := newStore(t)
		if _, err := st.CreateProvider(context.Background(), domain.ExternalProvider{Name: "Idp", Issuer: "https://idp.test", ClientID: "c", ClientSecret: []byte("sealed"), Policy: domain.ExternalLinkOnly}); err != nil {
			t.Fatal(err)
		}
		return accountstest.Fixture[domain.User]{Repo: st, Account: domain.Account, Issuer: "https://idp.test"}
	})
}
