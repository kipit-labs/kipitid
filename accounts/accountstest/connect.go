package accountstest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// Connector is a kipitid that connects the app to itself: Start records the request, Exchange gives ClientID and
// Secret for the code Start's request led to (Code) with the verifier matching its challenge. NotKipitid and Down fail
// Start; ExchangeErr fails Exchange.
type Connector struct {
	mu                  sync.Mutex
	NotKipitid, Down    bool
	ExchangeErr         error
	ClientID, Secret    string
	Requests            []accounts.ConnectRequest
	Issuers             []string
	exchanged, verifier string
}

// Code is the code kipitid gives back for the last request.
const Code = "connect-code"

func (c *Connector) Start(_ context.Context, issuer string, r accounts.ConnectRequest) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.NotKipitid:
		return "", fmt.Errorf("%w: no kipitid_connect_endpoint", accounts.ErrNotKipitid)
	case c.Down:
		return "", errors.New("kipitid down")
	}
	c.Requests, c.Issuers = append(c.Requests, r), append(c.Issuers, issuer)
	return issuer + "/connect?state=" + url.QueryEscape(r.State), nil
}

func (c *Connector) Exchange(_ context.Context, issuer, code, verifier string) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ExchangeErr != nil {
		return "", "", c.ExchangeErr
	}
	last := c.Requests[len(c.Requests)-1]
	sum := sha256.Sum256([]byte(verifier))
	if code != Code || base64.RawURLEncoding.EncodeToString(sum[:]) != last.Challenge || issuer != c.Issuers[len(c.Issuers)-1] {
		return "", "", errors.New("connect_code_invalid")
	}
	c.exchanged, c.verifier = code, verifier
	return c.ClientID, c.Secret, nil
}

// Last is the last request Start was asked.
func (c *Connector) Last() accounts.ConnectRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Requests[len(c.Requests)-1]
}

// Connections keeps the app's connection in memory; Fail makes every method fail.
type Connections struct {
	mu   sync.Mutex
	c    *accounts.Connection
	Fail error
}

func (f *Connections) Connection(context.Context) (accounts.Connection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return accounts.Connection{}, f.Fail
	}
	if f.c == nil {
		return accounts.Connection{}, accounts.ErrNotFound
	}
	return *f.c, nil
}

func (f *Connections) SaveConnection(_ context.Context, c accounts.Connection) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	f.c = &c
	return nil
}

func (f *Connections) DeleteConnection(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	f.c = nil
	return nil
}

// RunConnection is the contract of an app's ConnectionRepo, on an empty store: none at first, one kept whole and
// replaced, deleted, and deleting none is no error.
func RunConnection(t *testing.T, repo accounts.ConnectionRepo) {
	t.Helper()
	ctx := context.Background()
	if _, err := repo.Connection(ctx); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("none yet: err = %v, want ErrNotFound", err)
	}
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	c := accounts.Connection{Issuer: "https://id.example.com", ClientID: "kipitchat", Secret: []byte{0, 1, 2, 255}, At: at}
	for _, want := range []accounts.Connection{c, {Issuer: "https://id2.example.com", ClientID: "kipitchat-2", Secret: []byte("s"), At: at.Add(time.Hour)}} {
		if err := repo.SaveConnection(ctx, want); err != nil {
			t.Fatal(err)
		}
		got, err := repo.Connection(ctx)
		if err != nil || got.Issuer != want.Issuer || got.ClientID != want.ClientID || !bytes.Equal(got.Secret, want.Secret) || !got.At.Equal(want.At) {
			t.Fatalf("kept %+v, %v, want %+v", got, err, want)
		}
	}
	if err := repo.DeleteConnection(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Connection(ctx); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("deleted: err = %v, want ErrNotFound", err)
	}
	if err := repo.DeleteConnection(ctx); err != nil {
		t.Errorf("delete none: %v", err)
	}
}
