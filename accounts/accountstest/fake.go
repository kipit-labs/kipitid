// Package accountstest holds the contract every accounts storage adapter passes (Run), an in-memory store (Fake) and
// fakes of the ports (Hasher, Mailer, Secrets, WebAuthn), to unit-test code built on accounts.
package accountstest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// ErrStorage is what a method named in Fake.Fail returns.
var ErrStorage = errors.New("storage down")

// Fake is an in-memory accounts.Repo, kept like the SQL stores: emails and usernames are unique, expired sessions,
// resets and sign-ups and used or expired invites are not found, the last admin stays. Safe for concurrent use.
type Fake[U any] struct {
	acct func(*U) *accounts.Account
	now  func() time.Time
	// Fail makes the named methods fail with ErrStorage. Set it before the calls it is for.
	Fail map[string]bool

	mu       sync.Mutex
	users    map[string]U
	sessions map[string]accounts.Session
	invites  map[string]accounts.Invite
	opened   map[string]bool // invites whose page showed their email
	resets   map[string]accounts.PasswordReset
	signups  map[string]accounts.SignUp // by token hash
	// usernames are the names taken, by whom, kept after a rename or a deletion.
	usernames map[string]string
	// byProvider are the admins holding the group through the home provider (SetProviderAdmin).
	byProvider map[string]bool
	audit      []accounts.AuditEvent
	filter     accounts.AuditFilter
	passkeys   map[string]accounts.Passkey
	steps      map[string]int64
	recovery   map[string]map[string]bool
	n          int

	providers  map[string]accounts.Provider
	identities map[string]accounts.ExternalIdentity
	racing     func()

	agents      map[string]accounts.Agent
	agentTokens map[string]accounts.AgentToken // by hash
}

// NewFake keeps users of type U, whose Account acct returns; now dates what it stores and what has expired.
func NewFake[U any](acct func(*U) *accounts.Account, now func() time.Time) *Fake[U] {
	return &Fake[U]{acct: acct, now: now, Fail: map[string]bool{}, users: map[string]U{},
		sessions: map[string]accounts.Session{}, invites: map[string]accounts.Invite{}, opened: map[string]bool{},
		resets: map[string]accounts.PasswordReset{}, signups: map[string]accounts.SignUp{}, usernames: map[string]string{}, byProvider: map[string]bool{},
		passkeys: map[string]accounts.Passkey{}, steps: map[string]int64{}, recovery: map[string]map[string]bool{},
		providers: map[string]accounts.Provider{}, identities: map[string]accounts.ExternalIdentity{},
		agents: map[string]accounts.Agent{}, agentTokens: map[string]accounts.AgentToken{}}
}

func (f *Fake[U]) id() string {
	f.n++
	return fmt.Sprintf("%04d", f.n)
}

func (f *Fake[U]) err(method string) error {
	if f.Fail[method] {
		return ErrStorage
	}
	return nil
}

// CountUsers counts the accounts with an email: not the people an app's sync made who never signed in.
func (f *Fake[U]) CountUsers(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, u := range f.users {
		if f.acct(&u).Email != "" {
			n++
		}
	}
	return n, f.err("CountUsers")
}

func (f *Fake[U]) CreateUser(_ context.Context, u U) (U, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.create(u)
}

func (f *Fake[U]) create(u U) (U, error) {
	var none U
	if err := f.err("CreateUser"); err != nil {
		return none, err
	}
	a := f.acct(&u)
	for _, o := range f.users {
		if a.Email != "" && f.acct(&o).Email == a.Email {
			return none, accounts.ErrConflict
		}
	}
	if a.ID == "" {
		a.ID = f.id()
	}
	a.CreatedAt, a.MFA, a.LastSignInAt = f.now(), false, nil
	if a.Username != "" {
		if err := f.claim(a.ID, a.Username); err != nil {
			return none, err
		}
	}
	a.Groups = append([]string{}, a.Groups...)
	slices.Sort(a.Groups)
	f.users[a.ID] = u
	return u, nil
}

// claim takes name for account id, as the store does: ErrUsernameTaken when another account ever had it.
func (f *Fake[U]) claim(id, name string) error {
	if o, ok := f.usernames[name]; ok && o != id {
		return accounts.ErrUsernameTaken
	}
	f.usernames[name] = id
	return nil
}

