package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

const purposeRecover = "recover"

// RecoverOptions starts adding a passkey with a reset link (token), for whoever lost theirs. The link is the first
// step only, as for a new password: an account with a second factor gives a code too, unless it is a recovery link,
// which removes them.
func (s *Service[U]) RecoverOptions(ctx context.Context, token string) (RecoveryStart, error) {
	if err := s.wayIn(ctx); err != nil {
		return RecoveryStart{}, err
	}
	if s.opts.Passkeys == nil {
		return RecoveryStart{}, s.errPasskeysOff()
	}
	r, u, err := s.resetUser(ctx, token)
	if err != nil {
		return RecoveryStart{}, err
	}
	a := s.acct(&u)
	code := a.MFA && !r.Recovery
	if code {
		methods := s.methods(ctx, a)
		if !slices.Contains(methods, "totp") && !slices.Contains(methods, "recovery") {
			return RecoveryStart{}, ErrRecoveryNeedsAdmin
		}
	}
	existing, err := s.repo.ListPasskeys(ctx, a.ID)
	if err != nil {
		return RecoveryStart{}, err
	}
	named := *a
	if a.Email == "" {
		named.Email = a.Name // what the device lists the passkey under
	}
	options, state, err := s.opts.Passkeys.BeginRegistration(named, existing)
	c, err := s.begin(purposeRecover, a.ID, options, state, err)
	return RecoveryStart{Ceremony: c, Code: code, Email: a.Email == ""}, err
}

// RecoverWithPasskey consumes a reset link (token) by adding the passkey the browser made for the ceremony, once the
// account's second factor passed with code when it has one. Every other session is signed out, pending links and
// sign-ins die, and the account is signed in with the new passkey. email is for an account with none yet, as
// ResetPassword's.
func (s *Service[U]) RecoverWithPasskey(ctx context.Context, token, code, email, ceremonyID, name string, response []byte) (U, string, NewPasskey, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", NewPasskey{}, err
	}
	var none U
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxPasskeyName {
		return none, "", NewPasskey{}, ErrPasskeyName
	}
	r, u, err := s.resetUser(ctx, token)
	if err != nil {
		return none, "", NewPasskey{}, err
	}
	a := s.acct(&u)
	c, _, ok := s.ceremonies.take(ceremonyID)
	if !ok || c.purpose != purposeRecover || c.userID != a.ID || s.opts.Passkeys == nil {
		return none, "", NewPasskey{}, ErrPasskeyRefused
	}
	existing, err := s.repo.ListPasskeys(ctx, a.ID)
	if err != nil {
		return none, "", NewPasskey{}, err
	}
	p, err := s.opts.Passkeys.FinishRegistration(*a, existing, c.state, response)
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return none, "", NewPasskey{}, ErrPasskeyRefused
	}
	if a.MFA && !r.Recovery {
		if _, err := s.verify(ctx, a, Proof{Code: code}); err != nil {
			return none, "", NewPasskey{}, err
		}
	}
	if err := s.giveEmail(ctx, &u, email); err != nil {
		return none, "", NewPasskey{}, err
	}
	if r, err = s.repo.ConsumeReset(ctx, HashToken(token)); errors.Is(err, ErrNotFound) {
		return none, "", NewPasskey{}, ErrInvalidReset
	} else if err != nil {
		return none, "", NewPasskey{}, err
	}
	if r.Recovery {
		if err := s.removeSecondFactors(ctx, a); err != nil {
			return none, "", NewPasskey{}, err
		}
	}
	p.Name = name
	if p, err = s.repo.CreatePasskey(ctx, p); errors.Is(err, ErrConflict) {
		return none, "", NewPasskey{}, ErrPasskeyExists
	} else if err != nil {
		return none, "", NewPasskey{}, err
	}
	added := NewPasskey{Passkey: p}
	codes, hashes := newRecoveryCodes()
	if ok, err := s.repo.AddRecoveryCodes(ctx, a.ID, hashes); err != nil {
		return none, "", NewPasskey{}, err
	} else if ok {
		added.RecoveryCodes = codes
	}
	if err := s.endSessions(ctx, a.ID, ""); err != nil {
		return none, "", NewPasskey{}, err
	}
	s.dropPending(a.ID)
	if err := s.repo.DeleteResets(ctx, a.ID); err != nil {
		return none, "", NewPasskey{}, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditPasskeyRecovered, Email: a.Email, Detail: name})
	amr := []string{p.AMR(), amrMFA}
	session, err := s.startSession(ctx, a.ID, amr, s.now())
	if err != nil {
		return none, "", NewPasskey{}, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSignIn, Email: a.Email, Detail: strings.Join(amr, " ")})
	return u, session, added, nil
}

