package accountstest

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The fake's providers and the identities linked to its accounts. It keeps providers as kipitid's store does: an
// identity needs a provider of its issuer (accounts.ErrProviderGone), and an account keeps a way in.

// AddProvider stores p, as the app's screens do, and returns it with its ID.
func (f *Fake[U]) AddProvider(p accounts.Provider) accounts.Provider {
	f.mu.Lock()
	defer f.mu.Unlock()
	p.ID, p.CreatedAt = f.id(), f.now()
	f.providers[p.ID] = p
	return p
}

// PutProvider replaces provider p, as the app's screens change it.
func (f *Fake[U]) PutProvider(p accounts.Provider) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providers[p.ID] = p
}

// RemoveProvider deletes provider id, whatever its accounts: its identities stay, dormant.
func (f *Fake[U]) RemoveProvider(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.providers, id)
}

// Racing runs as an identity is about to be linked, or an account made with one: what happens meanwhile. It runs
// outside the fake's lock.
func (f *Fake[U]) Racing(run func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.racing = run
}

func (f *Fake[U]) race() {
	f.mu.Lock()
	run := f.racing
	f.mu.Unlock()
	if run != nil {
		run()
	}
}

func (f *Fake[U]) ListProviders(context.Context) ([]accounts.Provider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []accounts.Provider{}
	for _, p := range f.providers {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b accounts.Provider) int { return strings.Compare(a.Name, b.Name) })
	return out, f.err("ListProviders")
}

func (f *Fake[U]) GetProvider(_ context.Context, id string) (accounts.Provider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetProvider"); err != nil {
		return accounts.Provider{}, err
	}
	p, ok := f.providers[id]
	if !ok {
		return accounts.Provider{}, accounts.ErrNotFound
	}
	return p, nil
}

// SignsIn is whether account userID has a way in besides identity skipID and provider skipProvider, as the store
// checks it: a password, a passkey, or an identity at another provider that exists.
func (f *Fake[U]) SignsIn(userID, skipID, skipProvider string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.signsIn(userID, skipID, skipProvider)
}

func (f *Fake[U]) signsIn(userID, skipID, skipProvider string) bool {
	if u, ok := f.users[userID]; ok && f.acct(&u).PasswordHash != "" || f.hasPasskey(userID) {
		return true
	}
	for _, i := range f.identities {
		if i.UserID != userID || i.ID == skipID {
			continue
		}
		for _, p := range f.providers {
			if p.Issuer == i.Issuer && p.ID != skipProvider {
				return true
			}
		}
	}
	return false
}

func (f *Fake[U]) LinkIdentity(_ context.Context, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	f.race()
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("LinkIdentity"); err != nil {
		return accounts.ExternalIdentity{}, err
	}
	return f.link(i)
}

func (f *Fake[U]) LinkFirstIdentity(_ context.Context, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	f.race()
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("LinkFirstIdentity"); err != nil {
		return accounts.ExternalIdentity{}, err
	}
	for _, o := range f.identities {
		if o.UserID == i.UserID && o.Issuer == i.Issuer {
			return accounts.ExternalIdentity{}, accounts.ErrConflict
		}
	}
	return f.link(i)
}

func (f *Fake[U]) LinkOwedIdentity(ctx context.Context, i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	linked, err := f.LinkFirstIdentity(ctx, i)
	if err != nil {
		return linked, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return linked, f.update(i.UserID, func(a *accounts.Account) { a.LinkOwed = true })
}

func (f *Fake[U]) link(i accounts.ExternalIdentity) (accounts.ExternalIdentity, error) {
	if !slices.ContainsFunc(f.providerList(), func(p accounts.Provider) bool { return p.Issuer == i.Issuer }) {
		return accounts.ExternalIdentity{}, accounts.ErrProviderGone
	}
	for _, o := range f.identities {
		if o.Issuer == i.Issuer && o.Subject == i.Subject {
			return accounts.ExternalIdentity{}, accounts.ErrConflict
		}
	}
	if _, ok := f.users[i.UserID]; !ok {
		return accounts.ExternalIdentity{}, accounts.ErrNotFound
	}
	i.ID, i.CreatedAt, i.LastUsedAt = f.id(), f.now(), nil
	f.identities[i.ID] = i
	return i, nil
}

func (f *Fake[U]) providerList() []accounts.Provider {
	out := make([]accounts.Provider, 0, len(f.providers))
	for _, p := range f.providers {
		out = append(out, p)
	}
	return out
}

func (f *Fake[U]) GetIdentity(_ context.Context, issuer, subject string) (accounts.ExternalIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetIdentity"); err != nil {
		return accounts.ExternalIdentity{}, err
	}
	if i, ok := f.identity(issuer, subject); ok {
		return i, nil
	}
	return accounts.ExternalIdentity{}, accounts.ErrNotFound
}

func (f *Fake[U]) identity(issuer, subject string) (accounts.ExternalIdentity, bool) {
	for _, i := range f.identities {
		if i.Issuer == issuer && i.Subject == subject {
			return i, true
		}
	}
	return accounts.ExternalIdentity{}, false
}