func (f *Fake[U]) GetUser(_ context.Context, id string) (U, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var none U
	if err := f.err("GetUser"); err != nil {
		return none, err
	}
	u, ok := f.users[id]
	if !ok {
		return none, accounts.ErrNotFound
	}
	return f.withMFA(u), nil
}

func (f *Fake[U]) GetUserByEmail(_ context.Context, email string) (U, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var none U
	if err := f.err("GetUserByEmail"); err != nil {
		return none, err
	}
	for _, u := range f.users {
		if f.acct(&u).Email == email {
			return f.withMFA(u), nil
		}
	}
	return none, accounts.ErrNotFound
}

// withMFA fills in Account.MFA, as the store reads it.
func (f *Fake[U]) withMFA(u U) U {
	a := f.acct(&u)
	a.MFA = a.TOTPSecret != "" || f.hasPasskey(a.ID)
	return u
}

// update changes the stored account id.
func (f *Fake[U]) update(id string, change func(*accounts.Account)) error {
	u, ok := f.users[id]
	if !ok {
		return accounts.ErrNotFound
	}
	change(f.acct(&u))
	f.users[id] = u
	return nil
}

func (f *Fake[U]) SetUsername(_ context.Context, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("SetUsername"); err != nil {
		return err
	}
	if _, ok := f.users[id]; !ok {
		return accounts.ErrNotFound
	}
	if err := f.claim(id, name); err != nil {
		return err
	}
	return f.update(id, func(a *accounts.Account) { a.Username = name })
}

func (f *Fake[U]) UpdatePassword(_ context.Context, id, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("UpdatePassword"); err != nil {
		return err
	}
	return f.update(id, func(a *accounts.Account) { a.PasswordHash = hash })
}

func (f *Fake[U]) SetEmail(_ context.Context, id, email string, verifiedAt *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("SetEmail"); err != nil {
		return err
	}
	for oid, o := range f.users {
		if oid != id && f.acct(&o).Email == email {
			return accounts.ErrConflict
		}
	}
	if err := f.update(id, func(a *accounts.Account) { a.Email, a.EmailVerifiedAt = email, verifiedAt }); err != nil {
		return err
	}
	f.deleteResets(id)
	return nil
}

func (f *Fake[U]) ListUsers(context.Context) ([]U, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []U{}
	for _, u := range f.users {
		u = f.withMFA(u)
		a := f.acct(&u)
		for _, e := range f.audit {
			if e.Email == a.Email && slices.Contains(accounts.SignInKinds, e.Kind) {
				at := e.At
				a.LastSignInAt = &at
			}
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b U) int {
		return strings.Compare(strings.ToLower(f.acct(&a).Name), strings.ToLower(f.acct(&b).Name))
	})
	return out, f.err("ListUsers")
}

// lastAdmin reports whether admin id keeps the last admin: the last of all, or the last of the app's own while id is
// one. The store refuses to leave none, or to put a banned account in a group.
func (f *Fake[U]) lastAdmin(id string) bool {
	all, own := 0, 0
	for oid, u := range f.users {
		if f.acct(&u).IsAdmin() {
			all++
			if !f.byProvider[oid] {
				own++
			}
		}
	}
	return all == 1 || !f.byProvider[id] && own == 1
}

func (f *Fake[U]) SetGroup(_ context.Context, id, group string, member bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("SetGroup"); err != nil {
		return err
	}
	u, ok := f.users[id]
	a := f.acct(&u)
	switch {
	case !ok:
		return accounts.ErrNotFound
	case member && a.BannedAt != nil, !member && group == accounts.GroupAdmin && a.IsAdmin() && f.lastAdmin(id):
		return accounts.ErrConflict
	}
	if group == accounts.GroupAdmin {
		delete(f.byProvider, id)
	}
	return f.update(id, func(a *accounts.Account) {
		a.Groups = slices.DeleteFunc(slices.Clone(a.Groups), func(g string) bool { return g == group })
		if member {
			a.Groups = append(a.Groups, group)
			slices.Sort(a.Groups)
		}
	})
}

func (f *Fake[U]) SetBan(_ context.Context, id string, at *time.Time, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("SetBan"); err != nil {
		return err
	}
	if u, ok := f.users[id]; ok && at != nil && f.acct(&u).IsAdmin() {
		return accounts.ErrConflict
	}
	return f.update(id, func(a *accounts.Account) { a.BannedAt, a.BanReason = at, reason })
}

