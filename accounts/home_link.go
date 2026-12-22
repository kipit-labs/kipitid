package accounts

import (
	"context"
	"errors"
)

// LinkHome hands the account made here with id's email over to the home provider, once password proves it the
// person's (counted by the sign-in locks, as Login's), and signs it in as the provider's: its password, passkeys and
// second factors go, and so do its sessions, as the provider signs it in from now on. An account with a second factor
// passes it first (*SecondStep). device is the browser's device cookie (DeviceToken).
func (s *Service[U]) LinkHome(ctx context.Context, id Identity, password, device string) (U, string, error) {
	var none U
	if s.opts.PasswordsOff {
		return none, "", ErrPasswordsOff
	}
	p := s.home()
	u, email, err := s.linkable(ctx, p, id)
	if err != nil {
		return none, "", s.refused(ctx, p.Name, id.Email, err)
	}
	if err := s.netLock(ctx, email); err != nil {
		return none, "", err
	}
	if err := s.checkSignInPassword(ctx, email, s.acct(&u), password, device); err != nil {
		return none, "", err
	}
	return s.handOver(ctx, p, u, id, amrPassword, false)
}

// LinkHomeOptions starts the passkey ceremony LinkHomeWithPasskey finishes, local login off too: it signs no one in by
// itself.
func (s *Service[U]) LinkHomeOptions() (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, s.errPasskeysOff()
	}
	options, state, err := s.opts.Passkeys.BeginLogin("", nil)
	return s.begin(purposeSignIn, "", options, state, err)
}

// LinkHomePasskeys reports whether LinkHomeWithPasskey can take over the account made here with id's email: the app
// takes passkeys and the account has one. Local login off leaves it open, as it does the passkey link.
func (s *Service[U]) LinkHomePasskeys(ctx context.Context, id Identity) (bool, error) {
	u, _, err := s.linkable(ctx, s.home(), id)
	if err != nil || s.opts.Passkeys == nil {
		return false, err
	}
	keys, err := s.repo.ListPasskeys(ctx, s.acct(&u).ID)
	return len(keys) > 0, err
}

// LinkHomeWithPasskey is LinkHome with one of the account's passkeys, which is a second factor on its own.
func (s *Service[U]) LinkHomeWithPasskey(ctx context.Context, id Identity, ceremonyID string, response []byte) (U, string, error) {
	var none U
	if err := needClient(ctx); err != nil {
		return none, "", err
	}
	p := s.home()
	u, _, err := s.linkable(ctx, p, id)
	if err != nil {
		return none, "", s.refused(ctx, p.Name, id.Email, err)
	}
	a := s.acct(&u)
	pk, err := s.finishLogin(ctx, ceremonyID, purposeSignIn, "", response, func(_, userID string) ([]Passkey, error) {
		if userID != a.ID {
			return nil, ErrNotFound
		}
		return s.repo.ListPasskeys(ctx, a.ID)
	})
	if err != nil {
		s.Record(ctx, AuditEvent{Kind: AuditSignInFailed, Email: a.Email, Detail: "passkey"})
		return none, "", err
	}
	return s.handOver(ctx, p, u, id, pk.AMR(), true)
}

// linkable is the account made here id may link (madeHere), not the home provider's yet, and its email.
func (s *Service[U]) linkable(ctx context.Context, p Provider, id Identity) (U, string, error) {
	var none U
	email, err := NormalizeEmail(id.Email)
	if id.Subject == "" || id.Issuer != "" && id.Issuer != p.Issuer || err != nil {
		return none, "", ErrHomeEmailMissing
	}
	u, err := s.madeHere(ctx, id, email)
	if errors.Is(err, ErrNotFound) {
		return none, "", ErrLinkExpired
	}
	if err != nil {
		return none, "", err
	}
	linked, err := s.homeLinked(ctx, s.acct(&u).ID)
	if err != nil {
		return none, "", err
	}
	if linked {
		return none, "", ErrLinkExpired
	}
	// The person kipitid's sync made knows its bans and sign-outs: a sign-in held past one links nothing.
	if i, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject); err == nil {
		holder, err := s.repo.GetUser(ctx, i.UserID)
		if err != nil {
			return none, "", err
		}
		if s.acct(&holder).Email != "" { // the subject has an account here since
			return none, "", ErrLinkExpired
		}
		if err := s.homeRefuses(holder, id); err != nil {
			return none, "", err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return none, "", err
	}
	return u, s.acct(&u).Email, nil
}

// handOver links u to the home provider's id once its first factor (first, its amr) passed: after its second factor
// when it has one and passed none (a passkey is one).
func (s *Service[U]) handOver(ctx context.Context, p Provider, u U, id Identity, first string, passed bool) (U, string, error) {
	var none U
	a := s.acct(&u)
	if a.BannedAt != nil {
		return none, "", s.refused(ctx, p.Name, id.Email, Banned(a.BanReason))
	}
	ext := ExternalIdentity{UserID: a.ID, Issuer: p.Issuer, Subject: id.Subject, Email: id.Email}
	if a.MFA && !passed {
		return none, "", s.secondStep(ctx, u, first, "", &providerSession{id: id, link: &ext, home: true})
	}
	return s.linkHeld(ctx, p, u, id, ext)
}

// linkHeld links the account to ext, drops its own ways in and its sessions, and starts its first session as the
// provider's.
func (s *Service[U]) linkHeld(ctx context.Context, p Provider, u U, id Identity, ext ExternalIdentity) (U, string, error) {
	var none U
	err := s.notLeft(ctx)
	if err != nil {
		return none, "", err
	}
	if s.opts.Kipitid != nil {
		err = s.opts.Kipitid.HandOver(ctx, ext)
	} else {
		_, err = s.repo.LinkOwedIdentity(ctx, ext) // the provider may become kipitid: the account owes it a link then
	}
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) { // linked, or gone, meanwhile
		return none, "", s.refused(ctx, p.Name, id.Email, ErrLinkExpired)
	}
	if err != nil {
		return none, "", err
	}
	if err := s.notLeft(ctx); err != nil { // left meanwhile: the account keeps its own ways in
		return none, "", err
	}
	if err := s.repo.UpdatePassword(ctx, ext.UserID, ""); err != nil {
		return none, "", err
	}
	if err := s.repo.RemoveSecondFactors(ctx, ext.UserID); err != nil {
		return none, "", err
	}
	// Whoever else had the password is out: the provider signs the account in from now on.
	if err := s.endSessions(ctx, ext.UserID, ""); err != nil {
		return none, "", err
	}
	s.dropPending(ext.UserID)
	if u, err = s.repo.GetUser(ctx, ext.UserID); err != nil { // the link took over the person, and what kipitid said
		return none, "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditExternalLinked, Email: s.acct(&u).Email, Detail: p.Name})
	u, token, err := s.externalSession(ctx, u, p, id)
	return u, token, s.refused(ctx, p.Name, id.Email, err)
}
