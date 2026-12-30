package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrNoTheme refuses the theme to an app that couldn't read it.
var ErrNoTheme = fmt.Errorf("%w: only kipit apps take this server's theme", domain.ErrInvalid)

// SetTheme has the kipit app id wear this server's theme, or no longer. Any kipit app, KIPITID_CLIENTS' too: it is
// kipitid's own setting, not the app's.
func (s *Service) SetTheme(ctx context.Context, me domain.User, id string, on bool) error {
	if !me.IsAdmin() {
		return domain.ErrNotAdmin
	}
	c, err := s.Client(ctx, id)
	if errors.Is(err, ErrUnknownClient) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !ProfileOf(c).API {
		return ErrNoTheme
	}
	was, err := s.Themed(ctx, id)
	if err != nil || was == on {
		return err
	}
	if err := s.repos.SetThemed(ctx, id, on); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientUpdated, Actor: me.Email, Detail: id + ": theme " + onOff(on)})
	return nil
}

// Themed is whether the app id wears this server's theme.
func (s *Service) Themed(ctx context.Context, id string) (bool, error) {
	ids, err := s.repos.ListThemed(ctx)
	return slices.Contains(ids, id), err
}
