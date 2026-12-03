package auth

import (
	"context"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// SetGroup puts user id in group, or takes them out: admin, or a group an app declares (Options.Groups). The module
// checks who may and gives only the declared groups; kipitid adds that only an app's group (one with a ":") still
// comes off once no longer declared.
func (s *Service) SetGroup(ctx context.Context, me domain.User, id, group string, member bool) error {
	if me.IsAdmin() && !member && !strings.Contains(group, ":") {
		groups, err := s.groups(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(groups, group) {
			return ErrUnknownGroup
		}
	}
	return s.Service.SetGroup(ctx, me, id, group, member)
}

// groups are the groups an admin may put people in.
func (s *Service) groups(ctx context.Context) ([]string, error) {
	if s.opts.Groups == nil {
		return domain.Groups, nil
	}
	return s.opts.Groups(ctx)
}

// AdminGroups are the groups an admin may put people in, for an admin.
func (s *Service) AdminGroups(ctx context.Context, me domain.User) ([]string, error) {
	if !me.IsAdmin() {
		return nil, ErrNotAdmin
	}
	return s.groups(ctx)
}
