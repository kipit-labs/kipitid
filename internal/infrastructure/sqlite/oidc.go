package sqlite

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	_ domain.AuthRequestRepository = (*Store)(nil)
	_ domain.SigningKeyRepository  = (*Store)(nil)
)

type authRequestRow struct {
	bun.BaseModel `bun:"table:oidc_auth_requests,alias:ar"`

	ID            string `bun:"id,pk"`
	ClientID      string
	RedirectURI   string `bun:"redirect_uri"`
	State         string
	Nonce         string
	Scopes        string
	CodeChallenge string
	BrowserHash   string
	PromptNone    bool
	PromptConsent bool
	MaxAge        *int64    `bun:"max_age"`
	UserID        string    `bun:"user_id,nullzero"`
	AuthTime      time.Time `bun:"auth_time,nullzero"`
	AMR           string    `bun:"amr"`
	SessionID     string
	CodeHash      string    `bun:"code_hash,nullzero"`
	CodeAt        time.Time `bun:"code_at,nullzero"`
	CreatedAt     time.Time
}

func (r authRequestRow) domain() domain.AuthRequest {
	var maxAge *time.Duration
	if r.MaxAge != nil {
		d := time.Duration(*r.MaxAge) * time.Second
		maxAge = &d
	}
	return domain.AuthRequest{PromptNone: r.PromptNone, PromptConsent: r.PromptConsent, MaxAge: maxAge, ID: r.ID, ClientID: r.ClientID, RedirectURI: r.RedirectURI, State: r.State, Nonce: r.Nonce,
		Scopes: strings.Fields(r.Scopes), CodeChallenge: r.CodeChallenge, BrowserHash: r.BrowserHash, UserID: r.UserID, AuthTime: r.AuthTime,
		AMR: strings.Fields(r.AMR), SessionID: r.SessionID, CodeHash: r.CodeHash, CodeAt: r.CodeAt, CreatedAt: r.CreatedAt}
}

func (s *Store) CreateAuthRequest(ctx context.Context, r domain.AuthRequest) error {
	var maxAge *int64
	if r.MaxAge != nil {
		sec := int64(r.MaxAge.Seconds())
		maxAge = &sec
	}
	row := authRequestRow{PromptNone: r.PromptNone, PromptConsent: r.PromptConsent, MaxAge: maxAge, ID: r.ID, ClientID: r.ClientID, RedirectURI: r.RedirectURI, State: r.State, Nonce: r.Nonce,
		Scopes: strings.Join(r.Scopes, " "), CodeChallenge: r.CodeChallenge, BrowserHash: r.BrowserHash, CreatedAt: ts(r.CreatedAt)}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	return mapErr(err)
}

func (s *Store) GetAuthRequest(ctx context.Context, id string) (domain.AuthRequest, error) {
	var r authRequestRow
	err := s.db.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) CompleteAuthRequest(ctx context.Context, id, userID, sessionID string, at time.Time, amr []string) error {
	return affected(s.db.NewUpdate().Model((*authRequestRow)(nil)).
		Set("user_id = ?, session_id = ?, auth_time = ?, amr = ?", userID, sessionID, ts(at), strings.Join(amr, " ")).
		Where("id = ? AND user_id IS NULL", id).Exec(ctx))
}

func (s *Store) SaveAuthCode(ctx context.Context, id, codeHash string, at time.Time) error {
	return affected(s.db.NewUpdate().Model((*authRequestRow)(nil)).Set("code_hash = ?, code_at = ?", codeHash, ts(at)).
		Where("id = ? AND user_id IS NOT NULL AND code_hash IS NULL", id).Exec(ctx))
}

func (s *Store) ConsumeAuthCode(ctx context.Context, codeHash string) (domain.AuthRequest, error) {
	var r authRequestRow
	// One statement: two exchanges of the same code can't both find it.
	err := s.db.NewDelete().Model(&r).Where("code_hash = ?", codeHash).Returning("*").Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) DeleteAuthRequest(ctx context.Context, id string) error {
	_, err := s.db.NewDelete().Model((*authRequestRow)(nil)).Where("id = ?", id).Exec(ctx)
	return mapErr(err)
}

func (s *Store) CountAuthRequests(ctx context.Context) (int, error) {
	n, err := s.db.NewSelect().Model((*authRequestRow)(nil)).Count(ctx)
	return n, mapErr(err)
}

func (s *Store) DeleteAuthRequestsBefore(ctx context.Context, t time.Time) error {
	_, err := s.db.NewDelete().Model((*authRequestRow)(nil)).Where("created_at < ?", ts(t)).Exec(ctx)
	return mapErr(err)
}

type signingKeyRow struct {
	bun.BaseModel `bun:"table:oidc_signing_keys,alias:sk"`

	ID         string `bun:"id,pk"`
	Algorithm  string
	PublicKey  []byte
	PrivateKey []byte
	CreatedAt  time.Time
}

func (s *Store) CreateSigningKey(ctx context.Context, k domain.SigningKey) error {
	row := signingKeyRow{ID: k.ID, Algorithm: k.Algorithm, PublicKey: k.PublicKey, PrivateKey: k.PrivateKey, CreatedAt: ts(k.CreatedAt)}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	return mapErr(err)
}

func (s *Store) ListSigningKeys(ctx context.Context) ([]domain.SigningKey, error) {
	var rows []signingKeyRow
	err := s.db.NewSelect().Model(&rows).Order("created_at DESC", "id DESC").Scan(ctx)
	out := make([]domain.SigningKey, len(rows))
	for i, r := range rows {
		out[i] = domain.SigningKey{ID: r.ID, Algorithm: r.Algorithm, PublicKey: r.PublicKey, PrivateKey: r.PrivateKey, CreatedAt: r.CreatedAt}
	}
	return out, mapErr(err)
}
