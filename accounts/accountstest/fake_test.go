package accountstest_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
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

// dropsMFA is a store whose GetUserByEmail forgets the second factor, which Login reads: it must fail the contract.
type dropsMFA struct{ *accountstest.Fake[user] }

func (d dropsMFA) GetUserByEmail(ctx context.Context, email string) (user, error) {
	u, err := d.Fake.GetUserByEmail(ctx, email)
	u.MFA = false
	return u, err
}

// The contract catches a getter that drops a field: run on dropsMFA (in a child process, since a contract failure
// fails its test), it fails, naming the getter and the field.
func TestContractCatchesDroppedField(t *testing.T) {
	if os.Getenv("ACCOUNTSTEST_DROPS_MFA") == "1" {
		accountstest.Run(t, func(*testing.T) accountstest.Fixture[user] {
			return accountstest.Fixture[user]{Repo: dropsMFA{accountstest.NewFake(account, time.Now)}, Account: account}
		})
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestContractCatchesDroppedField$", "-test.count=1")
	cmd.Env = append(os.Environ(), "ACCOUNTSTEST_DROPS_MFA=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "GetUserByEmail(bo@example.com): MFA differs") {
		t.Fatalf("the contract passed a store dropping MFA: %v\n%s", err, out)
	}
}
