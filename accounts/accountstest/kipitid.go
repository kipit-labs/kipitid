package accountstest

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// Kipitid is an app's kipitid world on a Fake (accounts.Kipitid): its sync's people, what kipitid said of each, and
// the links owed to it.
type Kipitid[U any] struct {
	*Fake[U]
	// LinkedErr makes Linked fail, as kipitid down does; Paid are the accounts Linked handed over, in order.
	LinkedErr error
	Paid      []string

	km      sync.Mutex
	revoked map[string]time.Time
	banned  map[string]bool
	// cursor is whether the sync wrote this store, left whether the app left kipitid since.
	cursor, left bool
}

// NewKipitid is f's kipitid world.
func NewKipitid[U any](f *Fake[U]) *Kipitid[U] {
	return &Kipitid[U]{Fake: f, revoked: map[string]time.Time{}, banned: map[string]bool{}}
}

var _ accounts.Kipitid[struct{ accounts.Account }] = (*Kipitid[struct{ accounts.Account }])(nil)

// Sync makes the person kipitid's sync brings who never signed in: an account with no email, linked to (issuer,
// subject).
func (k *Kipitid[U]) Sync(issuer, subject, name string) U {
	u, err := k.Pull(issuer, subject, name)
	if err != nil {
		panic(err)
	}
	return u
}

// Pull is Sync giving its error, and the person already here: accounts.ErrLeftKipitid once the app left.
func (k *Kipitid[U]) Pull(issuer, subject, name string) (U, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var u U
	if k.left {
		return u, accounts.ErrLeftKipitid
	}
	k.cursor = true
	if i, ok := k.identity(issuer, subject); ok {
		return k.users[i.UserID], nil
	}
	k.acct(&u).Name = name
	return k.createLinked(u, accounts.ExternalIdentity{Issuer: issuer, Subject: subject}, func() {})
}

// Connected is whether the store holds the sync's cursor: the app starts with kipitid only.
func (k *Kipitid[U]) Connected() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.cursor
}

// SignOutEverywhere records kipitid signing account id out everywhere at at.
func (k *Kipitid[U]) SignOutEverywhere(id string, at time.Time) {
	k.km.Lock()
	defer k.km.Unlock()
	k.revoked[id] = at
}

// Ban records kipitid banning account id, or lifting it.
func (k *Kipitid[U]) Ban(id string, banned bool) {
	k.km.Lock()
	defer k.km.Unlock()
	k.banned[id] = banned
}

// Owes marks account id owing kipitid a link, as the app's first sync finds the links made before it.
func (k *Kipitid[U]) Owes(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.update(id, func(a *accounts.Account) { a.LinkOwed = true }); err != nil {
		panic(err)
	}
}

func (k *Kipitid[U]) Linked(_ context.Context, userID string) error {
	if k.LinkedErr != nil {
		return k.LinkedErr
	}
	k.km.Lock()
	defer k.km.Unlock()
	k.Paid = append(k.Paid, userID)
	return nil
}

func (k *Kipitid[U]) Synced(u U) (*time.Time, bool) {
	id := k.acct(&u).ID
	k.km.Lock()
	defer k.km.Unlock()
	var revoked *time.Time
	if at, ok := k.revoked[id]; ok {
		revoked = &at
	}
	return revoked, k.banned[id]
}

func (k *Kipitid[U]) HandOver(_ context.Context, i accounts.ExternalIdentity) error {
	k.race()
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.err("HandOver"); err != nil {
		return err
	}
	if _, ok := k.users[i.UserID]; !ok {
		return accounts.ErrNotFound
	}
	for _, o := range k.identities {
		if o.UserID == i.UserID && o.Issuer == i.Issuer {
			return accounts.ErrConflict
		}
	}
	if held, ok := k.identity(i.Issuer, i.Subject); ok {
		person := k.users[held.UserID]
		if k.acct(&person).Email != "" {
			return accounts.ErrConflict
		}
		k.forget(held.UserID) // what the app keeps of the person moves onto the account
	}
	if _, err := k.link(i); err != nil {
		return err
	}
	return k.update(i.UserID, func(a *accounts.Account) { a.LinkOwed = true })
}

