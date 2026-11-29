package auth

import (
	"context"
	"strings"
	"unicode/utf8"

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
	if p.Name != nil {
		me.Name = strings.TrimSpace(*p.Name)
		if utf8.RuneCountInString(me.Name) > maxNameLength {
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
	return me, s.repos.UpdateProfile(ctx, me)
}

// DeleteMe deletes me's account once me gives the password. The only admin can't go while others remain: they'd
// have no one to invite people or make admins.
func (s *Service) DeleteMe(ctx context.Context, me domain.User, password string) error {
	if s.hasher.Compare(me.PasswordHash, password) != nil {
		return ErrWrongPassword
	}
	if me.IsAdmin() {
		us, err := s.repos.ListUsers(ctx)
		if err != nil {
			return err
		}
		admins := 0
		for _, u := range us {
			if u.IsAdmin() {
				admins++
			}
		}
		if admins == 1 && len(us) > 1 {
			return ErrLastAdmin
		}
	}
	if err := s.repos.DeleteUser(ctx, me.ID); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditAccountDeleted, Email: me.Email})
	return nil
}