func (f *Fake[U]) ListIdentities(_ context.Context, userID string) ([]accounts.ExternalIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []accounts.ExternalIdentity{}
	for _, i := range f.identities {
		if i.UserID == userID {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b accounts.ExternalIdentity) int { return strings.Compare(a.ID, b.ID) })
	return out, f.err("ListIdentities")
}

func (f *Fake[U]) IdentityUsed(_ context.Context, id, email string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("IdentityUsed"); err != nil {
		return err
	}
	i, ok := f.identities[id]
	if !ok {
		return accounts.ErrNotFound
	}
	i.Email, i.LastUsedAt = email, &at
	f.identities[id] = i
	return nil
}

func (f *Fake[U]) UnlinkIdentity(_ context.Context, userID, id string) (accounts.ExternalIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("UnlinkIdentity"); err != nil {
		return accounts.ExternalIdentity{}, err
	}
	i, ok := f.identities[id]
	if !ok || i.UserID != userID {
		return accounts.ExternalIdentity{}, accounts.ErrNotFound
	}
	if !f.signsIn(userID, id, "") {
		return accounts.ExternalIdentity{}, accounts.ErrConflict
	}
	delete(f.identities, id)
	return i, nil
}

func (f *Fake[U]) CreateExternalUser(_ context.Context, u U, i accounts.ExternalIdentity) (U, error) {
	f.race()
	f.mu.Lock()
	defer f.mu.Unlock()
	var none U
	if err := f.err("CreateExternalUser"); err != nil {
		return none, err
	}
	if _, ok := f.identity(i.Issuer, i.Subject); ok {
		return none, accounts.ErrConflict
	}
	a := f.acct(&u)
	a.PasswordHash, a.Groups = "", nil
	return f.createLinked(u, i, func() {})
}

// createLinked creates u linked to i, at once: undo undoes what the caller did before, if the link fails.
func (f *Fake[U]) createLinked(u U, i accounts.ExternalIdentity, undo func()) (U, error) {
	var none U
	created, err := f.create(u)
	if err != nil {
		undo()
		return none, err
	}
	i.UserID = f.acct(&created).ID
	if _, err := f.link(i); err != nil {
		f.forget(i.UserID)
		undo()
		return none, err
	}
	return created, nil
}

// AcceptExternalInvite is AcceptInvite, the identity linked in the same transaction.
func (f *Fake[U]) AcceptExternalInvite(_ context.Context, tokenHash string, u U, i accounts.ExternalIdentity) (U, error) {
	f.race()
	f.mu.Lock()
	defer f.mu.Unlock()
	var none U
	if err := f.err("AcceptExternalInvite"); err != nil {
		return none, err
	}
	if _, ok := f.identity(i.Issuer, i.Subject); ok {
		return none, accounts.ErrConflict
	}
	for id, inv := range f.invites {
		if inv.TokenHash != tokenHash || !f.live(inv) {
			continue
		}
		a := f.acct(&u)
		a.Email, a.Groups, a.PasswordHash, a.EmailVerifiedAt = inv.Email, nil, "", nil
		if inv.Emailed {
			at := f.now()
			a.EmailVerifiedAt = &at
		}
		now := f.now()
		inv.UsedAt = &now
		f.invites[id] = inv
		return f.createLinked(u, i, func() { inv.UsedAt = nil; f.invites[id] = inv })
	}
	return none, accounts.ErrNotFound
}

func (f *Fake[U]) SetSessionConfirmed(_ context.Context, tokenHash string, at time.Time) error {
	f.mu.Lock()
	err := f.err("SetSessionConfirmed")
	f.mu.Unlock()
	if err != nil {
		return err
	}
	return f.ConfirmSession(tokenHash, at)
}

func (f *Fake[U]) JoinUser(_ context.Context, id, email string) error {
	f.race()
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("JoinUser"); err != nil {
		return err
	}
	u, ok := f.users[id]
	if !ok {
		return accounts.ErrNotFound
	}
	if f.acct(&u).Email != "" {
		return accounts.ErrConflict
	}
	for _, o := range f.users {
		if f.acct(&o).Email == email {
			return accounts.ErrConflict
		}
	}
	return f.update(id, func(a *accounts.Account) { a.Email = email })
}

func (f *Fake[U]) SetProviderAdmin(_ context.Context, id string, admin bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("SetProviderAdmin"); err != nil {
		return err
	}
	u, ok := f.users[id]
	if !ok {
		return accounts.ErrNotFound
	}
	// The provider manages only the admin it gave: an admin of the app's own stays one, and stays the app's.
	if f.acct(&u).IsAdmin() && !f.byProvider[id] {
		return nil
	}
	if admin {
		f.byProvider[id] = true
	} else {
		delete(f.byProvider, id)
	}
	return f.update(id, func(a *accounts.Account) {
		a.Groups = slices.DeleteFunc(slices.Clone(a.Groups), func(g string) bool { return g == accounts.GroupAdmin })
		if admin {
			a.Groups = append(a.Groups, accounts.GroupAdmin)
			slices.Sort(a.Groups)
		}
	})
}
