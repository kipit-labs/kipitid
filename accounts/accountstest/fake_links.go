package accountstest

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The fake's sessions, and the links it keeps: invites, password resets and sign-ups.

func (f *Fake[U]) CreateSession(_ context.Context, s accounts.Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("CreateSession"); err != nil {
		return err
	}
	f.sessions[s.TokenHash] = s
	return nil
}

func (f *Fake[U]) GetSession(_ context.Context, tokenHash string) (accounts.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetSession"); err != nil {
		return accounts.Session{}, err
	}
	s, ok := f.sessions[tokenHash]
	if !ok || !s.ExpiresAt.After(f.now()) {
		return accounts.Session{}, accounts.ErrNotFound
	}
	return s, nil
}

func (f *Fake[U]) TouchSession(_ context.Context, tokenHash string, at time.Time, ip string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("TouchSession"); err != nil {
		return err
	}
	if s, ok := f.sessions[tokenHash]; ok {
		s.LastUsedAt, s.IP = at, ip
		f.sessions[tokenHash] = s
	}
	return nil
}

func (f *Fake[U]) ListSessions(_ context.Context, userID string) ([]accounts.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []accounts.Session
	for _, s := range f.sessions {
		if s.UserID == userID && s.ExpiresAt.After(f.now()) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b accounts.Session) int { return b.LastUsedAt.Compare(a.LastUsedAt) })
	return out, f.err("ListSessions")
}

func (f *Fake[U]) DeleteSession(_ context.Context, tokenHash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, tokenHash)
	return f.err("DeleteSession")
}

func (f *Fake[U]) ExpireSession(ctx context.Context, tokenHash string) error {
	return f.DeleteSession(ctx, tokenHash)
}

func (f *Fake[U]) DeleteSessionByID(_ context.Context, userID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for h, s := range f.sessions {
		if s.UserID == userID && s.ID == id {
			delete(f.sessions, h)
			return f.err("DeleteSessionByID")
		}
	}
	return accounts.ErrNotFound
}

func (f *Fake[U]) DeleteUserSessions(_ context.Context, userID, keep string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("DeleteUserSessions"); err != nil {
		return err
	}
	for h, s := range f.sessions {
		if s.UserID == userID && h != keep {
			delete(f.sessions, h)
		}
	}
	f.dropAgents(func(a accounts.Agent) bool { return a.UserID == userID })
	return nil
}

func (f *Fake[U]) DeleteExpiredSessions(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for h, s := range f.sessions {
		if !s.ExpiresAt.After(f.now()) {
			delete(f.sessions, h)
		}
	}
	return f.err("DeleteExpiredSessions")
}

func (f *Fake[U]) SetSessionMFA(_ context.Context, tokenHash string, amr []string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[tokenHash]
	if !ok {
		return accounts.ErrNotFound
	}
	s.AMR, s.MFAAt = amr, &at
	f.sessions[tokenHash] = s
	return f.err("SetSessionMFA")
}

// ConfirmSession records a confirmation of the session's account (Session.ConfirmedAt), as the app's own way in does.
func (f *Fake[U]) ConfirmSession(tokenHash string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[tokenHash]
	if !ok {
		return accounts.ErrNotFound
	}
	s.ConfirmedAt = &at
	f.sessions[tokenHash] = s
	return f.err("ConfirmSession")
}

func (f *Fake[U]) CreateInvite(_ context.Context, i accounts.Invite) (accounts.Invite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("CreateInvite"); err != nil {
		return accounts.Invite{}, err
	}
	i.ID, i.CreatedAt, i.UsedAt = f.id(), f.now(), nil
	f.invites[i.ID] = i
	return i, nil
}

func (f *Fake[U]) ListInvites(context.Context) ([]accounts.Invite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []accounts.Invite{}
	for _, i := range f.invites {
		if i.UsedAt == nil && i.ExpiresAt.After(f.now()) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b accounts.Invite) int { return strings.Compare(b.ID, a.ID) })
	return out, f.err("ListInvites")
}

func (f *Fake[U]) MarkInviteEmailed(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.invites[id]
	if !ok {
		return accounts.ErrNotFound
	}
	i.Emailed = true
	f.invites[id] = i
	return f.err("MarkInviteEmailed")
}

