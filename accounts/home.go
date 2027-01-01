package accounts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// The home provider (Options.Home): the app's own, kipitid for the kipit apps. The app runs the protocol (the client
// module) and hands the module who it vouched for.

// Kipitid is the app's kipitid world, when the home provider is kipitid: its sync makes a user for each person of the
// world before they sign in here (no email: not joined), keeps what kipitid says of them, and takes the friendships of
// an account linked to it. The storage methods keep the app's own tables; accountstest.RunKipitid is their contract.
type Kipitid[U any] interface {
	// Linked hands kipitid what userID's account, linked to it, owes it: its friendships, and kipitid's profile
	// pulled back. The link holds, and no session of the account starts, until it did.
	Linked(ctx context.Context, userID string) error
	// Synced is what the sync last wrote on u: kipitid's last sign-out everywhere (nil for none) and its ban.
	Synced(u U) (revokedAt *time.Time, banned bool)
	// HandOver links i to the account made here i.UserID, in place of the person the sync made for i who never signed
	// in, if any (what the app keeps of them moves onto the account), and marks the account owing kipitid a link
	// (Account.LinkOwed). ErrConflict when the account is linked already or i has an account.
	HandOver(ctx context.Context, i ExternalIdentity) error
	// OwedLinks are the accounts owing kipitid a link (Account.LinkOwed); SettleLink records one paid, clearing it.
	OwedLinks(ctx context.Context) ([]string, error)
	SettleLink(ctx context.Context, userID string) error
	// Leave takes the app off kipitid (issuer) in one transaction, keeping every account and what it has here:
	//   - each identity at issuer moves to LeftIssuer(issuer), in place of what an earlier Leave kept for its account
	//     or its subject; but a person who never signed in, whose subject is kept for an account, goes, what the app
	//     keeps of them moving onto the account (as HandOver). An account linked again since holds both: it is not such
	//     a person;
	//   - the sessions of those accounts end, their agents with them (as DeleteUserSessions), their reset links go, and
	//     they owe no link;
	//   - admins kipitid made (SetProviderAdmin) are members; adminID is an admin of the app's own, as those it had;
	//   - who kipitid banned is banned here (Account.BannedAt, no reason) and no admin, and Synced says it no more;
	//   - the sync's cursor goes, so the app starts without kipitid, and the sync writes nothing (ErrLeftKipitid) until
	//     Rejoin.
	// The people who never signed in stay too, listed by ListUsers from now on. ErrNotFound without an account of
	// adminID with an email, ErrConflict when it is banned, here or there, ErrNotOnKipitid when no identity is at issuer nor
	// kept under LeftIssuer(issuer): nothing changes. Run twice, it is the same. The app's own queries leave the kept
	// identities out (IsLeftIssuer): DeleteUser deletes an account that has no other for good, and none is a way in.
	Leave(ctx context.Context, issuer, adminID string) error
	// Left is whether the app left kipitid and didn't connect again since.
	Left(ctx context.Context) (bool, error)
	// Rejoin undoes Leave's hold on the sync, in one transaction: each identity kept under LeftIssuer(issuer) whose
	// account has no password and no passkey is at issuer again, the account owing kipitid a link when it has an email;
	// the others keep theirs, for the person to link.
	Rejoin(ctx context.Context, issuer string) error
}

// SignInHome signs in whom the home provider vouched for (id, from the ID token the app verified), making their
// account on their first sign-in: it returns the account and a session token, or *SecondStep for an account with a
// second factor. A first sign-in with the email of an account made here is ErrLinkRequired: the provider doesn't
// verify emails, so the account is handed over only by its own password or passkey (LinkHome). Refusals are audited.
func (s *Service[U]) SignInHome(ctx context.Context, id Identity) (U, string, error) {
	if err := needClient(ctx); err != nil {
		var none U
		return none, "", err
	}
	p := s.home()
	u, token, err := s.signInWith(ctx, p, id)
	return u, token, s.refused(ctx, p.Name, id.Email, err)
}

