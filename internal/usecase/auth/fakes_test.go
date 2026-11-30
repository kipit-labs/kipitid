package auth

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// fakeRepos keeps everything in memory, like the SQLite store: emails are unique, expired sessions, resets and
// used or expired invites are not found. now is the service's clock.
type fakeRepos struct {
	now      func() time.Time
	users    map[string]domain.User
	sessions map[string]domain.Session
	invites  map[string]domain.Invite
	opened   map[string]bool // invites whose page showed their email
	resets   map[string]domain.PasswordReset
	signups  map[string]domain.SignUp // by token hash
	audit    []domain.AuditEvent
	// filter is the last one ListAudit was asked for.
	filter domain.AuditFilter
	mfa    fakeMFA
	ext    fakeExternal
	n      int
	// fail makes the named method fail, to test storage errors.
	fail map[string]bool
}

var errStorage = errors.New("storage down")

func newFakeRepos(now func() time.Time) *fakeRepos {
	return &fakeRepos{now: now, users: map[string]domain.User{}, sessions: map[string]domain.Session{},
		invites: map[string]domain.Invite{}, opened: map[string]bool{}, resets: map[string]domain.PasswordReset{}, signups: map[string]domain.SignUp{}, fail: map[string]bool{},
		mfa: fakeMFA{passkeys: map[string]domain.Passkey{}, steps: map[string]int64{}, recovery: map[string]map[string]bool{}},
		ext: fakeExternal{providers: map[string]domain.ExternalProvider{}, identities: map[string]domain.ExternalIdentity{},
			requests: map[string]domain.AuthRequest{}}}
}

func (f *fakeRepos) id() string {
	f.n++
	return fmt.Sprintf("%04d", f.n)
}

func (f *fakeRepos) err(method string) error {
	if f.fail[method] {
		return errStorage
	}
	return nil
}

func (f *fakeRepos) CountUsers(context.Context) (int, error) {
	return len(f.users), f.err("CountUsers")
}

func (f *fakeRepos) CreateUser(_ context.Context, u domain.User) (domain.User, error) {
	if err := f.err("CreateUser"); err != nil {
		return domain.User{}, err
	}
	for _, o := range f.users {
		if o.Email == u.Email {
			return domain.User{}, domain.ErrConflict
		}
	}
	u.ID, u.CreatedAt = f.id(), f.now()
	if u.Unit == "" {
		u.Unit = domain.UnitKg
	}
	if u.Visibility == "" {
		u.Visibility = "friends"
	}
	if u.Groups == nil {
		u.Groups = []string{}
	}
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeRepos) GetUser(_ context.Context, id string) (domain.User, error) {
	if err := f.err("GetUser"); err != nil {
		return domain.User{}, err
	}
	u, ok := f.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return f.withMFA(u), nil
}

