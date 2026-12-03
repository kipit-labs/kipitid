package sqlite

import (
	"testing"

	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// The store passes the accounts module's contract, as every app's store does.
func TestAccountsContract(t *testing.T) {
	accountstest.Run(t, func(t *testing.T) accountstest.Fixture[domain.User] {
		return accountstest.Fixture[domain.User]{Repo: newStore(t), Account: domain.Account}
	})
}
