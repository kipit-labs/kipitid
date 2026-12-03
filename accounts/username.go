package accounts

import (
	"context"
	"slices"
	"strings"
)

const minUsernameLength, maxUsernameLength = 3, 32

// reservedUsernames would pass for the app or its staff.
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

// SetUsername gives me the username raw; another account's, or one it had, is ErrUsernameTaken.
func (s *Service[U]) SetUsername(ctx context.Context, me U, raw string) (U, error) {
	a := s.acct(&me)
	name, err := Username(raw)
	if err != nil || name == a.Username {
		return me, err
	}
	if err := s.repo.SetUsername(ctx, a.ID, name); err != nil {
		var none U
		return none, err
	}
	detail := name
	if a.Username != "" {
		detail = a.Username + " → " + name
	}
	s.Record(ctx, AuditEvent{Kind: AuditUsernameChanged, Email: a.Email, Detail: detail})
	a.Username = name
	return me, nil
}
