package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const (
	maxBanReason = 500
)

var (
	ErrSelf           = domain.Coded(domain.ErrInvalid, "self", "not on your own account")
	ErrAdminUser      = domain.Coded(domain.ErrConflict, "admin_user", "remove them from admins first")
	ErrReasonRequired = domain.Coded(domain.ErrInvalid, "reason_required", "tell them why")
	ErrReasonTooLong  = domain.Coded(domain.ErrInvalid, "reason_too_long", fmt.Sprintf("the reason is at most %d characters", maxBanReason))
	ErrUnknownGroup   = domain.Coded(domain.ErrInvalid, "unknown_group", "no such group")
)

func init() { ErrReasonTooLong.Params = map[string]any{"max": maxBanReason} }

// Users are every account, by name, for an admin.
func (s *Service) Users(ctx context.Context, me domain.User) ([]domain.User, error) {
	if !me.IsAdmin() {
		return nil, ErrNotAdmin
	}
	return s.repos.ListUsers(ctx)
}

// Ban bars user id from signing in and signs them out everywhere; they see reason when they try. Admins are
// removed from the group first.
func (s *Service) Ban(ctx context.Context, me domain.User, id, reason string) error {
	reason = strings.TrimSpace(reason)
	switch {
	case !me.IsAdmin():
		return ErrNotAdmin
	case reason == "":
		return ErrReasonRequired
	case utf8.RuneCountInString(reason) > maxBanReason:
		return ErrReasonTooLong
	}
	u, err := s.other(ctx, me, id)
	if err != nil {
		return err
	}
	now := s.now()
	// The store refuses an admin, whoever made them one meanwhile.
	if err := s.repos.SetBan(ctx, u.ID, &now, reason); errors.Is(err, domain.ErrConflict) {
		return ErrAdminUser
	} else if err != nil {
		return err
	}
	if err := s.repos.DeleteUserSessions(ctx, u.ID, ""); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditBanned, Email: u.Email, Actor: me.Email, Detail: reason})
	return nil
}

// Unban lets user id sign in again.
func (s *Service) Unban(ctx context.Context, me domain.User, id string) error {
	u, err := s.other(ctx, me, id)
	if err != nil {
		return err
	}
	if err := s.repos.SetBan(ctx, u.ID, nil, ""); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditUnbanned, Email: u.Email, Actor: me.Email})
	return nil
}

// SetGroup puts user id in group, or takes them out. Admins can't change their own groups, and the store keeps the
// last admin and keeps banned accounts out, whatever other admins do at the same time.
func (s *Service) SetGroup(ctx context.Context, me domain.User, id, group string, member bool) error {
	if !me.IsAdmin() {
		return ErrNotAdmin
	}
	groups, err := s.groups(ctx)
	if err != nil {
		return err
	}
	// An app's group it no longer declares can still be taken away.
	if !slices.Contains(groups, group) && (member || !strings.Contains(group, ":")) {
		return ErrUnknownGroup
	}
	u, err := s.other(ctx, me, id)
	if err != nil {
		return err
	}
	if err := s.repos.SetGroup(ctx, u.ID, group, member); errors.Is(err, domain.ErrConflict) {
		if member {
			return ErrBannedUser
		}
		return ErrLastAdmin
	} else if err != nil {
		return err
	}
	kind := domain.AuditGroupRemoved
	if member {
		kind = domain.AuditGroupAdded
	}
	s.record(ctx, domain.AuditEvent{Kind: kind, Email: u.Email, Actor: me.Email, Detail: group})
	return nil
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

// other loads user id for an admin action on someone else.
func (s *Service) other(ctx context.Context, me domain.User, id string) (domain.User, error) {
	if !me.IsAdmin() {
		return domain.User{}, ErrNotAdmin
	}
	if id == me.ID {
		return domain.User{}, ErrSelf
	}
	return s.repos.GetUser(ctx, id)
}