func (s *Service[U]) home() Provider {
	if s.opts.Home == nil {
		panic("accounts: a home sign-in without Options.Home")
	}
	p := *s.opts.Home
	p.Policy = ProviderHome
	return p
}

// homeRefuses is why the home provider's sign-in id may not sign u in, as kipitid's sync says: banned there, or signed
// out everywhere after it. Both are compared to the second, the ID token's auth_time precision: a sign-in right after
// the sign-out isn't older than it.
func (s *Service[U]) homeRefuses(u U, id Identity) error {
	if s.opts.Kipitid == nil {
		return nil
	}
	revoked, banned := s.opts.Kipitid.Synced(u)
	if banned {
		return Banned("")
	}
	if revokedBefore(s.signedInAt(id.AuthTime), revoked) {
		return ErrSignInRevoked
	}
	return nil
}

// revokedBefore is whether a sign-in at at came before a sign-out everywhere at revoked (nil for none).
// shortcut: a sign-in in the same second as the sign-out but before it holds; keep the ended sids if that matters.
func revokedBefore(at time.Time, revoked *time.Time) bool {
	return revoked != nil && at.Before(revoked.Truncate(time.Second))
}

// homeEmail is id's email for a first sign-in here: ErrLinkRequired when an account made here has it, or was the
// person's before the app left the provider.
func (s *Service[U]) homeEmail(ctx context.Context, id Identity) (string, error) {
	email, err := NormalizeEmail(id.Email)
	if err != nil {
		return "", ErrHomeEmailMissing
	}
	other, err := s.madeHere(ctx, id, email)
	if errors.Is(err, ErrNotFound) {
		return email, nil
	}
	if err != nil {
		return "", err
	}
	if linked, err := s.homeLinked(ctx, s.acct(&other).ID); err != nil {
		return "", err
	} else if linked {
		return "", ErrHomeEmailTaken
	}
	return "", ErrLinkRequired
}

// homeLinked is whether account userID signs in at the home provider.
func (s *Service[U]) homeLinked(ctx context.Context, userID string) (bool, error) {
	is, err := s.repo.ListIdentities(ctx, userID)
	return slices.ContainsFunc(is, func(i ExternalIdentity) bool { return i.Issuer == s.opts.Home.Issuer }), err
}

// homeOnly is whether account userID signs in only at the home provider: no password or passkey of its own, and no
// reset link to set one.
func (s *Service[U]) homeOnly(ctx context.Context, userID string) (bool, error) {
	if s.opts.Home == nil {
		return false, nil
	}
	return s.homeLinked(ctx, userID)
}

// notAtHome is ErrAtProvider for an account the home provider signs in: how it signs in, and its admin, are the
// provider's.
func (s *Service[U]) notAtHome(ctx context.Context, userID string) error {
	if home, err := s.homeOnly(ctx, userID); err != nil || home {
		return cmp.Or(err, error(ErrAtProvider))
	}
	return nil
}

// join gives u, a person the sync made, id's email: they are on the app from now on.
func (s *Service[U]) join(ctx context.Context, p Provider, u U, id Identity) (U, error) {
	var none U
	a := s.acct(&u)
	email, err := s.homeEmail(ctx, id)
	if err == nil {
		if err = s.repo.JoinUser(ctx, a.ID, email); errors.Is(err, ErrConflict) {
			err = ErrHomeEmailTaken
		}
	}
	if errors.Is(err, ErrHomeEmailTaken) {
		// Here twice at once (the other joined them), or the email is another account's.
		if u, err := s.repo.GetUser(ctx, a.ID); err == nil && s.acct(&u).Email != "" {
			return u, nil
		}
		return none, ErrHomeEmailTaken
	}
	if err != nil {
		return none, err
	}
	a.Email = email
	s.Record(ctx, AuditEvent{Kind: AuditRegistered, Email: email, Detail: p.Name})
	return u, nil
}