func (f *Fake[U]) DeleteUser(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("DeleteUser"); err != nil {
		return err
	}
	u, ok := f.users[id]
	if !ok {
		return accounts.ErrNotFound
	}
	if f.acct(&u).IsAdmin() && f.lastAdmin(id) {
		return accounts.ErrConflict
	}
	f.forget(id)
	return nil
}

func (f *Fake[U]) forget(id string) {
	f.dropAgents(func(a accounts.Agent) bool { return a.UserID == id })
	delete(f.users, id)
	delete(f.byProvider, id)
	for h, s := range f.sessions {
		if s.UserID == id {
			delete(f.sessions, h)
		}
	}
	for h, r := range f.resets {
		if r.UserID == id {
			delete(f.resets, h)
		}
	}
	for k, i := range f.invites {
		if i.CreatedBy == id {
			delete(f.invites, k)
		}
	}
	for k, p := range f.passkeys {
		if p.UserID == id {
			delete(f.passkeys, k)
		}
	}
	delete(f.recovery, id)
	for k, i := range f.identities {
		if i.UserID == id {
			delete(f.identities, k)
		}
	}
}

// Put stores u as is, for a test to stage what the rules couldn't: an account banned behind their back.
func (f *Fake[U]) Put(u U) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[f.acct(&u).ID] = u
}

// Forget removes account id with what is its, whatever the rules say: an account gone behind the rules' back.
func (f *Fake[U]) Forget(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forget(id)
}

func (f *Fake[U]) Record(_ context.Context, e accounts.AuditEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("Record"); err != nil {
		return err
	}
	e.ID = f.id()
	f.audit = append(f.audit, e)
	return nil
}

// ListAudit keeps the filter for Filter, and matches its kinds, email and actor only.
func (f *Fake[U]) ListAudit(_ context.Context, filter accounts.AuditFilter, before string, limit int) ([]accounts.AuditEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filter = filter
	if err := f.err("ListAudit"); err != nil {
		return nil, err
	}
	out := []accounts.AuditEvent{}
	for i := len(f.audit) - 1; i >= 0 && len(out) < limit; i-- {
		e := f.audit[i]
		if (before == "" || e.ID < before) && (len(filter.Kinds) == 0 || slices.Contains(filter.Kinds, e.Kind)) &&
			(filter.Email == "" || strings.EqualFold(e.Email, filter.Email)) && (filter.Actor == "" || strings.EqualFold(e.Actor, filter.Actor)) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *Fake[U]) Failures(_ context.Context, kind accounts.AuditKind, email, net string, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.audit {
		switch {
		case e.Email != email:
		case e.Kind == accounts.AuditSignIn || kind != accounts.AuditMFAFailed && (e.Kind == accounts.AuditPasswordReset || e.Kind == accounts.AuditPasswordChanged):
			n = 0
		case e.Kind == kind && e.At.After(since) && (net == "" || e.Net == net):
			n++
		}
	}
	return n, f.err("Failures")
}

func (f *Fake[U]) PruneAudit(_ context.Context, before time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("PruneAudit"); err != nil {
		return err
	}
	here, last := map[string]bool{}, map[string]int{}
	for _, u := range f.users {
		here[f.acct(&u).Email] = true
	}
	for i, e := range f.audit {
		if slices.Contains(accounts.SignInKinds, e.Kind) {
			last[e.Email] = i
		}
	}
	keep := []accounts.AuditEvent{}
	for i, e := range f.audit {
		if j, ok := last[e.Email]; !e.At.Before(before) || ok && j == i && here[e.Email] {
			keep = append(keep, e)
		}
	}
	f.audit = keep
	return nil
}

// Events are the audit events recorded, oldest first.
func (f *Fake[U]) Events() []accounts.AuditEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.audit)
}

// Kinds are the kinds of Events.
func (f *Fake[U]) Kinds() []accounts.AuditKind {
	var out []accounts.AuditKind
	for _, e := range f.Events() {
		out = append(out, e.Kind)
	}
	return out
}

// Filter is the last filter ListAudit was asked for.
func (f *Fake[U]) Filter() accounts.AuditFilter {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.filter
}