// DeleteUser is an app's Repo.DeleteUser connected to kipitid: an account linked to it leaves the app (it stays
// kipitid's person, with no email, groups or sessions), any other goes. One write, under the last-admin condition,
// deciding which by the identities it reads.
func (k *Kipitid[U]) DeleteUser(_ context.Context, id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.err("DeleteUser"); err != nil {
		return err
	}
	u, ok := k.users[id]
	if !ok {
		return accounts.ErrNotFound
	}
	if k.acct(&u).IsAdmin() && k.lastAdmin(id) {
		return accounts.ErrConflict
	}
	var kept []accounts.ExternalIdentity
	for _, i := range k.identities {
		if i.UserID == id {
			kept = append(kept, i)
		}
	}
	k.forget(id)
	if !slices.ContainsFunc(kept, func(i accounts.ExternalIdentity) bool { return !accounts.IsLeftIssuer(i.Issuer) }) {
		return nil
	}
	var person U
	p := k.acct(&person)
	p.ID, p.Name, p.Groups, p.CreatedAt = id, k.acct(&u).Name, []string{}, k.now()
	k.users[id] = person
	for _, i := range kept {
		k.identities[i.ID] = i
	}
	return nil
}

func (k *Kipitid[U]) OwedLinks(context.Context) ([]string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for id, u := range k.users {
		if k.acct(&u).LinkOwed {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, k.err("OwedLinks")
}

func (k *Kipitid[U]) SettleLink(_ context.Context, userID string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.err("SettleLink"); err != nil {
		return err
	}
	return k.update(userID, func(a *accounts.Account) { a.LinkOwed = false })
}

func (k *Kipitid[U]) Leave(_ context.Context, issuer, adminID string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.km.Lock()
	defer k.km.Unlock()
	if err := k.err("Leave"); err != nil {
		return err
	}
	u, ok := k.users[adminID]
	if !ok || k.acct(&u).Email == "" {
		return accounts.ErrNotFound
	}
	if k.acct(&u).BannedAt != nil || k.banned[adminID] {
		return accounts.ErrConflict
	}
	kept, now := accounts.LeftIssuer(issuer), k.now()
	here := false
	for _, i := range k.identities {
		here = here || i.Issuer == issuer || i.Issuer == kept
	}
	if !here {
		return accounts.ErrNotOnKipitid
	}
	for id, i := range k.identities {
		if i.Issuer != issuer {
			continue
		}
		u := k.users[i.UserID]
		if o, ok := k.identity(kept, i.Subject); ok && o.UserID != i.UserID && k.acct(&u).Email == "" {
			k.forget(i.UserID) // what the app keeps of the person moves onto the account
			continue
		}
		maps.DeleteFunc(k.identities, func(_ string, o accounts.ExternalIdentity) bool {
			return o.Issuer == kept && (o.UserID == i.UserID || o.Subject == i.Subject)
		})
		i.Issuer = kept
		k.identities[id] = i
		maps.DeleteFunc(k.sessions, func(_ string, s accounts.Session) bool { return s.UserID == i.UserID })
		k.dropAgents(func(a accounts.Agent) bool { return a.UserID == i.UserID })
		k.deleteResets(i.UserID)
		banned := k.banned[i.UserID]
		if err := k.update(i.UserID, func(a *accounts.Account) {
			a.LinkOwed = false
			if banned && a.BannedAt == nil {
				a.BannedAt, a.BanReason = &now, ""
			}
			if banned || k.byProvider[i.UserID] {
				a.Groups = slices.DeleteFunc(slices.Clone(a.Groups), func(g string) bool { return g == accounts.GroupAdmin })
			}
		}); err != nil {
			return err
		}
		delete(k.byProvider, i.UserID)
		delete(k.banned, i.UserID)
	}
	k.cursor, k.left = false, true
	return k.update(adminID, func(a *accounts.Account) {
		if !a.IsAdmin() {
			a.Groups = append(slices.Clone(a.Groups), accounts.GroupAdmin)
			slices.Sort(a.Groups)
		}
	})
}

func (k *Kipitid[U]) Left(context.Context) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.left, k.err("Left")
}

func (k *Kipitid[U]) Rejoin(_ context.Context, issuer string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.err("Rejoin"); err != nil {
		return err
	}
	for id, i := range k.identities {
		u := k.users[i.UserID]
		if i.Issuer != accounts.LeftIssuer(issuer) || k.acct(&u).PasswordHash != "" || k.hasPasskey(i.UserID) {
			continue
		}
		i.Issuer = issuer
		k.identities[id] = i
		if err := k.update(i.UserID, func(a *accounts.Account) { a.LinkOwed = a.Email != "" }); err != nil {
			return err
		}
	}
	k.left = false
	return nil
}
