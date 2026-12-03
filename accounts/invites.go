package accounts

import (
	"context"
	"errors"
	"net/url"
)

// InviteLink is a new invite with the link to hand to the person; the link can't be shown again (only its hash is
// stored). EmailSent is whether it was also emailed.
type InviteLink struct {
	Invite
	Link      string `json:"link"`
	EmailSent bool   `json:"emailSent"`
}

// CreateInvite makes a link to join with email, mailing it when send is set and the server sends email.
func (s *Service[U]) CreateInvite(ctx context.Context, me U, email string, send bool) (InviteLink, error) {
	m := s.acct(&me)
	if !m.IsAdmin() {
		return InviteLink{}, ErrNotAdmin
	}
	if err := s.localOff(); err != nil { // people join at the home provider
		return InviteLink{}, err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return InviteLink{}, err
	}
	if _, err := s.repo.GetUserByEmail(ctx, email); err == nil {
		return InviteLink{}, ErrEmailTaken
	} else if !errors.Is(err, ErrNotFound) {
		return InviteLink{}, err
	}
	token := randomToken(32)
	i, err := s.repo.CreateInvite(ctx, Invite{TokenHash: HashToken(token), Email: email, CreatedBy: m.ID,
		ExpiresAt: s.now().Add(InviteTTL)})
	if err != nil {
		return InviteLink{}, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditInviteCreated, Email: email, Actor: m.Email})
	out := InviteLink{Invite: i, Link: s.opts.AppURL + "/invite#token=" + url.QueryEscape(token)}
	// Until they pick one, invitees get the language of the admin inviting them.
	if out.EmailSent = send && s.mailInvite(ctx, email, m.Language, out.Link); out.EmailSent {
		// Only an emailed link, accepted, shows that the email reaches its owner.
		if err := s.repo.MarkInviteEmailed(ctx, i.ID); err != nil {
			return InviteLink{}, err
		}
		out.Emailed = true
	}
	return out, nil
}

func (s *Service[U]) ListInvites(ctx context.Context, me U) ([]Invite, error) {
	if !s.acct(&me).IsAdmin() {
		return nil, ErrNotAdmin
	}
	return s.repo.ListInvites(ctx)
}

func (s *Service[U]) DeleteInvite(ctx context.Context, me U, id string) error {
	m := s.acct(&me)
	if !m.IsAdmin() {
		return ErrNotAdmin
	}
	i, err := s.repo.DeleteInvite(ctx, id)
	if err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditInviteDeleted, Email: i.Email, Actor: m.Email})
	return nil
}

// PreviewInvite is the email an invite is for, shown on its page before the account is made: only to whoever holds
// its token, with the same ErrInvalidInvite for an unknown, used, expired or revoked one (AcceptInvite's answer).
func (s *Service[U]) PreviewInvite(ctx context.Context, token string) (string, error) {
	if err := needClient(ctx); err != nil {
		return "", err
	}
	i, err := s.repo.GetInvite(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return "", ErrInvalidInvite
	} else if err != nil {
		return "", err
	}
	// The invitee's own email: they may as well learn now that it got an account since.
	if _, err := s.repo.GetUserByEmail(ctx, i.Email); err == nil {
		return "", ErrEmailTaken
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	// Logged once: a reload, or a leaked link opened over and over, adds nothing.
	if first, err := s.repo.OpenInvite(ctx, i.ID); err != nil {
		return "", err
	} else if first {
		s.Record(ctx, AuditEvent{Kind: AuditInviteOpened, Email: i.Email})
	}
	return i.Email, nil
}

// AcceptInvite creates the invited account and returns it with a session token.
func (s *Service[U]) AcceptInvite(ctx context.Context, token, name, username, password string) (U, string, error) {
	u, session, _, err := s.acceptInvite(ctx, token, name, username, &newAccount{password: password})
	return u, session, err
}

// AcceptInviteWithPasskey is AcceptInvite with a passkey; the recovery codes it brought come back too.
func (s *Service[U]) AcceptInviteWithPasskey(ctx context.Context, token, name, username string, p PasskeyAnswer) (U, string, []string, error) {
	return s.acceptInvite(ctx, token, name, username, &newAccount{passkey: &p})
}

func (s *Service[U]) acceptInvite(ctx context.Context, token, name, username string, c *newAccount) (U, string, []string, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", nil, err
	}
	var none U
	u, err := s.newUser("", name, username, c)
	if err != nil {
		return none, "", nil, err
	}
	u, err = s.repo.AcceptInvite(ctx, HashToken(token), u)
	switch {
	case errors.Is(err, ErrNotFound):
		return none, "", nil, ErrInvalidInvite
	case errors.Is(err, ErrUsernameTaken):
		return none, "", nil, err
	case errors.Is(err, ErrConflict): // the email got an account since
		return none, "", nil, ErrEmailTaken
	case err != nil:
		return none, "", nil, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditInviteAccepted, Email: s.acct(&u).Email})
	session, codes, err := s.signedUp(ctx, &u, c)
	return u, session, codes, err
}

// mailInvite sends the invite with link to an address, in lang, reporting whether it went; a failure is logged, the
// link still works.
func (s *Service[U]) mailInvite(ctx context.Context, to, lang, link string) bool {
	if s.opts.Mailer == nil {
		return false
	}
	pitch, ok := s.opts.Pitch[lang]
	if !ok {
		pitch = s.opts.Pitch["en"]
	}
	subject, body := emailsIn(lang).invite.render(s.brand(ctx), pitch, link)
	if err := s.opts.Mailer.Send(ctx, to, subject, body); err != nil {
		s.log.Error("send email", "subject", subject, "err", err)
		return false
	}
	return true
}
