package accountstest

import (
	"context"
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
}

// NewKipitid is f's kipitid world.
func NewKipitid[U any](f *Fake[U]) *Kipitid[U] {
	return &Kipitid[U]{Fake: f, revoked: map[string]time.Time{}, banned: map[string]bool{}}
}

var _ accounts.Kipitid[struct{ accounts.Account }] = (*Kipitid[struct{ accounts.Account }])(nil)

// Sync makes the person kipitid's sync brings who never signed in: an account with no email, linked to (issuer,
// subject).
func (k *Kipitid[U]) Sync(issuer, subject, name string) U {
	k.mu.Lock()
	defer k.mu.Unlock()
	var u U
	k.acct(&u).Name = name
	created, err := k.createLinked(u, accounts.ExternalIdentity{Issuer: issuer, Subject: subject}, func() {})
	if err != nil {
		panic(err)
	}
	return created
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
	if len(kept) == 0 {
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
