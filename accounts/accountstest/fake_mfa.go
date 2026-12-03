package accountstest

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The fake's second factors: passkeys by ID, the last TOTP step and the recovery code hashes by account.

func (f *Fake[U]) hasPasskey(userID string) bool {
	for _, p := range f.passkeys {
		if p.UserID == userID {
			return true
		}
	}
	return false
}

func (f *Fake[U]) RemoveSecondFactors(_ context.Context, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("RemoveSecondFactors"); err != nil {
		return err
	}
	for id, p := range f.passkeys {
		if p.UserID == userID {
			delete(f.passkeys, id)
		}
	}
	delete(f.recovery, userID)
	return f.update(userID, func(a *accounts.Account) { a.TOTPSecret = "" })
}

func (f *Fake[U]) SetTOTP(_ context.Context, userID, secret string, hashes []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("SetTOTP"); err != nil {
		return err
	}
	f.steps[userID] = 0
	if secret != "" || !f.hasPasskey(userID) { // off, a passkey's codes stay
		f.recovery[userID] = map[string]bool{}
	}
	for _, h := range hashes {
		f.recovery[userID][h] = true
	}
	return f.update(userID, func(a *accounts.Account) { a.TOTPSecret = secret })
}

func (f *Fake[U]) UseTOTPStep(_ context.Context, userID string, step int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("UseTOTPStep"); err != nil {
		return err
	}
	if f.steps[userID] >= step {
		return accounts.ErrConflict
	}
	f.steps[userID] = step
	return nil
}

func (f *Fake[U]) UseRecoveryCode(_ context.Context, userID, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("UseRecoveryCode"); err != nil {
		return err
	}
	if !f.recovery[userID][hash] {
		return accounts.ErrNotFound
	}
	delete(f.recovery[userID], hash)
	return nil
}

func (f *Fake[U]) AddRecoveryCodes(_ context.Context, userID string, hashes []string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("AddRecoveryCodes"); err != nil || len(f.recovery[userID]) > 0 {
		return false, err
	}
	f.recovery[userID] = map[string]bool{}
	for _, h := range hashes {
		f.recovery[userID][h] = true
	}
	return true, nil
}

func (f *Fake[U]) CountRecoveryCodes(_ context.Context, userID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.recovery[userID]), f.err("CountRecoveryCodes")
}

// UseUpRecoveryCodes deletes the account's recovery codes, as if each was used.
func (f *Fake[U]) UseUpRecoveryCodes(userID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.recovery, userID)
}

func (f *Fake[U]) CreatePasskey(_ context.Context, p accounts.Passkey) (accounts.Passkey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("CreatePasskey"); err != nil {
		return accounts.Passkey{}, err
	}
	for _, o := range f.passkeys {
		if o.CredentialID == p.CredentialID {
			return accounts.Passkey{}, accounts.ErrConflict
		}
	}
	p.ID, p.CreatedAt = f.id(), f.now()
	f.passkeys[p.ID] = p
	return p, nil
}

func (f *Fake[U]) ListPasskeys(_ context.Context, userID string) ([]accounts.Passkey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []accounts.Passkey
	for _, p := range f.passkeys {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b accounts.Passkey) int { return strings.Compare(a.ID, b.ID) })
	return out, f.err("ListPasskeys")
}

func (f *Fake[U]) GetPasskeyByCredentialID(_ context.Context, credentialID string) (accounts.Passkey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetPasskeyByCredentialID"); err != nil {
		return accounts.Passkey{}, err
	}
	for _, p := range f.passkeys {
		if p.CredentialID == credentialID {
			return p, nil
		}
	}
	return accounts.Passkey{}, accounts.ErrNotFound
}

func (f *Fake[U]) RenamePasskey(_ context.Context, userID, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.passkeys[id]
	if !ok || p.UserID != userID {
		return accounts.ErrNotFound
	}
	p.Name = name
	f.passkeys[id] = p
	return f.err("RenamePasskey")
}

func (f *Fake[U]) DeletePasskey(_ context.Context, userID, id string) (accounts.Passkey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("DeletePasskey"); err != nil {
		return accounts.Passkey{}, err
	}
	p, ok := f.passkeys[id]
	if !ok || p.UserID != userID {
		return accounts.Passkey{}, accounts.ErrNotFound
	}
	delete(f.passkeys, id)
	if u := f.users[userID]; !f.hasPasskey(userID) && f.acct(&u).TOTPSecret == "" {
		delete(f.recovery, userID)
	}
	return p, nil
}

func (f *Fake[U]) PasskeyUsed(_ context.Context, id string, credential []byte, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.passkeys[id]
	p.Credential, p.LastUsedAt = credential, &at
	f.passkeys[id] = p
	return f.err("PasskeyUsed")
}
