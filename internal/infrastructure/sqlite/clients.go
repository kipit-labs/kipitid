package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.ClientRepository = (*Store)(nil)

type clientRow struct {
	bun.BaseModel `bun:"table:oidc_clients,alias:c"`

	ID                     string `bun:"id,pk"`
	Name                   string
	RedirectURIs           []string `bun:"redirect_uris,type:text"`
	PostLogoutRedirectURIs []string `bun:"post_logout_redirect_uris,type:text"`
	SecretHashes           []string `bun:"secret_hashes,type:text"`
	SkipConsent            bool
	MFA                    bool     `bun:"mfa"`
	Groups                 []string `bun:"groups,type:text"`
	Restricted             bool
	AllowedGroups          []string `bun:"allowed_groups,type:text"`
	Public                 bool
	Profile                string
	Poke                   string
	Provisioned            bool
	CreatedAt              time.Time
}

func clientRowOf(c domain.OIDCClient) clientRow {
	return clientRow{ID: c.ID, Name: c.Name, RedirectURIs: list(c.RedirectURIs), PostLogoutRedirectURIs: list(c.PostLogoutRedirectURIs),
		SecretHashes: list(c.SecretHashes), SkipConsent: c.SkipConsent, MFA: c.MFA, Groups: list(c.Groups), Restricted: c.Restricted, AllowedGroups: list(c.AllowedGroups),
		Public: c.Public, Profile: c.Profile, Poke: c.Poke, Provisioned: c.Provisioned, CreatedAt: ts(c.CreatedAt)}
}

// list stores nil as [] rather than null.
func list(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func (r clientRow) domain() domain.OIDCClient {
	return domain.OIDCClient{ID: r.ID, Profile: r.Profile, Poke: r.Poke, Name: r.Name, RedirectURIs: r.RedirectURIs, PostLogoutRedirectURIs: r.PostLogoutRedirectURIs,
		SecretHashes: r.SecretHashes, SkipConsent: r.SkipConsent, MFA: r.MFA, Groups: r.Groups, Restricted: r.Restricted, AllowedGroups: r.AllowedGroups, Public: r.Public,
		Provisioned: r.Provisioned, CreatedAt: r.CreatedAt}
}

func (s *Store) ListClients(ctx context.Context) ([]domain.OIDCClient, error) {
	var rows []clientRow
	err := s.db.NewSelect().Model(&rows).Order("id").Scan(ctx)
	out := make([]domain.OIDCClient, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

func (s *Store) GetClient(ctx context.Context, id string) (domain.OIDCClient, error) {
	var r clientRow
	err := s.db.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) CreateClient(ctx context.Context, c domain.OIDCClient) error {
	row := clientRowOf(c)
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	return mapErr(err)
}

func (s *Store) UpdateClient(ctx context.Context, c domain.OIDCClient) error {
	row := clientRowOf(c)
	return affected(s.db.NewUpdate().Model(&row).ExcludeColumn("id", "created_at").WherePK().Exec(ctx))
}

func (s *Store) DeleteClient(ctx context.Context, id string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, model := range []any{(*grantRow)(nil), (*authRequestRow)(nil), (*refreshRow)(nil)} {
			if _, err := tx.NewDelete().Model(model).Where("client_id = ?", id).Exec(ctx); err != nil {
				return mapErr(err)
			}
		}
		if _, err := tx.NewDelete().Table("client_themes").Where("client_id = ?", id).Exec(ctx); err != nil {
			return mapErr(err)
		}
		return affected(tx.NewDelete().Model((*clientRow)(nil)).Where("id = ?", id).Exec(ctx))
	})
}

func (s *Store) ListThemed(ctx context.Context) ([]string, error) {
	var ids []string
	err := s.db.NewSelect().Table("client_themes").Column("client_id").Order("client_id").Scan(ctx, &ids)
	return ids, mapErr(err)
}

func (s *Store) SetThemed(ctx context.Context, id string, on bool) error {
	q := "DELETE FROM client_themes WHERE client_id = ?"
	if on {
		q = "INSERT INTO client_themes (client_id) VALUES (?) ON CONFLICT DO NOTHING"
	}
	_, err := s.db.NewRaw(q, id).Exec(ctx)
	return mapErr(err)
}
