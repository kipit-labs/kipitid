package auth

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

// Profile is a change to the signed-in user's own settings; nil fields stay.
type Profile struct {
	Name       *string            `json:"name"`
	Language   *string            `json:"language"`
	Unit       *domain.Unit       `json:"unit"`
	Visibility *social.Visibility `json:"visibility"`
}

func (s *Service) UpdateMe(ctx context.Context, me domain.User, p Profile) (domain.User, error) {
	me, err := p.Apply(me)
	if err != nil {
		return domain.User{}, err
	}
	return me, s.repos.UpdateProfile(ctx, me)
}

// Apply returns me with the change made, or the first field it refuses.
func (p Profile) Apply(me domain.User) (domain.User, error) {
	if p.Name != nil {
		me.Name = strings.TrimSpace(*p.Name)
		if utf8.RuneCountInString(me.Name) > accounts.MaxName {
			return domain.User{}, ErrNameTooLong
		}
	}
	if p.Language != nil {
		if l := *p.Language; l != "" && l != "en" && l != "fr" {
			return domain.User{}, ErrInvalidLanguage
		}
		me.Language = *p.Language
	}
	if p.Unit != nil {
		if *p.Unit != domain.UnitKg && *p.Unit != domain.UnitLb {
			return domain.User{}, ErrInvalidUnit
		}
		me.Unit = *p.Unit
	}
	if p.Visibility != nil {
		if !p.Visibility.Valid() {
			return domain.User{}, ErrInvalidVisibility
		}
		me.Visibility = *p.Visibility
	}
	return me, nil
}
