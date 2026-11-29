package sqlite

import (
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// The friendships store passes the contract every social.Repo does.
func TestSocialRepo(t *testing.T) {
	socialtest.Run(t, func(t *testing.T) socialtest.Fixture {
		s := newStore(t)
		return socialtest.Fixture{Repo: s, NewPerson: func(name string, v social.Visibility) string {
			u, err := s.CreateUser(ctx, domain.User{Email: name + "@b.c", Name: name, PasswordHash: "h", Visibility: v})
			if err != nil {
				t.Fatal(err)
			}
			return u.ID
		}}
	})
}
