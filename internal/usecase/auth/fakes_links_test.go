package auth

import (
	"context"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// The links the fake keeps: invites, password resets and sign-ups.

func (f *fakeRepos) CreateInvite(_ context.Context, i domain.Invite) (domain.Invite, error) {
	i.ID, i.CreatedAt, i.UsedAt = f.id(), f.now(), nil
	f.invites[i.ID] = i
	return i, f.err("CreateInvite")
}

func (f *fakeRepos) ListInvites(context.Context) ([]domain.Invite, error) {
	out := []domain.Invite{}
	for _, i := range f.invites {
		if i.UsedAt == nil && i.ExpiresAt.After(f.now()) {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b domain.Invite) int { return strings.Compare(b.ID, a.ID) })
	return out, nil
}

func (f *fakeRepos) MarkInviteEmailed(_ context.Context, id string) error {
	i, ok := f.invites[id]
	if !ok {
		return domain.ErrNotFound
	}
	i.Emailed = true
	f.invites[id] = i
	return f.err("MarkInviteEmailed")
}

// live is whether i can still be accepted: unused, unexpired, its maker an unbanned admin.
func (f *fakeRepos) live(i domain.Invite) bool {
	maker := f.users[i.CreatedBy]
	return i.UsedAt == nil && i.ExpiresAt.After(f.now()) && maker.IsAdmin() && maker.BannedAt == nil
}

func (f *fakeRepos) GetInvite(_ context.Context, tokenHash string) (domain.Invite, error) {
	if err := f.err("GetInvite"); err != nil {
		return domain.Invite{}, err
	}
	for _, i := range f.invites {
		if i.TokenHash == tokenHash && f.live(i) {
			return i, nil
		}
	}
	return domain.Invite{}, domain.ErrNotFound
}

func (f *fakeRepos) OpenInvite(_ context.Context, id string) (bool, error) {
	if err := f.err("OpenInvite"); err != nil {
		return false, err
	}
	first := !f.opened[id]
	f.opened[id] = true
	return first, nil
}

func (f *fakeRepos) AcceptInvite(ctx context.Context, tokenHash string, u domain.User, ext *domain.ExternalIdentity) (domain.User, error) {
	for id, i := range f.invites {
		if i.TokenHash != tokenHash || !f.live(i) {
			continue
		}
		u.Email, u.Groups = i.Email, nil
		if i.Emailed {
			at := f.now()
			u.EmailVerifiedAt = &at
		}
		if ext != nil {
			if _, err := f.GetIdentity(ctx, ext.Issuer, ext.Subject); err == nil {
				return domain.User{}, domain.ErrConflict
			}
		}
		created, err := f.CreateUser(ctx, u)
		if err == nil && ext != nil {
			ext.UserID = created.ID
			if _, err = f.LinkIdentity(ctx, *ext); err != nil {
				delete(f.users, created.ID) // the store's transaction
			}
		}
		if err != nil {
			return domain.User{}, err
		}
		now := f.now()
		i.UsedAt = &now
		f.invites[id] = i
		return created, nil
	}
	return domain.User{}, domain.ErrNotFound
}

func (f *fakeRepos) DeleteInvite(_ context.Context, id string) (domain.Invite, error) {
	i, ok := f.invites[id]
	if !ok {
		return domain.Invite{}, domain.ErrNotFound
	}
	delete(f.invites, id)
	return i, nil
}

func (f *fakeRepos) ReplaceReset(_ context.Context, r domain.PasswordReset) error {
	_ = f.DeleteResets(context.Background(), r.UserID)
	f.resets[r.TokenHash] = r
	return f.err("ReplaceReset")
}

func (f *fakeRepos) GetReset(_ context.Context, userID string) (domain.PasswordReset, error) {
	for _, r := range f.resets {
		if r.UserID == userID {
			return r, f.err("GetReset")
		}
	}
	return domain.PasswordReset{}, domain.ErrNotFound
}

func (f *fakeRepos) FindReset(_ context.Context, tokenHash string) (domain.PasswordReset, error) {
	r, ok := f.resets[tokenHash]
	if !ok || !r.ExpiresAt.After(f.now()) {
		return domain.PasswordReset{}, domain.ErrNotFound
	}
	return r, f.err("FindReset")
}

func (f *fakeRepos) ConsumeReset(_ context.Context, tokenHash string) (domain.PasswordReset, error) {
	r, ok := f.resets[tokenHash]
	delete(f.resets, tokenHash)
	if !ok || !r.ExpiresAt.After(f.now()) {
		return domain.PasswordReset{}, domain.ErrNotFound
	}
	return r, f.err("ConsumeReset")
}

func (f *fakeRepos) DeleteResets(_ context.Context, userID string) error {
	for h, r := range f.resets {
		if r.UserID == userID {
			delete(f.resets, h)
		}
	}
	return f.err("DeleteResets")
}

func (f *fakeRepos) ReplaceSignUp(_ context.Context, s domain.SignUp) error {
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

func (f *fakeRepos) ConsumeSignUp(_ context.Context, tokenHash string) (domain.SignUp, error) {
	if err := f.err("ConsumeSignUp"); err != nil {
		return domain.SignUp{}, err
	}
	s, ok := f.signups[tokenHash]
	if !ok || !s.ExpiresAt.After(f.now()) {
		return domain.SignUp{}, domain.ErrNotFound
	}
	delete(f.signups, tokenHash)
	return s, nil
}
