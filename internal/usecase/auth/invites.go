package auth

import (
	"context"
	"errors"
	"net/url"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// InviteLink is a new invite with the link to hand to the person; the link can't be shown again (only its hash is
// stored). EmailSent is whether it was also emailed.
type InviteLink struct {
	domain.Invite
	Link      string `json:"link"`
	EmailSent bool   `json:"emailSent"`
}

// CreateInvite makes a link to join with email, mailing it when send is set and the server sends email.
func (s *Service) CreateInvite(ctx context.Context, me domain.User, email string, send bool) (InviteLink, error) {
	if !me.IsAdmin() {
		return InviteLink{}, ErrNotAdmin
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return InviteLink{}, err
	}
	if _, err := s.repos.GetUserByEmail(ctx, email); err == nil {
		return InviteLink{}, ErrEmailTaken
	} else if !errors.Is(err, domain.ErrNotFound) {
		return InviteLink{}, err
	}
	token := randomToken(32)
	i, err := s.repos.CreateInvite(ctx, domain.Invite{TokenHash: hashToken(token), Email: email, CreatedBy: me.ID,
		ExpiresAt: s.now().Add(InviteTTL)})
	if err != nil {
		return InviteLink{}, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditInviteCreated, Email: email, Actor: me.Email})
	out := InviteLink{Invite: i, Link: s.opts.AppURL + "/invite#token=" + url.QueryEscape(token)}
	// Until they pick one, invitees get the language of the admin inviting them.
	if out.EmailSent = send && s.mail(ctx, email, emailsIn(me.Language).invite, out.Link); out.EmailSent {
		// Only an emailed link, accepted, shows that the email reaches its owner.
		if err := s.repos.MarkInviteEmailed(ctx, i.ID); err != nil {
			return InviteLink{}, err
		}
		out.Emailed = true
	}
	return out, nil
}

func (s *Service) ListInvites(ctx context.Context, me domain.User) ([]domain.Invite, error) {
	if !me.IsAdmin() {
		return nil, ErrNotAdmin
	}
	return s.repos.ListInvites(ctx)
}

func (s *Service) DeleteInvite(ctx context.Context, me domain.User, id string) error {
	if !me.IsAdmin() {
		return ErrNotAdmin
	}
	i, err := s.repos.DeleteInvite(ctx, id)
	if err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditInviteDeleted, Email: i.Email, Actor: me.Email})
	return nil
}

// PreviewInvite is the email an invite is for, shown on its page before the account is made: only to whoever holds
// its token, with the same ErrInvalidInvite for an unknown, used, expired or revoked one (AcceptInvite's answer).
func (s *Service) PreviewInvite(ctx context.Context, token string) (string, error) {
	i, err := s.repos.GetInvite(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return "", ErrInvalidInvite
	} else if err != nil {
		return "", err
	}
	// The invitee's own email: they may as well learn now that it got an account since.
	if _, err := s.repos.GetUserByEmail(ctx, i.Email); err == nil {
		return "", ErrEmailTaken
	} else if !errors.Is(err, domain.ErrNotFound) {
		return "", err
	}
	// Logged once: a reload, or a leaked link opened over and over, adds nothing.
	if first, err := s.repos.OpenInvite(ctx, i.ID); err != nil {
		return "", err
	} else if first {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditInviteOpened, Email: i.Email})
	}
	return i.Email, nil
}

// AcceptInvite creates the invited account and returns it with a session token.
func (s *Service) AcceptInvite(ctx context.Context, token, name, username, password string) (domain.User, string, error) {
	u, session, _, err := s.acceptInvite(ctx, token, name, username, &newAccount{password: password})
	return u, session, err
}

// AcceptInviteWithPasskey is AcceptInvite with a passkey; the recovery codes it brought come back too.
func (s *Service) AcceptInviteWithPasskey(ctx context.Context, token, name, username string, p PasskeyAnswer) (domain.User, string, []string, error) {
	return s.acceptInvite(ctx, token, name, username, &newAccount{passkey: &p})
}

func (s *Service) acceptInvite(ctx context.Context, token, name, username string, c *newAccount) (domain.User, string, []string, error) {
	u, err := s.newUser("", name, username, c)
	if err != nil {
		return domain.User{}, "", nil, err
	}
	u, err = s.repos.AcceptInvite(ctx, hashToken(token), u, nil)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return domain.User{}, "", nil, ErrInvalidInvite
	case errors.Is(err, domain.ErrUsernameTaken):
		return domain.User{}, "", nil, err
	case errors.Is(err, domain.ErrConflict): // the email got an account since
		return domain.User{}, "", nil, ErrEmailTaken
	case err != nil:
		return domain.User{}, "", nil, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditInviteAccepted, Email: u.Email})
	session, codes, err := s.signedUp(ctx, &u, c)
	return u, session, codes, err
}

// mail sends e with link to an address, reporting whether it went; a failure is logged, the link still works.
func (s *Service) mail(ctx context.Context, to string, e email, link string) bool {
	if s.mailer == nil {
		return false
	}
	subject, body := e.render(s.brandName(ctx), link)
	if err := s.mailer.Send(ctx, to, subject, body); err != nil {
		s.log.Error("send email", "subject", subject, "err", err)
		return false
	}
	return true
}