// resetUser is an unexpired reset link (token) and its account, not banned. The link stays for ConsumeReset.
func (s *Service[U]) resetUser(ctx context.Context, token string) (PasswordReset, U, error) {
	var none U
	r, err := s.repo.FindReset(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return r, none, ErrInvalidReset
	} else if err != nil {
		return r, none, err
	}
	u, err := s.repo.GetUser(ctx, r.UserID)
	if errors.Is(err, ErrNotFound) {
		return r, none, ErrInvalidReset
	} else if err != nil {
		return r, none, err
	}
	if a := s.acct(&u); a.BannedAt != nil {
		return r, none, Banned(a.BanReason)
	}
	if home, err := s.homeOnly(ctx, r.UserID); err != nil {
		return r, none, err
	} else if home {
		return r, none, ErrInvalidReset
	}
	return r, u, nil
}

// RecoveryLink emails account id a recovery link, for whoever lost every second factor: opening it removes them,
// then adds a passkey or sets a new password. It goes to the account's address alone, never to the admin, so an admin
// may send one to another admin; without email, CommandRecoveryLink makes one on the server. Neither does for an account
// the home provider signs in (ErrAtProvider): its second factors are there.
func (s *Service[U]) RecoveryLink(ctx context.Context, me U, id string) error {
	if err := s.localOff(); err != nil {
		return err
	}
	u, err := s.Other(ctx, me, id)
	if err != nil {
		return err
	}
	a := s.acct(&u)
	if a.BannedAt != nil {
		return ErrBannedUser
	}
	if err := s.notAtHome(ctx, a.ID); err != nil {
		return err
	}
	if s.opts.Mailer == nil {
		return s.errRecoveryNeedsEmail()
	}
	link, err := s.issueReset(ctx, a, AdminResetTTL, true)
	if err != nil {
		return err
	}
	subject, body := emailsIn(a.Language).recoveryLink.render(s.brand(ctx), "", link)
	if err := s.opts.Mailer.Send(ctx, a.Email, subject, body); err != nil {
		_ = s.repo.DeleteResets(context.WithoutCancel(ctx), a.ID)
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRecoveryLink, Email: a.Email, Actor: s.acct(&me).Email})
	return nil
}

// CommandRecoveryLink is a recovery link for the account of email, printed on the server (by
// Options.RecoveryCommand, which the log names): without email, or for the last admin. Whoever has a shell there owns
// the database anyway.
func (s *Service[U]) CommandRecoveryLink(ctx context.Context, email string) (string, error) {
	if err := s.localOff(); err != nil {
		return "", err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return "", err
	}
	u, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		return "", err
	}
	a := s.acct(&u)
	if a.BannedAt != nil {
		return "", ErrBannedUser
	}
	if err := s.notAtHome(ctx, a.ID); err != nil {
		return "", err
	}
	link, err := s.issueReset(ctx, a, AdminResetTTL, true)
	if err != nil {
		return "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRecoveryLink, Email: a.Email, Detail: s.opts.RecoveryCommand})
	return link, nil
}

// removeSecondFactors removes a's passkeys, authenticator app and recovery codes, as a recovery link does when used.
func (s *Service[U]) removeSecondFactors(ctx context.Context, a *Account) error {
	if err := s.repo.RemoveSecondFactors(ctx, a.ID); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSecondFactorsRemoved, Email: a.Email})
	return nil
}
