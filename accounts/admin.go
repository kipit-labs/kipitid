package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Users are every account, by name, for an admin.
func (s *Service[U]) Users(ctx context.Context, me U) ([]U, error) {
	if !s.acct(&me).IsAdmin() {
		return nil, ErrNotAdmin
	}
	us, err := s.repo.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	// shortcut: a read or two per account, for an admin's page; a Repo listing the home provider's accounts when a list is
	// thousands long.
	for i := range us {
		a := s.acct(&us[i])
		if a.AtProvider, err = s.homeOnly(ctx, a.ID); err != nil {
			return nil, err
		}
		if s.opts.Kipitid != nil {
			_, a.BannedAtProvider = s.opts.Kipitid.Synced(us[i])
		}
		if a.Pending, err = s.noWayIn(ctx, a); err != nil {
			return nil, err
		}
	}
	return us, nil
}

// Ban bars account id from signing in and signs them out everywhere; they see reason when they try. Admins are
// removed from the group first.
func (s *Service[U]) Ban(ctx context.Context, me U, id, reason string) error {
	reason = strings.TrimSpace(reason)
	switch {
	case !s.acct(&me).IsAdmin():
		return ErrNotAdmin
	case reason == "":
		return ErrReasonRequired
	case utf8.RuneCountInString(reason) > MaxBanReason:
		return ErrReasonTooLong
	}
	u, err := s.Other(ctx, me, id)
	if err != nil {
		return err
	}
	a, now := s.acct(&u), s.now()
	// The store refuses an admin, whoever made them one meanwhile.
	if err := s.repo.SetBan(ctx, a.ID, &now, reason); errors.Is(err, ErrConflict) {
		return ErrAdminUser
	} else if err != nil {
		return err
	}
	if err := s.endSessions(ctx, a.ID, ""); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditBanned, Email: a.Email, Actor: s.acct(&me).Email, Detail: reason})
	return nil
}

// Unban lets account id sign in again.
func (s *Service[U]) Unban(ctx context.Context, me U, id string) error {
	u, err := s.Other(ctx, me, id)
	if err != nil {
		return err
	}
	a := s.acct(&u)
	if err := s.repo.SetBan(ctx, a.ID, nil, ""); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditUnbanned, Email: a.Email, Actor: s.acct(&me).Email})
	return nil
}

