package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

var _ domain.ExternalRepository = (*Store)(nil)

type providerRow struct {
	bun.BaseModel `bun:"table:external_providers,alias:provider"`

	ID           string `bun:"id,pk"`
	Name         string
	Issuer       string
	ClientID     string `bun:"client_id"`
	ClientSecret []byte
	Policy       domain.ExternalPolicy
	// Domains is space-separated.
	Domains   string
	SignInOff bool `bun:"sign_in_off"`
	CreatedAt time.Time
}

func (r providerRow) domain() domain.ExternalProvider {
	return domain.ExternalProvider{ID: r.ID, Name: r.Name, Issuer: r.Issuer, ClientID: r.ClientID, ClientSecret: r.ClientSecret,
		Policy: r.Policy, Domains: strings.Fields(r.Domains), SignInOff: r.SignInOff, CreatedAt: r.CreatedAt}
}

type identityRow struct {
	bun.BaseModel `bun:"table:external_identities,alias:identity"`

	ID         string `bun:"id,pk"`
	UserID     string
	Issuer     string
	Subject    string
	Email      string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

func (r identityRow) domain() domain.ExternalIdentity {
	return domain.ExternalIdentity{ID: r.ID, UserID: r.UserID, Issuer: r.Issuer, Subject: r.Subject, Email: r.Email,
		CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
}

func newIdentityRow(i domain.ExternalIdentity) identityRow {
	return identityRow{ID: ids.New(), UserID: i.UserID, Issuer: i.Issuer, Subject: i.Subject, Email: i.Email, CreatedAt: now()}
}

func (s *Store) CreateProvider(ctx context.Context, p domain.ExternalProvider) (domain.ExternalProvider, error) {
	row := providerRow{ID: ids.New(), Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, ClientSecret: p.ClientSecret,
		Policy: p.Policy, Domains: strings.Join(p.Domains, " "), CreatedAt: now()}
	if _, err := s.db.NewInsert().Model(&row).Exec(ctx); err != nil {
		return domain.ExternalProvider{}, mapErr(err)
	}
	return row.domain(), nil
}

func (s *Store) ListProviders(ctx context.Context) ([]domain.ExternalProvider, error) {
	var rows []providerRow
	err := s.db.NewSelect().Model(&rows).OrderExpr("lower(name), id").Scan(ctx)
	out := make([]domain.ExternalProvider, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

func (s *Store) GetProvider(ctx context.Context, id string) (domain.ExternalProvider, error) {
	var r providerRow
	err := s.db.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) SetProviderSignIn(ctx context.Context, id string, off bool) (domain.ExternalProvider, error) {
	var r providerRow
	res, err := s.db.NewUpdate().Model(&r).Set("sign_in_off = ?", off).Where("id = ?", id).Returning("*").Exec(ctx)
	return r.domain(), affected(res, err)
}

// signsIn holds when account %[1]s still has a way in besides identity %[2]s and provider %[3]s (SQL expressions): a
// password, a passkey, or an identity at another provider that exists.
const signsIn = `(EXISTS (SELECT 1 FROM users AS w WHERE w.id = %[1]s AND w.password_hash != '')
	OR EXISTS (SELECT 1 FROM passkeys AS k WHERE k.user_id = %[1]s)
	OR EXISTS (SELECT 1 FROM external_identities AS j JOIN external_providers AS q ON q.issuer = j.issuer
		WHERE j.user_id = %[1]s AND j.id != %[2]s AND q.id != %[3]s))`

// DeleteProvider refuses, in the statement itself, to leave an account of its issuer no way to sign in.
func (s *Store) DeleteProvider(ctx context.Context, id string) (domain.ExternalProvider, error) {
	var r providerRow
	res, err := s.db.NewDelete().Model(&r).Where("id = ?", id).
		Where("NOT EXISTS (SELECT 1 FROM external_identities AS i WHERE i.issuer = provider.issuer AND NOT " +
			fmt.Sprintf(signsIn, "i.user_id", "i.id", "provider.id") + ")").Returning("*").Exec(ctx)
	if err = affected(res, err); errors.Is(err, domain.ErrNotFound) {
		if _, gerr := s.GetProvider(ctx, id); gerr == nil {
			return domain.ExternalProvider{}, domain.ErrConflict
		}
	}
	return r.domain(), err
}

func (s *Store) LinkIdentity(ctx context.Context, i domain.ExternalIdentity) (domain.ExternalIdentity, error) {
	return insertIdentity(ctx, s.db, i)
}

// LinkFirstIdentity is LinkIdentity refusing, in the statement itself, an account with an identity at i's issuer.
func (s *Store) LinkFirstIdentity(ctx context.Context, i domain.ExternalIdentity) (domain.ExternalIdentity, error) {
	return s.linkFirst(ctx, s.db, i)
}

// LinkOwedIdentity is LinkFirstIdentity marking the account owing kipitid a link, in one transaction.
func (s *Store) LinkOwedIdentity(ctx context.Context, i domain.ExternalIdentity) (domain.ExternalIdentity, error) {
	var linked domain.ExternalIdentity
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) (err error) {
		if linked, err = s.linkFirst(ctx, tx, i); err != nil {
			return err
		}
		return affected(tx.NewUpdate().Model((*userRow)(nil)).Set("link_owed = 1").Where("id = ?", i.UserID).Exec(ctx))
	})
	return linked, err
}

func (s *Store) linkFirst(ctx context.Context, db bun.IDB, i domain.ExternalIdentity) (domain.ExternalIdentity, error) {
	r := newIdentityRow(i)
	res, err := db.ExecContext(ctx, `INSERT INTO external_identities (id, user_id, issuer, subject, email, created_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM external_providers WHERE issuer = ?)
		AND NOT EXISTS (SELECT 1 FROM external_identities WHERE user_id = ? AND issuer = ?)`,
		r.ID, r.UserID, r.Issuer, r.Subject, r.Email, r.CreatedAt, r.Issuer, r.UserID, r.Issuer)
	if err = affected(res, err); errors.Is(err, domain.ErrNotFound) {
		n, cerr := db.NewSelect().Model((*providerRow)(nil)).Where("issuer = ?", r.Issuer).Count(ctx)
		switch {
		case cerr != nil:
			return domain.ExternalIdentity{}, mapErr(cerr)
		case n == 0:
			return domain.ExternalIdentity{}, domain.ErrProviderGone
		}
		return domain.ExternalIdentity{}, domain.ErrConflict
	}
	return r.domain(), err
}

// insertIdentity stores i if a provider has its issuer, in the statement itself: a provider removed meanwhile is
// ErrProviderGone, not a dormant identity for an account that may have no other way in.
func insertIdentity(ctx context.Context, db bun.IDB, i domain.ExternalIdentity) (domain.ExternalIdentity, error) {
	r := newIdentityRow(i)
	res, err := db.ExecContext(ctx, `INSERT INTO external_identities (id, user_id, issuer, subject, email, created_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM external_providers WHERE issuer = ?)`,
		r.ID, r.UserID, r.Issuer, r.Subject, r.Email, r.CreatedAt, r.Issuer)
	if err = affected(res, err); errors.Is(err, domain.ErrNotFound) {
		return domain.ExternalIdentity{}, domain.ErrProviderGone
	}
	return r.domain(), err
}

func (s *Store) GetIdentity(ctx context.Context, issuer, subject string) (domain.ExternalIdentity, error) {
	var r identityRow
	err := s.db.NewSelect().Model(&r).Where("issuer = ? AND subject = ?", issuer, subject).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) ListIdentities(ctx context.Context, userID string) ([]domain.ExternalIdentity, error) {
	var rows []identityRow
	err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).Order("id").Scan(ctx)
	out := make([]domain.ExternalIdentity, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

func (s *Store) IdentityUsed(ctx context.Context, id, email string, at time.Time) error {
	return affected(s.db.NewUpdate().Model((*identityRow)(nil)).Set("email = ?, last_used_at = ?", email, ts(at)).
		Where("id = ?", id).Exec(ctx))
}

// UnlinkIdentity refuses, in the statement itself, to take the account's last way to sign in.
func (s *Store) UnlinkIdentity(ctx context.Context, userID, id string) (domain.ExternalIdentity, error) {
	var r identityRow
	res, err := s.db.NewDelete().Model(&r).Where("id = ? AND user_id = ?", id, userID).
		Where(fmt.Sprintf(signsIn, "identity.user_id", "identity.id", "''")).Returning("*").Exec(ctx)
	if err = affected(res, err); errors.Is(err, domain.ErrNotFound) {
		if n, cerr := s.db.NewSelect().Model((*identityRow)(nil)).Where("id = ? AND user_id = ?", id, userID).Count(ctx); cerr == nil && n > 0 {
			return domain.ExternalIdentity{}, domain.ErrConflict
		}
	}
	return r.domain(), err
}

func (s *Store) CreateExternalUser(ctx context.Context, u domain.User, i domain.ExternalIdentity) (domain.User, error) {
	var created domain.User
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) (err error) {
		u.PasswordHash, u.Groups = "", nil
		if created, err = createUser(ctx, tx, u); err != nil {
			return err
		}
		return linkIdentity(ctx, tx, created.ID, i)
	})
	return created, err
}

// linkIdentity links i to user id; tx is the caller's transaction, which an error rolls back.
func linkIdentity(ctx context.Context, tx bun.Tx, id string, i domain.ExternalIdentity) error {
	i.UserID = id
	_, err := insertIdentity(ctx, tx, i)
	return err
}