// live is whether i can still be accepted: unused, unexpired, its maker an unbanned admin.
func (f *Fake[U]) live(i accounts.Invite) bool {
	u, ok := f.users[i.CreatedBy]
	maker := f.acct(&u)
	return ok && i.UsedAt == nil && i.ExpiresAt.After(f.now()) && maker.IsAdmin() && maker.BannedAt == nil
}

func (f *Fake[U]) GetInvite(_ context.Context, tokenHash string) (accounts.Invite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetInvite"); err != nil {
		return accounts.Invite{}, err
	}
	for _, i := range f.invites {
		if i.TokenHash == tokenHash && f.live(i) {
			return i, nil
		}
	}
	return accounts.Invite{}, accounts.ErrNotFound
}

func (f *Fake[U]) OpenInvite(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("OpenInvite"); err != nil {
		return false, err
	}
	first := !f.opened[id]
	f.opened[id] = true
	return first, nil
}

func (f *Fake[U]) AcceptInvite(_ context.Context, tokenHash string, u U) (U, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var none U
	if err := f.err("AcceptInvite"); err != nil {
		return none, err
	}
	for id, i := range f.invites {
		if i.TokenHash != tokenHash || !f.live(i) {
			continue
		}
		a := f.acct(&u)
		a.Email, a.Groups, a.EmailVerifiedAt = i.Email, nil, nil
		if i.Emailed {
			at := f.now()
			a.EmailVerifiedAt = &at
		}
		created, err := f.create(u)
		if err != nil {
			return none, err
		}
		now := f.now()
		i.UsedAt = &now
		f.invites[id] = i
		return created, nil
	}
	return none, accounts.ErrNotFound
}

func (f *Fake[U]) DeleteInvite(_ context.Context, id string) (accounts.Invite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.invites[id]
	if !ok {
		return accounts.Invite{}, accounts.ErrNotFound
	}
	delete(f.invites, id)
	return i, f.err("DeleteInvite")
}

func (f *Fake[U]) ReplaceReset(_ context.Context, r accounts.PasswordReset) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("ReplaceReset"); err != nil {
		return err
	}
	f.deleteResets(r.UserID)
	f.resets[r.TokenHash] = r
	return nil
}

func (f *Fake[U]) GetReset(_ context.Context, userID string) (accounts.PasswordReset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetReset"); err != nil {
		return accounts.PasswordReset{}, err
	}
	for _, r := range f.resets {
		if r.UserID == userID {
			return r, nil
		}
	}
	return accounts.PasswordReset{}, accounts.ErrNotFound
}

func (f *Fake[U]) FindReset(_ context.Context, tokenHash string) (accounts.PasswordReset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.resets[tokenHash]
	if !ok || !r.ExpiresAt.After(f.now()) {
		return accounts.PasswordReset{}, accounts.ErrNotFound
	}
	return r, f.err("FindReset")
}

func (f *Fake[U]) ConsumeReset(_ context.Context, tokenHash string) (accounts.PasswordReset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("ConsumeReset"); err != nil {
		return accounts.PasswordReset{}, err
	}
	r, ok := f.resets[tokenHash]
	delete(f.resets, tokenHash)
	if !ok || !r.ExpiresAt.After(f.now()) {
		return accounts.PasswordReset{}, accounts.ErrNotFound
	}
	return r, nil
}

func (f *Fake[U]) DeleteResets(_ context.Context, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteResets(userID)
	return f.err("DeleteResets")
}

func (f *Fake[U]) deleteResets(userID string) {
	for h, r := range f.resets {
		if r.UserID == userID {
			delete(f.resets, h)
		}
	}
}

func (f *Fake[U]) ReplaceSignUp(_ context.Context, s accounts.SignUp) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("ReplaceSignUp"); err != nil {
		return err
	}
	for h, old := range f.signups {
		if old.Email == s.Email || !old.ExpiresAt.After(f.now()) {
			delete(f.signups, h)
		}
	}
	f.signups[s.TokenHash] = s
	return nil
}

func (f *Fake[U]) ConsumeSignUp(_ context.Context, tokenHash string) (accounts.SignUp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("ConsumeSignUp"); err != nil {
		return accounts.SignUp{}, err
	}
	s, ok := f.signups[tokenHash]
	if !ok || !s.ExpiresAt.After(f.now()) {
		return accounts.SignUp{}, accounts.ErrNotFound
	}
	delete(f.signups, tokenHash)
	return s, nil
}

// Links counts the password resets and sign-ups kept, expired or not.
func (f *Fake[U]) Links() (resets, signups int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.resets), len(f.signups)
}
