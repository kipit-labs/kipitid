package accountstest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// Hasher "hashes" by prefixing: fast, and enough to tell passwords apart.
type Hasher struct{}

func (Hasher) Hash(password string) (string, error) { return "hashed:" + password, nil }

func (Hasher) Compare(hash, password string) error {
	if hash != "hashed:"+password {
		return errors.New("wrong password")
	}
	return nil
}

// Mail is an email Mailer sent.
type Mail struct{ To, Subject, Body string }

// Mailer records the emails in Sent (read it after Service.Wait); Failing makes Send fail, Block makes it wait until
// closed.
type Mailer struct {
	mu      sync.Mutex
	Sent    []Mail
	Failing bool
	Block   chan struct{}
}

func (m *Mailer) Send(_ context.Context, to, subject, body string) error {
	if m.Block != nil {
		<-m.Block
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Failing {
		return errors.New("smtp down")
	}
	m.Sent = append(m.Sent, Mail{to, subject, body})
	return nil
}

// Secrets seals by prefixing "sealed:", and opens only what it sealed.
type Secrets struct{}

func (Secrets) Seal(plain []byte) ([]byte, error) {
	return append([]byte("sealed:"), plain...), nil
}

func (Secrets) Open(sealed []byte) ([]byte, error) {
	plain, ok := bytes.CutPrefix(sealed, []byte("sealed:"))
	if !ok {
		return nil, errors.New("not sealed by this key")
	}
	return plain, nil
}

// Clock is a time the test moves by hand.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

func NewClock() *Clock { return &Clock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)} }

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// WebAuthn plays both the library and the authenticator: options carry a challenge, which an answer (Answer) must
// sign back; a passkey's record counts its uses. Fail makes Begin fail.
type WebAuthn struct {
	mu   sync.Mutex
	n    int
	Fail bool
}

// answer is what the fake authenticator answers: the passkey ID, its account and the challenge it signs. Synced is a
// key that syncs; Cloned a signature counter gone back.
type answer struct {
	ID        string `json:"id"`
	User      string `json:"user"`
	Challenge string `json:"challenge"`
	Synced    bool   `json:"synced,omitempty"`
	Cloned    bool   `json:"cloned,omitempty"`
}

func (w *WebAuthn) challenge() (json.RawMessage, []byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Fail {
		return nil, nil, errors.New("webauthn down")
	}
	w.n++
	c := strings.Repeat("c", w.n)
	return json.RawMessage(`{"challenge":"` + c + `"}`), []byte(c), nil
}

func (w *WebAuthn) BeginRegistration(accounts.Account, []accounts.Passkey) (json.RawMessage, []byte, error) {
	return w.challenge()
}

func (w *WebAuthn) FinishRegistration(a accounts.Account, _ []accounts.Passkey, state, response []byte) (accounts.Passkey, error) {
	var r answer
	if json.Unmarshal(response, &r) != nil || r.Challenge != string(state) {
		return accounts.Passkey{}, errors.New("bad answer")
	}
	return accounts.Passkey{UserID: a.ID, CredentialID: r.ID, Credential: []byte("0"), Synced: r.Synced}, nil
}

func (w *WebAuthn) BeginLogin(string, []accounts.Passkey) (json.RawMessage, []byte, error) {
	return w.challenge()
}

// FinishLogin finds the account before it checks the signature, as the library does.
func (w *WebAuthn) FinishLogin(state, response []byte, find func(string, string) ([]accounts.Passkey, error)) (accounts.Passkey, error) {
	var r answer
	if err := json.Unmarshal(response, &r); err != nil {
		return accounts.Passkey{}, err
	}
	ps, err := find(r.ID, r.User)
	if err != nil {
		return accounts.Passkey{}, err
	}
	if r.Challenge != string(state) {
		return accounts.Passkey{}, errors.New("bad signature")
	}
	for _, p := range ps {
		if p.CredentialID == r.ID && r.Cloned {
			return p, accounts.ErrPasskeyCloned
		}
		if p.CredentialID == r.ID {
			p.Credential = append(p.Credential, '+')
			return p, nil
		}
	}
	return accounts.Passkey{}, errors.New("not the account's")
}

// Answer is the authenticator's answer to options with passkey id of account user.
func Answer(options json.RawMessage, id, user string) []byte {
	return AnswerWith(options, id, user, false, false)
}

// AnswerWith is Answer from a key that syncs, or one whose signature counter went back (cloned).
func AnswerWith(options json.RawMessage, id, user string, synced, cloned bool) []byte {
	var o struct{ Challenge string }
	_ = json.Unmarshal(options, &o)
	b, _ := json.Marshal(answer{ID: id, User: user, Challenge: o.Challenge, Synced: synced, Cloned: cloned})
	return b
}

// Federation is a provider that signs in whoever Identity says, once its authorization URL was followed: the
// response's state must be the flow's. Down fails the authorization URL, Err Finish.
type Federation struct {
	mu       sync.Mutex
	Down     bool
	Err      error
	Identity accounts.Identity
	// Flows are the authorization requests made; Secret the client secret Finish was last given.
	Flows  []accounts.Flow
	Secret string
}

func (f *Federation) AuthURL(_ context.Context, p accounts.Provider, fl accounts.Flow) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Down {
		return "", errors.New("provider down")
	}
	f.Flows = append(f.Flows, fl)
	return p.Issuer + "/authorize?state=" + url.QueryEscape(fl.State), nil
}

func (f *Federation) Finish(_ context.Context, _ accounts.Provider, secret string, fl accounts.Flow, resp url.Values) (accounts.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Secret = secret
	if resp.Get("state") != fl.State {
		return accounts.Identity{}, fmt.Errorf("%w: wrong state", accounts.ErrProviderRefused)
	}
	return f.Identity, f.Err
}

// Last is the last authorization request made.
func (f *Federation) Last() accounts.Flow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Flows[len(f.Flows)-1]
}
