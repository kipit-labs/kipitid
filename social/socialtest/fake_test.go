package socialtest_test

import (
	"testing"

	"github.com/kipit-labs/kipitid/social/socialtest"
)

// The fake passes the contracts it stands in for.
func TestFake(t *testing.T) {
	socialtest.Run(t, func(*testing.T) socialtest.Fixture {
		f := socialtest.NewFake()
		return socialtest.Fixture{Repo: f, NewPerson: f.AddPerson}
	})
	socialtest.RunInteractions(t, func(*testing.T) socialtest.InteractionFixture {
		f := socialtest.NewFake()
		return socialtest.InteractionFixture{Repo: f, NewPerson: f.AddPerson, NewItem: f.AddItem}
	})
}
