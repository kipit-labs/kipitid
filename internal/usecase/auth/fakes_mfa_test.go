package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// fakeMFA is fakeRepos' second factors: passkeys by ID, the last TOTP step and the recovery code hashes by user.
type fakeMFA struct {
	passkeys map[string]domain.Passkey
	steps    map[string]int64
	recovery map[string]map[string]bool
}

// withMFA fills in u.MFA, as the store reads it.
func (f *fakeRepos) withMFA(u domain.User) domain.User {
	u.MFA = u.TOTPSecret != ""
	for _, p := range f.mfa.passkeys {
		u.MFA = u.MFA || p.UserID == u.ID
	}
	return u
}

func (f *fakeRepos) RemoveSecondFactors(_ context.Context, userID string) error {
	if err := f.err("RemoveSecondFactors"); err != nil {
		return err
	}
	for id, p := range f.mfa.passkeys {
		if p.UserID == userID {
			delete(f.mfa.passkeys, id)
		}
	}
	f.mfa.recovery[userID] = map[string]bool{}
	return f.update(userID, func(u *domain.User) { u.TOTPSecret = "" })
}

func (f *fakeRepos) SetTOTP(_ context.Context, userID, secret string, hashes []string) error {
	if err := f.err("SetTOTP"); err != nil {
		return err
	}
	f.mfa.steps[userID] = 0
	if secret != "" || !f.hasPasskey(userID) { // off, a passkey's codes stay
		f.mfa.recovery[userID] = map[string]bool{}
	}
	for _, h := range hashes {
		f.mfa.recovery[userID][h] = true
	}
	return f.update(userID, func(u *domain.User) { u.TOTPSecret = secret })
}

func (f *fakeRepos) UseTOTPStep(_ context.Context, userID string, step int64) error {
	if err := f.err("UseTOTPStep"); err != nil {
		return err
	}
	if f.mfa.steps[userID] >= step {
		return domain.ErrConflict
	}
	f.mfa.steps[userID] = step
	return nil
}

func (f *fakeRepos) UseRecoveryCode(_ context.Context, userID, hash string) error {
	if err := f.err("UseRecoveryCode"); err != nil {
		return err
	}
	if !f.mfa.recovery[userID][hash] {
		return domain.ErrNotFound
	}
	delete(f.mfa.recovery[userID], hash)
	return nil
}

func (f *fakeRepos) AddRecoveryCodes(_ context.Context, userID string, hashes []string) (bool, error) {
	if err := f.err("AddRecoveryCodes"); err != nil || len(f.mfa.recovery[userID]) > 0 {
		return false, err
	}
	f.mfa.recovery[userID] = map[string]bool{}
	for _, h := range hashes {
		f.mfa.recovery[userID][h] = true
	}
	return true, nil
}

func (f *fakeRepos) CountRecoveryCodes(_ context.Context, userID string) (int, error) {
	return len(f.mfa.recovery[userID]), f.err("CountRecoveryCodes")
}

func (f *fakeRepos) CreatePasskey(_ context.Context, p domain.Passkey) (domain.Passkey, error) {
	for _, o := range f.mfa.passkeys {
		if o.CredentialID == p.CredentialID {
			return domain.Passkey{}, domain.ErrConflict
		}
	}
	p.ID, p.CreatedAt = f.id(), f.now()
	f.mfa.passkeys[p.ID] = p
	return p, f.err("CreatePasskey")
}

func (f *fakeRepos) ListPasskeys(_ context.Context, userID string) ([]domain.Passkey, error) {
	var out []domain.Passkey
	for _, p := range f.mfa.passkeys {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b domain.Passkey) int { return strings.Compare(a.ID, b.ID) })
	return out, f.err("ListPasskeys")
}

func (f *fakeRepos) GetPasskeyByCredentialID(_ context.Context, credentialID string) (domain.Passkey, error) {
	for _, p := range f.mfa.passkeys {
		if p.CredentialID == credentialID {
			return p, nil
		}
	}
	return domain.Passkey{}, domain.ErrNotFound
}

func (f *fakeRepos) RenamePasskey(_ context.Context, userID, id, name string) error {
	p, ok := f.mfa.passkeys[id]
	if !ok || p.UserID != userID {
		return domain.ErrNotFound
	}
	p.Name = name
	f.mfa.passkeys[id] = p
	return nil
}

func (f *fakeRepos) DeletePasskey(_ context.Context, userID, id string) (domain.Passkey, error) {
	p, ok := f.mfa.passkeys[id]
	if !ok || p.UserID != userID {
		return domain.Passkey{}, domain.ErrNotFound
	}
	delete(f.mfa.passkeys, id)
	if !f.hasPasskey(userID) && f.users[userID].TOTPSecret == "" {
		delete(f.mfa.recovery, userID)
	}
	return p, nil
}