// SetGroup puts account id in group, or takes them out; GroupAdmin makes an admin. Only the groups Options.Groups
// lists are given; any comes off, so one no longer listed can still be taken away. Admins can't change their own
// groups, and the store keeps the last admin and keeps banned accounts out, whatever other admins do at the same time.
func (s *Service[U]) SetGroup(ctx context.Context, me U, id, group string, member bool) error {
	if !s.acct(&me).IsAdmin() {
		return ErrNotAdmin
	}
	if member {
		groups, err := s.groups(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(groups, group) {
			return ErrUnknownGroup
		}
	}
	u, err := s.joined(ctx, me, id)
	if err != nil {
		return err
	}
	a := s.acct(&u)
	if group == GroupAdmin {
		if err := s.notAtHome(ctx, a.ID); err != nil {
			return err
		}
	}
	if err := s.repo.SetGroup(ctx, a.ID, group, member); errors.Is(err, ErrConflict) {
		if member {
			return ErrBannedUser
		}
		return ErrLastAdmin
	} else if err != nil {
		return err
	}
	kind := AuditGroupRemoved
	if member {
		kind = AuditGroupAdded
	}
	s.Record(ctx, AuditEvent{Kind: kind, Email: a.Email, Actor: s.acct(&me).Email, Detail: group})
	return nil
}

// Other loads account id for an admin's action on someone else: ErrNotAdmin for a member, ErrSelf for their own.
func (s *Service[U]) Other(ctx context.Context, me U, id string) (U, error) {
	var none U
	m := s.acct(&me)
	if !m.IsAdmin() {
		return none, ErrNotAdmin
	}
	if id == m.ID {
		return none, ErrSelf
	}
	return s.repo.GetUser(ctx, id)
}

// joined is Other for an account here: a person the home provider's sync made, who never signed in, is ErrNotFound.
func (s *Service[U]) joined(ctx context.Context, me U, id string) (U, error) {
	u, err := s.Other(ctx, me, id)
	if err == nil && s.acct(&u).Email == "" {
		var none U
		return none, ErrNotFound
	}
	return u, err
}

// DeleteMe deletes me's account once me confirms it's them (confirmIdentity). The last admin can't go: the others
// would have no one to invite people or make admins, and with no account left setup would open again to whoever comes
// first.
func (s *Service[U]) DeleteMe(ctx context.Context, me U, sess Session, password string) error {
	m := s.acct(&me)
	if err := s.confirmIdentity(ctx, m, sess, password); err != nil {
		return err
	}
	if err := s.repo.DeleteUser(ctx, m.ID); errors.Is(err, ErrConflict) {
		return ErrLastAdmin
	} else if err != nil {
		return err
	}
	s.sessionsEnded(ctx, m.ID)
	s.Record(ctx, AuditEvent{Kind: AuditAccountDeleted, Email: m.Email})
	return nil
}

// UserSessions are where account id is signed in, for an admin.
func (s *Service[U]) UserSessions(ctx context.Context, me U, id string) ([]SessionView, error) {
	u, err := s.joined(ctx, me, id)
	if err != nil {
		return nil, err
	}
	return s.Sessions(ctx, u, Session{})
}

// RevokeUserSession signs account id out of one browser (session sid), for an admin; no ban, they may sign in again.
func (s *Service[U]) RevokeUserSession(ctx context.Context, me U, id, sid string) error {
	u, err := s.joined(ctx, me, id)
	if err != nil {
		return err
	}
	a := s.acct(&u)
	if err := s.repo.DeleteSessionByID(ctx, a.ID, sid); err != nil {
		return err
	}
	s.sessionsEnded(ctx, a.ID)
	s.Record(ctx, AuditEvent{Kind: AuditSessionRevoked, Email: a.Email, Actor: s.acct(&me).Email})
	return nil
}

// RevokeUserSessions signs account id out everywhere, for an admin; no ban, they may sign in again.
func (s *Service[U]) RevokeUserSessions(ctx context.Context, me U, id string) error {
	u, err := s.joined(ctx, me, id)
	if err != nil {
		return err
	}
	a := s.acct(&u)
	if err := s.endSessions(ctx, a.ID, ""); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSessionsRevoked, Email: a.Email, Actor: s.acct(&me).Email})
	return nil
}

// DeleteUser deletes account id, for an admin, through the store's DeleteUser as DeleteMe does: what the app's
// DeleteUser takes with it goes, and an account the app only leaves (one its home provider signs in) is left the same
// way. Not their own (ErrSelf), and the store keeps the last admin (ErrLastAdmin).
func (s *Service[U]) DeleteUser(ctx context.Context, me U, id string) error {
	u, err := s.joined(ctx, me, id)
	if err != nil {
		return err
	}
	a := s.acct(&u)
	if err := s.repo.DeleteUser(ctx, a.ID); errors.Is(err, ErrConflict) {
		return ErrLastAdmin
	} else if err != nil {
		return err
	}
	s.sessionsEnded(ctx, a.ID)
	s.Record(ctx, AuditEvent{Kind: AuditAccountDeleted, Email: a.Email, Actor: s.acct(&me).Email})
	return nil
}

// AdminGroups are the groups an admin may put people in, for an admin.
func (s *Service[U]) AdminGroups(ctx context.Context, me U) ([]string, error) {
	if !s.acct(&me).IsAdmin() {
		return nil, ErrNotAdmin
	}
	return s.groups(ctx)
}

// groups are the groups an admin may put people in.
func (s *Service[U]) groups(ctx context.Context) ([]string, error) {
	if s.opts.Groups == nil {
		return []string{GroupAdmin}, nil
	}
	return s.opts.Groups(ctx)
}
