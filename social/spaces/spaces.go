// Package spaces holds the rules of the spaces people share (a couple's, a flat's, a trip's): what one is, who is in
// it, and what each may do. It says nothing of what an app keeps in one. In a world, kipitid runs them for every app;
// an app alone runs them on its own store.
package spaces

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/social"
)

// Kind is what a space is for.
type Kind string

const (
	Couple Kind = "couple"
	Flat   Kind = "flat"
	Trip   Kind = "trip"
	Other  Kind = "other"
)

// Role is what a member may do: a viewer reads, an editor also changes what is in the space and its dates, an owner also
// its name, its members, and whether it exists.
type Role string

const (
	Owner  Role = "owner"
	Editor Role = "editor"
	Viewer Role = "viewer"
)

const (
	// MaxName bounds a space's name, in characters.
	MaxName = 60
	// MaxMembers is how many members a space has at most.
	MaxMembers = 50
)

// Member is a person in a space.
type Member struct {
	PersonID string
	Role     Role
}

// Space is one with its members, who joined first first: always one owner or more.
type Space struct {
	ID   string
	Name string
	Kind Kind
	// Starts and Ends are its first and last day (2027-06-12), both "" without dates.
	Starts, Ends string
	// ArchivedAt is set while it is folded away.
	ArchivedAt *time.Time
	Members    []Member
}

// Errors the UI translates, by code.
var (
	ErrRole = &social.Error{Kind: social.ErrForbidden, Code: "forbidden_role", Msg: "your role in this space doesn't allow it"}
	ErrName = &social.Error{Kind: social.ErrInvalid, Code: "invalid_space_name", Field: "name",
		Msg: fmt.Sprintf("a space's name is 1 to %d characters", MaxName), Params: map[string]any{"max": MaxName}}
	ErrKind = &social.Error{Kind: social.ErrInvalid, Code: "invalid_space_kind", Field: "kind",
		Msg: "a space is a couple's, a flat's, a trip's or another"}
	ErrDates = &social.Error{Kind: social.ErrInvalid, Code: "invalid_space_dates", Field: "starts",
		Msg: "a space has a first and a last day (2027-06-12), in order, or neither"}
	ErrMemberRole = &social.Error{Kind: social.ErrInvalid, Code: "invalid_member_role", Field: "role",
		Msg: "a member is an owner, an editor or a viewer"}
	ErrNotFriend = &social.Error{Kind: social.ErrInvalid, Code: "not_friend", Field: "user", Msg: "you add your own friends only"}
	ErrFull      = &social.Error{Kind: social.ErrInvalid, Code: "space_full", Field: "user",
		Msg: fmt.Sprintf("a space has %d members at most", MaxMembers), Params: map[string]any{"max": MaxMembers}}
	ErrLastOwner = &social.Error{Kind: social.ErrInvalid, Code: "last_space_owner", Field: "user",
		Msg: "a space needs an owner: make someone else one first"}
)

// Errors are all of the above, for the tests that each code has a translation and for reading them off the wire.
var Errors = []*social.Error{ErrRole, ErrName, ErrKind, ErrDates, ErrMemberRole, ErrNotFriend, ErrFull, ErrLastOwner}

// RoleOf is person's role in the space, "" for someone who isn't in it.
func (s Space) RoleOf(personID string) Role {
	if i := s.at(personID); i >= 0 {
		return s.Members[i].Role
	}
	return ""
}

func (s Space) at(personID string) int {
	return slices.IndexFunc(s.Members, func(m Member) bool { return m.PersonID == personID })
}

func (s Space) owned() bool {
	return slices.ContainsFunc(s.Members, func(m Member) bool { return m.Role == Owner })
}

// Without is the space once person's account is gone. Left without an owner, it goes to the editor who joined first,
// else to the viewer who did; false when nobody is left, and the space goes too. A store calls it as it deletes someone.
func (s Space) Without(personID string) (Space, bool) {
	s.Members = slices.DeleteFunc(slices.Clone(s.Members), func(m Member) bool { return m.PersonID == personID })
	if len(s.Members) == 0 {
		return s, false
	}
	if !s.owned() {
		heir := max(0, slices.IndexFunc(s.Members, func(m Member) bool { return m.Role == Editor }))
		s.Members[heir].Role = Owner
	}
	return s, true
}

// check tidies the space's name, and says what is wrong with the space, its members aside.
func (s *Space) check() error {
	s.Name = strings.Join(strings.Fields(s.Name), " ")
	if n := utf8.RuneCountInString(s.Name); n == 0 || n > MaxName {
		return ErrName
	}
	if !slices.Contains([]Kind{Couple, Flat, Trip, Other}, s.Kind) {
		return ErrKind
	}
	if s.Starts == "" && s.Ends == "" {
		return nil
	}
	from, err := time.Parse(time.DateOnly, s.Starts)
	if err != nil {
		return ErrDates
	}
	to, err := time.Parse(time.DateOnly, s.Ends)
	if err != nil || to.Before(from) {
		return ErrDates
	}
	return nil
}
