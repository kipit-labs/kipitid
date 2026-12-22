package accountstest_test

import (
	"context"
	"errors"
	"fmt"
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

const issuer = "https://idp.example"

func newFake() *accountstest.Fake[user] {
	f := accountstest.NewFake(account, time.Now)
	f.AddProvider(accounts.Provider{Name: "Idp", Issuer: issuer})
	return f
}

func TestFake(t *testing.T) {
	accountstest.Run(t, func(*testing.T) accountstest.Fixture[user] {
		return accountstest.Fixture[user]{Repo: newFake(), Account: account, Issuer: issuer}
	})
}

// keyed is a store that takes only its own ids, as one keyed by uuid does: an account or a session named otherwise is
// refused.
type keyed struct{ *accountstest.Fake[user] }

var errForeignID = errors.New("not one of the store's ids")

func ownID(id string) bool { return strings.HasPrefix(id, "own-") }

func (k keyed) CreateUser(ctx context.Context, u user) (user, error) {
	if u.ID != "" && !ownID(u.ID) {
		return u, errForeignID
	}
	return k.Fake.CreateUser(ctx, u)
}

func (k keyed) CreateSession(ctx context.Context, s accounts.Session) error {
	if !ownID(s.ID) {
		return errForeignID
	}
	return k.Fake.CreateSession(ctx, s)
}

// A store keyed its own way passes the contract unchanged, given the ids it makes.
func TestFakeTakesFixtureIDs(t *testing.T) {
	n := 0
	accountstest.Run(t, func(*testing.T) accountstest.Fixture[user] {
		return accountstest.Fixture[user]{Repo: keyed{newFake()}, Account: account, Issuer: issuer,
			NewID: func() string { n++; return fmt.Sprintf("own-%d", n) }}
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
			return accountstest.Fixture[user]{Repo: dropsMFA{newFake()}, Account: account, Issuer: issuer}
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

func TestFakeKipitid(t *testing.T) {
	accountstest.RunKipitid(t, func(*testing.T) accountstest.KipitidFixture[user] {
		f := newFake()
		k := accountstest.NewKipitid(f)
		return accountstest.KipitidFixture[user]{Fixture: accountstest.Fixture[user]{Repo: k, Account: account, Issuer: issuer},
			Kipitid: k, Sync: func(_ *testing.T, subject, name string) user { return k.Sync(issuer, subject, name) },
			Pull: func(_ *testing.T, subject, name string) error {
				_, err := k.Pull(issuer, subject, name)
				return err
			},
			Connected: func(*testing.T) bool { return k.Connected() }, Ban: func(_ *testing.T, id string) { k.Ban(id, true) }}
	})
}

func TestFakeAgents(t *testing.T) {
	accountstest.RunAgents(t, func(*testing.T) accountstest.Fixture[user] {
		return accountstest.Fixture[user]{Repo: newFake(), Account: account, Issuer: issuer}
	})
}