func (f *fakeRepos) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	if err := f.err("GetUserByEmail"); err != nil {
		return domain.User{}, err
	}
	for _, u := range f.users {
		if u.Email == email {
			return f.withMFA(u), nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (f *fakeRepos) update(id string, change func(*domain.User)) error {
	u, ok := f.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	change(&u)
	f.users[id] = u
	return nil
}

func (f *fakeRepos) UpdateProfile(_ context.Context, u domain.User) error {
	return f.update(u.ID, func(o *domain.User) {
		o.Name, o.Language, o.Unit, o.Visibility = u.Name, u.Language, u.Unit, u.Visibility
	})
}

func (f *fakeRepos) UpdatePassword(_ context.Context, id, hash string) error {
	return f.update(id, func(o *domain.User) { o.PasswordHash = hash })
}

func (f *fakeRepos) ListUsers(context.Context) ([]domain.User, error) {
	out := slices.Collect(maps.Values(f.users))
	for i, u := range out {
		out[i] = f.withMFA(u)
	}
	slices.SortFunc(out, func(a, b domain.User) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, f.err("ListUsers")
}

// admins counts the admins; the store refuses to leave none, or to make a banned account a member.
func (f *fakeRepos) admins() int {
	n := 0
	for _, u := range f.users {
		if u.IsAdmin() {
			n++
		}
	}
	return n
}

func (f *fakeRepos) SetGroup(_ context.Context, id, group string, member bool) error {
	u, ok := f.users[id]
	switch {
	case !ok:
		return domain.ErrNotFound
	case member && u.BannedAt != nil, !member && group == domain.GroupAdmin && u.IsAdmin() && f.admins() == 1:
		return domain.ErrConflict
	}
	return f.update(id, func(o *domain.User) {
		o.Groups = slices.DeleteFunc(slices.Clone(o.Groups), func(g string) bool { return g == group })
		if member {
			o.Groups = append(o.Groups, group)
			slices.Sort(o.Groups)
		}
	})
}

func (f *fakeRepos) SetBan(_ context.Context, id string, at *time.Time, reason string) error {
	if at != nil && f.users[id].IsAdmin() {
		return domain.ErrConflict
	}
	return f.update(id, func(o *domain.User) { o.BannedAt, o.BanReason = at, reason })
}

func (f *fakeRepos) DeleteUser(_ context.Context, id string) error {
	if err := f.err("DeleteUser"); err != nil {
		return err
	}
	u, ok := f.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	if u.IsAdmin() && f.admins() == 1 {
		return domain.ErrConflict
	}
	delete(f.users, id)
	for h, s := range f.sessions {
		if s.UserID == id {
			delete(f.sessions, h)
		}
	}
	return nil
}

func (f *fakeRepos) CreateSession(_ context.Context, s domain.Session) error {
	f.sessions[s.TokenHash] = s
	return f.err("CreateSession")
}

func (f *fakeRepos) GetSession(_ context.Context, tokenHash string) (domain.Session, error) {
	if err := f.err("GetSession"); err != nil {
		return domain.Session{}, err
	}
	s, ok := f.sessions[tokenHash]
	if !ok || !s.ExpiresAt.After(f.now()) {
		return domain.Session{}, domain.ErrNotFound
	}
	return s, nil
}

func (f *fakeRepos) TouchSession(_ context.Context, tokenHash string, at time.Time, ip string) error {
	s := f.sessions[tokenHash]
	s.LastUsedAt, s.IP = at, ip
	f.sessions[tokenHash] = s
	return f.err("TouchSession")
}

func (f *fakeRepos) ListSessions(_ context.Context, userID string) ([]domain.Session, error) {
	var out []domain.Session
	for _, s := range f.sessions {
		if s.UserID == userID && s.ExpiresAt.After(f.now()) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b domain.Session) int { return b.LastUsedAt.Compare(a.LastUsedAt) })
	return out, f.err("ListSessions")
}

func (f *fakeRepos) DeleteSession(_ context.Context, tokenHash string) error {
	delete(f.sessions, tokenHash)
	return nil
}

func (f *fakeRepos) ExpireSession(ctx context.Context, tokenHash string) error {
	return f.DeleteSession(ctx, tokenHash)
}

func (f *fakeRepos) DeleteSessionByID(_ context.Context, userID, id string) error {
	for h, s := range f.sessions {
		if s.UserID == userID && s.ID == id {
			delete(f.sessions, h)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (f *fakeRepos) DeleteUserSessions(_ context.Context, userID, keep string) error {
	for h, s := range f.sessions {
		if s.UserID == userID && h != keep {
			delete(f.sessions, h)
		}
	}
	return f.err("DeleteUserSessions")
}

func (f *fakeRepos) DeleteExpiredSessions(context.Context) error {
	for h, s := range f.sessions {
		if !s.ExpiresAt.After(f.now()) {
			delete(f.sessions, h)
		}
	}
	return nil
}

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
	return nil
}

func (f *fakeRepos) Record(_ context.Context, e domain.AuditEvent) error {
	if err := f.err("Record"); err != nil {
		return err
	}
	e.ID = f.id()
	f.audit = append(f.audit, e)
	return nil
}

// ListAudit keeps filter for the test to check, and leaves its matching to the SQLite store's tests.
func (f *fakeRepos) ListAudit(_ context.Context, filter domain.AuditFilter, before string, limit int) ([]domain.AuditEvent, error) {
	f.filter = filter
	if err := f.err("ListAudit"); err != nil {
		return nil, err
	}
	var out []domain.AuditEvent
	for _, e := range slices.Backward(f.audit) {
		if (before == "" || e.ID < before) && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeRepos) Failures(_ context.Context, kind domain.AuditKind, email, net string, since time.Time) (int, error) {
	n := 0
	for _, e := range f.audit {
		switch {
		case e.Email != email:
		case e.Kind == domain.AuditSignIn || kind != domain.AuditMFAFailed && (e.Kind == domain.AuditPasswordReset || e.Kind == domain.AuditPasswordChanged):
			n = 0
		case e.Kind == kind && e.At.After(since) && (net == "" || e.Net == net):
			n++
		}
	}
	return n, f.err("Failures")
}

// kinds lists the audit kinds recorded, oldest first.
func (f *fakeRepos) kinds() []domain.AuditKind {
	out := make([]domain.AuditKind, len(f.audit))
	for i, e := range f.audit {
		out[i] = e.Kind
	}
	return out
}

// fakeHasher "hashes" by prefixing: fast, and enough to tell passwords apart.
type fakeHasher struct{}

func (fakeHasher) Hash(password string) (string, error) { return "hashed:" + password, nil }

func (fakeHasher) Compare(hash, password string) error {
	if hash != "hashed:"+password {
		return errors.New("wrong password")
	}
	return nil
}

type sentMail struct{ to, subject, body string }

// fakeMailer records the emails; failing makes Send fail, block makes it wait until closed.
type fakeMailer struct {
	sent    []sentMail
	failing bool
	block   chan struct{}
}

func (m *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	if m.block != nil {
		<-m.block
	}
	if m.failing {
		return errors.New("smtp down")
	}
	m.sent = append(m.sent, sentMail{to, subject, body})
	return nil
}

// clock is a settable time for the service.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                   { return &clock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)} }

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
