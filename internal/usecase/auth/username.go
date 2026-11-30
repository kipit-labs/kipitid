package auth

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const minUsernameLength, maxUsernameLength = 3, 32

var (
	ErrInvalidUsername = domain.Coded(domain.ErrInvalid, "invalid_username", fmt.Sprintf(
		"a username is %d to %d letters, digits, dots, dashes or underscores, starting and ending with a letter or digit",
		minUsernameLength, maxUsernameLength))
	ErrUsernameReserved = domain.Coded(domain.ErrInvalid, "username_reserved", "this username is reserved")
)

func init() {
	ErrInvalidUsername.Params = map[string]any{"min": minUsernameLength, "max": maxUsernameLength}
}

// reservedUsernames would pass for kipitid or its staff in an app.
var reservedUsernames = []string{"admin", "administrator", "root", "system", "kipitid", "kipit", "support", "security",
	"help", "staff", "moderator", "official", "postmaster", "webmaster", "abuse", "noreply", "no-reply", "null"}

// Username returns raw as a username, lower case and trimmed, or why it can't be one: ASCII letters, digits and
// ". _ -", no two of those in a row, a letter or digit at each end, so it reads the same in every app's URL and
// mention.
func Username(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if len(name) < minUsernameLength || len(name) > maxUsernameLength {
		return "", ErrInvalidUsername
	}
	punct := true // before the first character, so it can't be one
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			punct = false
		case strings.ContainsRune("._-", r) && !punct:
			punct = true
		default:
			return "", ErrInvalidUsername
		}
	}
	if punct {
		return "", ErrInvalidUsername
	}
	if slices.Contains(reservedUsernames, name) {
		return "", ErrUsernameReserved
	}
	return name, nil
}

// SetUsername gives me the username raw; another account's, or one it had, is domain.ErrUsernameTaken.
func (s *Service) SetUsername(ctx context.Context, me domain.User, raw string) (domain.User, error) {
	name, err := Username(raw)
	if err != nil || name == me.Username {
		return me, err
	}
	if err := s.repos.SetUsername(ctx, me.ID, name); err != nil {
		return domain.User{}, err
	}
	detail := name
	if me.Username != "" {
		detail = me.Username + " → " + name
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditUsernameChanged, Email: me.Email, Detail: detail})
	me.Username = name
	return me, nil
}