// settle hands kipitid what u owes it, before any session of u starts: kipitid must hold the friendships of an
// account linked to it, or nobody could remove them.
func (s *Service[U]) settle(ctx context.Context, u U) error {
	if s.opts.Kipitid == nil {
		return nil
	}
	id := s.acct(&u).ID
	if !s.acct(&u).LinkOwed {
		return nil
	}
	if err := s.opts.Kipitid.Linked(ctx, id); err != nil {
		s.log.Warn("kipitid didn't take a linked account's friendships: no session until it does", "user", id, "err", err)
		return ErrProviderUnavailable
	}
	return s.opts.Kipitid.SettleLink(ctx, id)
}

// setHomeAdmin makes a admin or not as the home provider's groups say, at each sign-in, the last admin too, for the
// admins the provider made: an admin of the app's own stays one, and the app's, whatever the provider says
// (Repo.SetProviderAdmin), so linking never takes the app's last admin. a's groups are the store's after.
func (s *Service[U]) setHomeAdmin(ctx context.Context, a *Account, p Provider, admin bool) error {
	if !admin && !a.IsAdmin() {
		return nil
	}
	if err := s.repo.SetProviderAdmin(ctx, a.ID, admin); err != nil {
		return err
	}
	// Checked again after the write: a leave alongside takes the row, or shows here.
	if err := s.notLeft(ctx); err != nil {
		return errors.Join(err, s.repo.SetProviderAdmin(context.WithoutCancel(ctx), a.ID, false))
	}
	u, err := s.repo.GetUser(ctx, a.ID)
	if err != nil {
		return err
	}
	was := a.IsAdmin()
	a.Groups = s.acct(&u).Groups
	if a.IsAdmin() == was {
		return nil
	}
	kind := AuditGroupAdded
	if !a.IsAdmin() {
		kind = AuditGroupRemoved
	}
	s.Record(ctx, AuditEvent{Kind: kind, Email: a.Email, Actor: p.Name, Detail: GroupAdmin})
	return nil
}

// FinishLinks hands kipitid what the accounts linked before it took them owe it (kipitid down at the link, or the
// links made before the app knew kipitid), after a first sync brought its people.
func (s *Service[U]) FinishLinks(ctx context.Context) error {
	if s.opts.Kipitid == nil {
		return nil
	}
	owed, err := s.opts.Kipitid.OwedLinks(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range owed {
		if err := s.opts.Kipitid.Linked(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("finishing %s's link: %w", id, err))
		} else if err := s.opts.Kipitid.SettleLink(ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// homeSession is how Authenticate holds a session of the home provider's: a session not signed in there holds only
// while the account isn't the provider's, and never with LocalOff; one signed in there holds unless kipitid banned
// the account or signed it out everywhere since (it goes then, for good), and is admin only if the provider said so.
func (s *Service[U]) homeSession(ctx context.Context, u *U, sess Session) error {
	a := s.acct(u)
	if !slices.Contains(sess.AMR, amrExternal) {
		if s.opts.LocalOff {
			return ErrSignedOut
		}
		// Linking ends the password's sessions; this covers a link racing a sign-in.
		linked, err := s.homeOnly(ctx, a.ID)
		if err == nil && linked {
			err = ErrSignedOut
		}
		return err
	}
	if s.opts.Home == nil {
		return nil
	}
	if s.opts.Kipitid != nil {
		revoked, banned := s.opts.Kipitid.Synced(*u)
		if banned || revokedBefore(sess.CreatedAt, revoked) {
			_ = s.repo.DeleteSession(ctx, sess.TokenHash)
			return ErrSignedOut
		}
	}
	if !sess.Admin && a.IsAdmin() {
		a.Groups = slices.DeleteFunc(slices.Clone(a.Groups), func(g string) bool { return g == GroupAdmin })
	}
	return nil
}
