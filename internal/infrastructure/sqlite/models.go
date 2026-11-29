package sqlite

import (
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

// The tables as bun models; each converts to and from its domain entity.

type userRow struct {
	bun.BaseModel `bun:"table:users,alias:u"`

	ID           string `bun:"id,pk"`
	Email        string
	Name         string
	PasswordHash string
	Language     string
	Unit         domain.Unit
	Visibility   social.Visibility
	BannedAt     *time.Time
	BanReason    string
	CreatedAt    time.Time
	Groups       []groupRow `bun:"rel:has-many,join:id=user_id"`
}

type groupRow struct {
	bun.BaseModel `bun:"table:user_groups,alias:g"`

	UserID string `bun:"user_id,pk"`
	Name   string `bun:"name,pk"`
}

func newUserRow(u domain.User) userRow {
	return userRow{ID: u.ID, Email: u.Email, Name: u.Name, PasswordHash: u.PasswordHash, Language: u.Language,
		Unit: u.Unit, Visibility: u.Visibility, BannedAt: u.BannedAt, BanReason: u.BanReason, CreatedAt: u.CreatedAt}
}

// domain lists groups as an empty list rather than nil, for the JSON.
func (r userRow) domain() domain.User {
	groups := make([]string, len(r.Groups))
	for i, g := range r.Groups {
		groups[i] = g.Name
	}
	return domain.User{ID: r.ID, Email: r.Email, Name: r.Name, PasswordHash: r.PasswordHash, Groups: groups,
		Language: r.Language, Unit: r.Unit, Visibility: r.Visibility, BannedAt: r.BannedAt, BanReason: r.BanReason,
		CreatedAt: r.CreatedAt}
}

type sessionRow struct {
	bun.BaseModel `bun:"table:sessions,alias:session"`

	ID         string `bun:"id,pk"`
	TokenHash  string
	UserID     string
	UserAgent  string
	IP         string `bun:"ip"`
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
}

func (r sessionRow) domain() domain.Session {
	return domain.Session{ID: r.ID, TokenHash: r.TokenHash, UserID: r.UserID, UserAgent: r.UserAgent, IP: r.IP,
		CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt}
}

type inviteRow struct {
	bun.BaseModel `bun:"table:invites,alias:invite"`

	ID        string `bun:"id,pk"`
	TokenHash string
	Email     string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
}

func (r inviteRow) domain() domain.Invite {
	return domain.Invite{ID: r.ID, TokenHash: r.TokenHash, Email: r.Email, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt}
}

type resetRow struct {
	bun.BaseModel `bun:"table:password_resets,alias:reset"`

	TokenHash string `bun:"token_hash,pk"`
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
}

func (r resetRow) domain() domain.PasswordReset {
	return domain.PasswordReset{TokenHash: r.TokenHash, UserID: r.UserID, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}
}

type auditRow struct {
	bun.BaseModel `bun:"table:audit_events,alias:audit"`

	ID        string `bun:"id,pk"`
	At        time.Time
	Kind      domain.AuditKind
	Email     string
	Actor     string
	IP        string `bun:"ip"`
	Net       string
	UserAgent string
	Detail    string
}

func (r auditRow) domain() domain.AuditEvent {
	return domain.AuditEvent{ID: r.ID, At: r.At, Kind: r.Kind, Email: r.Email, Actor: r.Actor, IP: r.IP,
		UserAgent: r.UserAgent, Detail: r.Detail}
}