func (f *fakeRepos) PasskeyUsed(_ context.Context, id string, credential []byte, at time.Time) error {
	p := f.mfa.passkeys[id]
	p.Credential, p.LastUsedAt = credential, &at
	f.mfa.passkeys[id] = p
	return f.err("PasskeyUsed")
}

func (f *fakeRepos) SetSessionConfirmed(_ context.Context, tokenHash string, at time.Time) error {
	s, ok := f.sessions[tokenHash]
	if !ok {
		return domain.ErrNotFound
	}
	s.ConfirmedAt = &at
	f.sessions[tokenHash] = s
	return f.err("SetSessionConfirmed")
}

func (f *fakeRepos) SetSessionMFA(_ context.Context, tokenHash string, amr []string, at time.Time) error {
	s, ok := f.sessions[tokenHash]
	if !ok {
		return domain.ErrNotFound
	}
	s.AMR, s.MFAAt = amr, &at
	f.sessions[tokenHash] = s
	return f.err("SetSessionMFA")
}

// fakeWebAuthn plays both the library and the authenticator: options carry a challenge, which an answer must sign
// back ({"id", "user", "challenge"}); a passkey's record counts its uses.
type fakeWebAuthn struct {
	n int
	// fail makes Begin fail.
	fail bool
}

type fakeAnswer struct {
	ID        string `json:"id"`
	User      string `json:"user"`
	Challenge string `json:"challenge"`
	Synced    bool   `json:"synced,omitempty"`
	// Cloned is a signature counter gone back.
	Cloned bool `json:"cloned,omitempty"`
}

func (w *fakeWebAuthn) challenge() (json.RawMessage, []byte, error) {
	if w.fail {
		return nil, nil, errors.New("webauthn down")
	}
	w.n++
	c := strings.Repeat("c", w.n)
	return json.RawMessage(`{"challenge":"` + c + `"}`), []byte(c), nil
}

func (w *fakeWebAuthn) BeginRegistration(domain.User, []domain.Passkey) (json.RawMessage, []byte, error) {
	return w.challenge()
}

func (w *fakeWebAuthn) FinishRegistration(u domain.User, _ []domain.Passkey, state, response []byte) (domain.Passkey, error) {
	var a fakeAnswer
	if json.Unmarshal(response, &a) != nil || a.Challenge != string(state) {
		return domain.Passkey{}, errors.New("bad answer")
	}
	return domain.Passkey{UserID: u.ID, CredentialID: a.ID, Credential: []byte("0"), Synced: a.Synced}, nil
}

func (w *fakeWebAuthn) BeginLogin(string, []domain.Passkey) (json.RawMessage, []byte, error) {
	return w.challenge()
}

// FinishLogin finds the account before it checks the signature, as the library does.
func (w *fakeWebAuthn) FinishLogin(state, response []byte, find func(string, string) ([]domain.Passkey, error)) (domain.Passkey, error) {
	var a fakeAnswer
	if err := json.Unmarshal(response, &a); err != nil {
		return domain.Passkey{}, err
	}
	ps, err := find(a.ID, a.User)
	if err != nil {
		return domain.Passkey{}, err
	}
	if a.Challenge != string(state) {
		return domain.Passkey{}, errors.New("bad signature")
	}
	for _, p := range ps {
		if p.CredentialID == a.ID && a.Cloned {
			return p, domain.ErrPasskeyCloned
		}
		if p.CredentialID == a.ID {
			p.Credential = append(p.Credential, '+')
			return p, nil
		}
	}
	return domain.Passkey{}, errors.New("not the account's")
}

// answer is the authenticator's answer to options with passkey id of user.
func answer(options json.RawMessage, id, user string) []byte {
	var o struct{ Challenge string }
	_ = json.Unmarshal(options, &o)
	b, _ := json.Marshal(fakeAnswer{ID: id, User: user, Challenge: o.Challenge})
	return b
}

// fakeSecrets seals by prefixing "sealed:", and opens only what it sealed.
type fakeSecrets struct{}

func (fakeSecrets) Seal(plain []byte) ([]byte, error) {
	return append([]byte("sealed:"), plain...), nil
}

func (fakeSecrets) Open(sealed []byte) ([]byte, error) {
	plain, ok := bytes.CutPrefix(sealed, []byte("sealed:"))
	if !ok {
		return nil, errors.New("not sealed by this key")
	}
	return plain, nil
}
