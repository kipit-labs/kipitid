package accountstest_test

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// user stands for an app's user type: the account and the app's own settings.
type user struct {
	accounts.Account
	Unit string
}

func account(u *user) *accounts.Account { return &u.Account }

func TestFake(t *testing.T) {
	accountstest.Run(t, func(*testing.T) accountstest.Fixture[user] {
		return accountstest.Fixture[user]{Repo: accountstest.NewFake(account, time.Now), Account: account}
	})
}
