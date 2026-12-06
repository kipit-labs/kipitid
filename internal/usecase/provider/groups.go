package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrRestricted refuses a sign-in to a restricted app to someone in none of its groups.
var ErrRestricted = domain.Coded(domain.ErrForbidden, "app_restricted", "this account may not sign in to this app: ask an admin")

var (
	ErrSharedGroupName = domain.Coded(domain.ErrInvalid, "invalid_shared_group", "a group's name takes lowercase letters, digits, - and _, up to 64, and isn't admin")
	ErrGroupTaken      = domain.Coded(domain.ErrConflict, "group_taken", "a group already has this name")
	ErrGroupUsed       = domain.Coded(domain.ErrConflict, "group_used", "an app lets this group in: change the app first")
	ErrUnknownShared   = domain.Coded(domain.ErrInvalid, "unknown_shared_group", "no shared group has this name")
)

// AdminGroup is a shared group as the admin panel shows it. Apps are the names of the restricted apps that let it in.
type AdminGroup struct {
	Name      string    `json:"name"`
	Members   int       `json:"members"`
	Apps      []string  `json:"apps"`
	CreatedAt time.Time `json:"createdAt"`
}

// Groups are the groups an admin may put people in: admin, the shared ones, then each app's declared groups
// (<client>:<name>).
func Groups(shared []domain.SharedGroup, clients []domain.OIDCClient) []string {
	groups := slices.Clone(domain.Groups)
	for _, g := range shared {
		groups = append(groups, g.Name)
	}
	for _, c := range clients {
		for _, name := range c.Groups {
			groups = append(groups, c.Group(name))
		}
	}
	return groups
}

// SharedGroups lists the groups that belong to no app, for an admin.
func (s *Service) SharedGroups(ctx context.Context, me domain.User) ([]AdminGroup, error) {
	if !me.IsAdmin() {
		return nil, domain.ErrNotAdmin
	}
	groups, err := s.repos.ListSharedGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AdminGroup, len(groups))
	for i, g := range groups {
		apps, err := s.letIn(ctx, g.Name)
		if err != nil {
			return nil, err
		}
		out[i] = AdminGroup{Name: g.Name, Members: g.Members, Apps: apps, CreatedAt: g.CreatedAt}
	}
	return out, nil
}

// CreateSharedGroup makes a group any restricted app may let in.
func (s *Service) CreateSharedGroup(ctx context.Context, me domain.User, name string) error {
	if !me.IsAdmin() {
		return domain.ErrNotAdmin
	}
	if !clientName.MatchString(name) || name == domain.GroupAdmin {
		return ErrSharedGroupName
	}
	if err := s.repos.CreateSharedGroup(ctx, name, s.now()); domain.IsKind(err, domain.ErrConflict) {
		return ErrGroupTaken
	} else if err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditGroupCreated, Actor: me.Email, Detail: name})
	return nil
}

// DeleteSharedGroup deletes a group no app lets in, and takes everyone out of it.
func (s *Service) DeleteSharedGroup(ctx context.Context, me domain.User, name string) error {
	if !me.IsAdmin() {
		return domain.ErrNotAdmin
	}
	if apps, err := s.letIn(ctx, name); err != nil {
		return err
	} else if len(apps) > 0 {
		used := *ErrGroupUsed
		used.Params = map[string]any{"apps": strings.Join(apps, ", ")}
		return &used
	}
	if err := s.repos.DeleteSharedGroup(ctx, name); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditGroupDeleted, Actor: me.Email, Detail: name})
	return nil
}

// letIn are the names of the apps listing the shared group, restricted or not: one could be restricted again.
func (s *Service) letIn(ctx context.Context, group string) ([]string, error) {
	clients, err := s.AllClients(ctx)
	apps := []string{}
	for _, c := range clients {
		if slices.Contains(c.AllowedGroups, group) {
			apps = append(apps, c.DisplayName())
		}
	}
	slices.Sort(apps)
	return apps, err
}

// checkShared refuses groups naming one that isn't there: a typo would let no one in.
func (s *Service) checkShared(ctx context.Context, groups []string) error {
	if len(groups) == 0 {
		return nil
	}
	shared, err := s.repos.ListSharedGroups(ctx)
	if err != nil {
		return err
	}
	for _, name := range groups {
		if !slices.ContainsFunc(shared, func(g domain.SharedGroup) bool { return g.Name == name }) {
			return fmt.Errorf("group %q: %w", name, ErrUnknownShared)
		}
	}
	return nil
}
